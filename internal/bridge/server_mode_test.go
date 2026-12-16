package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func wsURL(s *httptest.Server) string { return "ws" + strings.TrimPrefix(s.URL, "http") + "/uni.ws" }

func TestRelayServerChainAndLocalFallback(t *testing.T) {
	var failures, sessions atomic.Int32
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "OAuth fixture" || r.Header.Get("X-Yandex-Fixture") != "original" || r.Header.Get("X-Bridge-Token") != "" || r.URL.RawQuery != "feature=1" {
			t.Error("headers or query changed")
		}
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"fixture"}})
		if err != nil {
			return
		}
		defer c.CloseNow()
		for {
			k, b, err := c.Read(r.Context())
			if err != nil {
				return
			}
			if c.Write(r.Context(), k, b) != nil {
				return
			}
		}
	}))
	defer cloud.Close()
	server := httptest.NewServer(&Proxy{Role: "server", Token: "fixture-secret", Upstream: wsURL(cloud)})
	defer server.Close()
	failed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { failures.Add(1); http.Error(w, "offline", 503) }))
	defer failed.Close()
	p := &Proxy{Role: "relay", Token: "fixture-secret", RelayUpstreams: []string{wsURL(failed), wsURL(server)}, Upstream: wsURL(cloud), NewSession: func(context.Context, Sender, Sender) Session { sessions.Add(1); return nil }}
	relay := httptest.NewServer(p)
	defer relay.Close()
	exchange := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, wsURL(relay)+"?feature=1", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"OAuth fixture"}, "X-Yandex-Fixture": {"original"}, "X-Bridge-Token": {"spoof"}}, Subprotocols: []string{"fixture"}})
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		if c.Subprotocol() != "fixture" {
			t.Fatal("lost subprotocol")
		}
		for _, kind := range []websocket.MessageType{websocket.MessageText, websocket.MessageBinary} {
			if err := c.Write(ctx, kind, []byte("opaque")); err != nil {
				t.Fatal(err)
			}
			k, b, err := c.Read(ctx)
			if err != nil || k != kind || string(b) != "opaque" {
				t.Fatalf("echo: %v %q %v", k, b, err)
			}
		}
	}
	exchange()
	exchange()
	if sessions.Load() != 0 || failures.Load() != 1 {
		t.Fatal("relay intercepted or cooldown missing")
	}
	// Mark both servers unavailable; the existing local session path must run.
	p.mu.Lock()
	p.failedUntil[wsURL(server)] = time.Now().Add(time.Minute)
	p.mu.Unlock()
	exchange()
	if sessions.Load() != 1 {
		t.Fatal("local fallback missing")
	}
	// An expired cooldown retries the first server.
	p.mu.Lock()
	p.failedUntil[wsURL(failed)] = time.Now().Add(-time.Second)
	p.mu.Unlock()
	exchange()
	if failures.Load() != 2 {
		t.Fatal("cooldown never expired")
	}
}

func TestServerRejectsTokenBeforeDial(t *testing.T) {
	for _, token := range []string{"", "wrong", "fixture-secret"} {
		p := &Proxy{Role: "server", Token: "fixture-secret", Upstream: "ws://127.0.0.1:1"}
		r := httptest.NewRequest("GET", "/uni.ws", nil)
		r.Header.Set("X-Bridge-Token", token)
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		want := http.StatusUnauthorized
		if token == "fixture-secret" {
			want = http.StatusBadGateway
		}
		if w.Code != want {
			t.Fatalf("status %d, want %d", w.Code, want)
		}
	}
}

func TestRelayDialTimeoutAndCooldown(t *testing.T) {
	stalled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer stalled.Close()
	p := &Proxy{Role: "relay", RelayUpstreams: []string{wsURL(stalled)}, Upstream: "ws://127.0.0.1:1"}
	start := time.Now()
	w := httptest.NewRecorder()
	p.ServeHTTP(w, httptest.NewRequest("GET", "/uni.ws", nil))
	if elapsed := time.Since(start); elapsed < 2500*time.Millisecond || elapsed > 5*time.Second || w.Code != 502 {
		t.Fatalf("dial timeout: elapsed=%v status=%d", elapsed, w.Code)
	}
	start = time.Now()
	p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/uni.ws", nil))
	if time.Since(start) > time.Second {
		t.Fatal("cooldown retried stalled server")
	}
}
