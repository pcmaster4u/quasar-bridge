package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiagnosticsConfigurationDefaultsAndValidation(t *testing.T) {
	cfg, err := parseConfig([]byte(`{}`), false)
	if err != nil || cfg.Diagnostics.NetworkAccess || cfg.Diagnostics.Port != 2704 {
		t.Fatalf("unsafe diagnostics default: %+v, %v", cfg.Diagnostics, err)
	}
	for _, body := range []string{
		`{"diagnostics":{"port":0}}`, `{"diagnostics":{"port":-1}}`, `{"diagnostics":{"port":65536}}`,
		`{"diagnostics":{"port":1.5}}`, `{"diagnostics":{"network_access":"true"}}`, `{"diagnostics":{"unexpected":true}}`,
		`{"diagnostics":null}`, `{"diagnostics":{"port":null}}`,
	} {
		if _, err := parseConfig([]byte(body), false); err == nil {
			t.Errorf("invalid diagnostics configuration accepted: %s", body)
		}
	}
	for _, port := range []string{"1", "65535"} {
		if _, err := parseConfig([]byte(`{"diagnostics":{"port":`+port+`}}`), false); err != nil {
			t.Errorf("valid port %s rejected: %v", port, err)
		}
	}
}

func TestDiagnosticsRejectsForeignOrigin(t *testing.T) {
	for _, origin := range []string{"http://attacker.example", "http://localhost:2705", "https://localhost:2704", "null"} {
		req := httptest.NewRequest("GET", "http://localhost:2704/diagnostics/logs", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		localDiagnostics(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("foreign Origin %q accepted: %d", origin, w.Code)
		}
	}
}

func TestDiagnosticsNetworkGuard(t *testing.T) {
	for _, tc := range []struct {
		name, remote, host, origin, fetchSite string
		network                               bool
		want                                  int
	}{
		{name: "local default", remote: "127.0.0.1:12345", host: "localhost:2704", want: 204},
		{name: "local IPv6", remote: "[::1]:12345", host: "[::1]:2704", want: 204},
		{name: "mapped loopback", remote: "[::ffff:127.0.0.1]:12345", host: "127.0.0.1:2704", want: 204},
		{name: "network denied by default", remote: "192.0.2.20:12345", host: "192.0.2.10:2704", want: 403},
		{name: "local peer network host denied", remote: "127.0.0.1:12345", host: "192.0.2.10:2704", want: 403},
		{name: "network enabled", remote: "192.0.2.20:12345", host: "192.0.2.10:2704", network: true, want: 204},
		{name: "network IPv6", remote: "[2001:db8::20]:12345", host: "[2001:db8::10]:2704", network: true, want: 204},
		{name: "matching Origin", remote: "192.0.2.20:12345", host: "192.0.2.10:2704", origin: "http://192.0.2.10:2704", network: true, want: 204},
		{name: "foreign Origin", remote: "192.0.2.20:12345", host: "192.0.2.10:2704", origin: "http://attacker.example", network: true, want: 403},
		{name: "cross site", remote: "192.0.2.20:12345", host: "192.0.2.10:2704", fetchSite: "cross-site", network: true, want: 403},
		{name: "DNS rebinding host", remote: "192.0.2.20:12345", host: "attacker.example:2704", network: true, want: 403},
		{name: "malformed peer", remote: "unknown", host: "192.0.2.10:2704", network: true, want: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "http://"+tc.host+"/diagnostics/logs", nil)
			req.RemoteAddr = tc.remote
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			w := httptest.NewRecorder()
			diagnosticsAccess(func() bool { return tc.network }, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
		})
	}
}
