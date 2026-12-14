package main

import (
	"encoding/json/v2"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"quasarbridge/internal/llm"
	"quasarbridge/internal/sound"
)

// A Yandex text query without native speaker credentials must fail visibly.
func TestQueryPlaybackProcess(t *testing.T) {
	if path := os.Getenv("QUASAR_TEST_QUERY_CONFIG"); path != "" {
		flag.CommandLine = flag.NewFlagSet("quasar-bridge", flag.ExitOnError)
		os.Args = []string{"quasar-bridge", "-config", path, "-speaker-config", os.Getenv("QUASAR_TEST_QUERY_SPEAKER_CONFIG"), "-query", os.Getenv("QUASAR_TEST_QUERY_TEXT")}
		main()
		os.Exit(0)
	}
	var calls atomic.Int64
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "unexpected backend request", http.StatusInternalServerError)
	}))
	defer api.Close()
	path := configFile(t, fmt.Sprintf(`{"mode":"hybrid","listen":"localhost:8443","llm_base_url":%q,"llm_model":"fixture","assistant_tools":{"enabled":true,"web":true,"play_sound":true},"routing":{"rules":[],"default_route":"yandex","classifier":{"enabled":false}}}`, api.URL))
	stdout, stderr, err := runQueryProcess(t, path, "Какая погода")
	if err == nil || stdout != "" || !strings.Contains(stderr, "Yandex text queries require the native speaker configuration") {
		t.Fatalf("missing Yandex credentials produced a blank success: stdout=%s stderr=%s error=%v", stdout, stderr, err)
	}
	if calls.Load() != 0 {
		t.Fatalf("Yandex diagnostics contacted the backend: %d requests", calls.Load())
	}
}

func TestQuerySoundProcess(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
		fail    bool
	}{
		{name: "simulated signal", enabled: true},
		{name: "disabled tool stays disabled"},
		{name: "LLM fails after capture", enabled: true, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int64
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Messages []llm.Message `json:"messages"`
					Tools    []llm.Tool    `json:"tools"`
				}
				if err := json.UnmarshalRead(r.Body, &request); err != nil {
					t.Error(err)
					return
				}
				found := false
				for _, tool := range request.Tools {
					found = found || tool.Function.Name == "play_sound"
				}
				if found != tc.enabled {
					t.Errorf("play_sound advertised=%t want=%t", found, tc.enabled)
				}
				step := calls.Add(1)
				message := llm.Message{Role: "assistant", Content: "Сигнал подготовлен."}
				if tc.enabled && step == 1 {
					message.Content = ""
					message.ToolCalls = []llm.ToolCall{{ID: "signal", Type: "function", Function: llm.FunctionCall{Name: "play_sound", Arguments: `{"source":"notification"}`}}}
				} else if tc.enabled {
					last := request.Messages[len(request.Messages)-1]
					if last.Role != "tool" || !strings.Contains(last.Content, `"status":"queued"`) {
						t.Errorf("signal was not queued: %+v", last)
					}
					if tc.fail {
						http.Error(w, "fixture failure", http.StatusInternalServerError)
						return
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.MarshalWrite(w, map[string]any{"choices": []any{map[string]any{"message": message}}})
			}))
			defer api.Close()
			path := configFile(t, fmt.Sprintf(`{"mode":"hybrid","airplay":{"disabled":true},"llm_base_url":%q,"llm_model":"fixture","assistant_tools":{"enabled":true,"play_sound":%t,"time":false},"routing":{"rules":[],"default_route":"llm","classifier":{"enabled":false}}}`, api.URL, tc.enabled))
			stdout, stderr, err := runQueryProcess(t, path, "Подай короткий сигнал")
			if tc.fail {
				if err == nil || stdout != "" || calls.Load() != 2 {
					t.Fatalf("failed query reported playback: error=%v calls=%d stdout=%s stderr=%s", err, calls.Load(), stdout, stderr)
				}
				return
			}
			if err != nil {
				t.Fatalf("signal query failed: %v stdout=%s stderr=%s", err, stdout, stderr)
			}
			var report struct {
				Route             string
				Answer            string
				Playback          []queryPlayback `json:"playback"`
				PlaybackSimulated bool            `json:"playback_simulated"`
			}
			if err := json.Unmarshal([]byte(stdout), &report); err != nil || report.Route != "llm" || report.Answer != "Сигнал подготовлен." {
				t.Fatalf("signal report=%s error=%v", stdout, err)
			}
			if tc.enabled {
				if calls.Load() != 2 || !report.PlaybackSimulated || len(report.Playback) != 1 || report.Playback[0].Request != (sound.Request{Sound: "notification"}) || strings.Contains(stdout, "tracks") {
					t.Fatalf("missing simulated signal: calls=%d report=%s", calls.Load(), stdout)
				}
			} else if calls.Load() != 1 || strings.Contains(stdout, "playback") {
				t.Fatalf("disabled sound acquired playback: calls=%d report=%s", calls.Load(), stdout)
			}
		})
	}
}

func runQueryProcess(t *testing.T, configPath, text string) (string, string, error) {
	t.Helper()
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestQueryPlaybackProcess$")
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "QUASAR_") {
			child.Env = append(child.Env, entry)
		}
	}
	child.Env = append(child.Env, "QUASAR_TEST_QUERY_CONFIG="+configPath, "QUASAR_TEST_QUERY_TEXT="+text)
	child.Env = append(child.Env, "QUASAR_TEST_QUERY_SPEAKER_CONFIG="+filepath.Join(t.TempDir(), "missing-native-config"))
	var stdout, stderr strings.Builder
	child.Stdout, child.Stderr = &stdout, &stderr
	err := child.Run()
	return stdout.String(), stderr.String(), err
}
