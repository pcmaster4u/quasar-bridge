package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"quasarbridge/internal/bridge"
	"quasarbridge/internal/journal"
)

func configurationFixture(t *testing.T, body string) *configurationControl {
	t.Helper()
	path := configFile(t, body)
	cfg, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	engine := new(bridge.Engine)
	if err := engine.SetRouting(cfg.Routing); err != nil {
		t.Fatal(err)
	}
	logs := new(journal.Writer)
	if err := logs.Configure(cfg.ConversationLog); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logs.Close() })
	return &configurationControl{path: path, active: cfg, engine: engine, logs: logs}
}

func rewriteConfig(t *testing.T, c *configurationControl, body string) {
	t.Helper()
	if err := os.WriteFile(c.path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestConfigurationReloadAppliesRoutingAndNetworkAccess(t *testing.T) {
	c := configurationFixture(t, `{"routing":{"rules":[],"default_route":"yandex"}}`)
	var bound bool
	c.applyDiagnostics = func(network bool) error { bound = network; return nil }
	rewriteConfig(t, c, `{"routing":{"rules":[],"default_route":"llm"},"diagnostics":{"network_access":true}}`)
	if err := c.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !bound || !c.diagnosticsNetworkAccess() || c.engine.Decide(t.Context(), "test").Route != "llm" {
		t.Fatal("reload did not apply routing and network access")
	}
}

func TestConfigurationReloadRejectsRestartOnlySettings(t *testing.T) {
	c := configurationFixture(t, `{"routing":{"rules":[],"default_route":"yandex"}}`)
	rewriteConfig(t, c, `{"routing":{"rules":[],"default_route":"llm"},"diagnostics":{"port":9090}}`)
	if err := c.Reload(t.Context()); err == nil {
		t.Fatal("port change applied without restart")
	}
	if c.engine.Decide(t.Context(), "test").Route != "yandex" {
		t.Fatal("rejected reload changed routing")
	}
}

func TestDiagnosticsListenerFailureRollsBackRoutingAndAccess(t *testing.T) {
	c := configurationFixture(t, `{"routing":{"rules":[],"default_route":"yandex"}}`)
	rewriteConfig(t, c, `{"routing":{"rules":[],"default_route":"llm"},"diagnostics":{"network_access":true}}`)
	bindError := errors.New("address already in use")
	c.applyDiagnostics = func(bool) error { return bindError }
	if err := c.Reload(t.Context()); !errors.Is(err, bindError) {
		t.Fatalf("listener error lost: %v", err)
	}
	if c.diagnosticsNetworkAccess() || c.engine.Decide(t.Context(), "test").Route != "yandex" {
		t.Fatal("failed listener change partially applied configuration")
	}
	var bound bool
	c.applyDiagnostics = func(network bool) error { bound = network; return nil }
	if err := c.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !bound || !c.diagnosticsNetworkAccess() || c.engine.Decide(t.Context(), "test").Route != "llm" {
		t.Fatal("retry failed to apply listener and routing together")
	}
}

func TestDiagnosticsRequestsDuringNetworkReload(t *testing.T) {
	c := configurationFixture(t, `{}`)
	handler := diagnosticsAccess(c.diagnosticsNetworkAccess, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	var requests sync.WaitGroup
	for range 4 {
		requests.Go(func() {
			for range 50 {
				req := httptest.NewRequest("GET", "http://192.0.2.10:2704/diagnostics/logs", nil)
				req.RemoteAddr = "192.0.2.20:12345"
				w := httptest.NewRecorder()
				handler(w, req)
				if w.Code != http.StatusForbidden && w.Code != http.StatusNoContent {
					t.Errorf("unexpected request status during reload: %d", w.Code)
				}
			}
		})
	}
	for _, enabled := range []string{"true", "false", "true", "false"} {
		rewriteConfig(t, c, `{"diagnostics":{"network_access":`+enabled+`}}`)
		if err := c.Reload(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	requests.Wait()
}
