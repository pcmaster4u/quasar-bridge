package claim

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNormalizeAndWindow(t *testing.T) {
	for _, input := range []string{"  ВКЛЮЧИ, свет!!!\n", "включи свет", "Включи—свет."} {
		if got := Normalize(input); got != "включи свет" {
			t.Fatalf("normalize: %q", got)
		}
	}
	if Normalize("!!!") != "" {
		t.Fatal("punctuation")
	}
	a := Key("Включи, свет!", time.Unix(100, 0))
	if a != Key("включи свет", time.Unix(104, 999)) {
		t.Fatal("same window")
	}
	if a == Key("включи свет", time.Unix(105, 0)) {
		t.Fatal("next window")
	}
	if strings.Contains(a, "свет") || len(a) != 64 {
		t.Fatal("not a hash")
	}
}

func testClient(t *testing.T, endpoint string) *Client {
	t.Helper()
	t.Setenv("TEST_CLAIM_TOKEN", "test-secret")
	c, err := NewClient(Config{Mode: "observe", URL: endpoint, TokenEnv: "TEST_CLAIM_TOKEN"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestServiceOwnershipTTLAndAtomicity(t *testing.T) {
	s, _ := NewService("test-secret")
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	h := httptest.NewServer(s)
	defer h.Close()
	c := testClient(t, h.URL)
	key := Key("hello", now)
	for _, tc := range []struct {
		speaker string
		won     bool
	}{{"a", true}, {"a", true}, {"b", false}, {"c", false}} {
		won, err := c.Claim(t.Context(), key, tc.speaker)
		if err != nil || won != tc.won {
			t.Fatalf("%s: %v %v", tc.speaker, won, err)
		}
	}
	now = now.Add(10 * time.Second)
	if won, err := c.Claim(t.Context(), key, "b"); err != nil || !won {
		t.Fatalf("TTL: %v %v", won, err)
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Go(func() {
			won, err := c.Claim(t.Context(), Key("race", now), fmt.Sprint(i))
			if err != nil {
				t.Error(err)
			} else if won {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("winners: %d", wins.Load())
	}
}

func TestClientFailOpen(t *testing.T) {
	for _, name := range []string{"status", "json", "missing", "trailing", "large", "timeout", "redirect", "disconnect", "canceled"} {
		t.Run(name, func(t *testing.T) {
			h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch name {
				case "status":
					http.Error(w, "no", 503)
				case "json":
					fmt.Fprint(w, `{"won":"false"}`)
				case "missing":
					fmt.Fprint(w, `{}`)
				case "trailing":
					fmt.Fprint(w, `{"won":false} {}`)
				case "large":
					fmt.Fprint(w, strings.Repeat(" ", 1025))
				case "timeout":
					select {
					case <-r.Context().Done():
					case <-time.After(600 * time.Millisecond):
					}
				case "redirect":
					http.Redirect(w, r, "/elsewhere", 302)
				default:
					fmt.Fprint(w, `{"won":false}`)
				}
			}))
			defer h.Close()
			c := testClient(t, h.URL)
			ctx := t.Context()
			if name == "disconnect" {
				h.Close()
			}
			if name == "canceled" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			start := time.Now()
			won, err := c.Claim(ctx, Key("private", start), "a")
			if !won || err == nil {
				t.Fatalf("not fail-open: %v %v", won, err)
			}
			if time.Since(start) > time.Second {
				t.Fatal("timeout not bounded")
			}
		})
	}
}

func TestServiceValidation(t *testing.T) {
	s, _ := NewService("test-secret")
	valid := fmt.Sprintf(`{"key_hash":%q,"speaker":"a"}`, Key("x", time.Now()))
	for _, tc := range []struct {
		method, path, token, body string
		status                    int
	}{
		{"POST", "/claim", "", valid, 401},
		{"GET", "/claim", "test-secret", valid, 405},
		{"POST", "/wrong", "test-secret", valid, 404},
		{"POST", "/claim", "test-secret", `{"key_hash":"text","speaker":"a"}`, 400},
		{"POST", "/claim", "test-secret", strings.Replace(valid, `"a"`, `""`, 1), 400},
		{"POST", "/claim", "test-secret", valid + `{}`, 400},
		{"POST", "/claim", "test-secret", strings.Repeat("x", 4097), 400},
		{"POST", "/claim", "test-secret", strings.Replace(valid, `"speaker"`, `"unknown"`, 1), 400},
		{"POST", "/claim", "test-secret", valid, 200},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status %d want %d", w.Code, tc.status)
		}
	}
	if _, err := NewService(""); err == nil {
		t.Fatal("empty token accepted")
	}
}

func TestConfig(t *testing.T) {
	for _, c := range []Config{{Mode: "bad"}, {Mode: "observe"}, {Mode: "enforce", URL: "http://user:pass@example.com", TokenEnv: "T"}, {URL: "http://example.com/path"}, {URL: "http://example.com?secret"}} {
		if c.Validate() == nil {
			t.Fatalf("accepted %+v", c)
		}
	}
	for _, c := range []Config{{}, {Mode: "off"}, {Mode: "observe", URL: "http://localhost:8091", TokenEnv: "T"}, {Mode: "enforce", URL: "https://example.com", TokenEnv: "T"}} {
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("EMPTY_CLAIM_TOKEN", "")
	if _, err := NewClient(Config{Mode: "observe", URL: "http://localhost:8091", TokenEnv: "EMPTY_CLAIM_TOKEN"}); err == nil {
		t.Fatal("missing token")
	}
}

func TestClaimFailureLogsNoPayload(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "private server error", 503) }))
	defer h.Close()
	c := testClient(t, h.URL)
	key := Key("private phrase", time.Now())
	won, err := c.Claim(t.Context(), key, "private speaker")
	if !won || err == nil || !strings.Contains(logs.String(), "native_claim_fail_open") {
		t.Fatal("missing failure diagnostic")
	}
	for _, value := range []string{"private", key, h.URL, "test-secret"} {
		if strings.Contains(logs.String(), value) {
			t.Fatal("claim diagnostic leaked payload")
		}
	}
}

func TestServiceCapacityFailsOpenAndReclaimsExpired(t *testing.T) {
	s, _ := NewService("test-secret")
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	for i := 0; i < 10000; i++ {
		s.entries[fmt.Sprint(i)] = entry{"a", now.Add(10 * time.Second)}
	}
	h := httptest.NewServer(s)
	defer h.Close()
	c := testClient(t, h.URL)
	key := Key("capacity", now)
	if won, err := c.Claim(t.Context(), key, "b"); !won || err == nil {
		t.Fatal("capacity did not fail open")
	}
	now = now.Add(10 * time.Second)
	if won, err := c.Claim(t.Context(), key, "b"); !won || err != nil {
		t.Fatal("expired capacity not reclaimed")
	}
	if len(s.entries) != 1 {
		t.Fatal("expired entries retained")
	}
}
