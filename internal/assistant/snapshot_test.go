package assistant

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"quasarbridge/internal/llm"
)

func TestSnapshotCacheFreshnessBoundsAndFailure(t *testing.T) {
	cfg := DefaultSnapshotConfig()
	cfg.Enabled = true
	cfg.MaxChars = 256
	s := NewSnapshot(cfg, DefaultConfig())
	calls := 0
	s.fetch = func(context.Context, string) (string, error) {
		calls++
		if calls > 1 {
			return "", errors.New("MCP failure with secret")
		}
		return `[["sensor.water","Горячая вода","Спальня","55","°C"],["sensor.bad","Bad","","unavailable",""],["sensor.empty","Empty","","",""],["sensor.big","` + strings.Repeat("я", 400) + `","","off",""]]`, nil
	}
	if s.Prompt() != "" {
		t.Fatal("uninitialized snapshot")
	}
	s.refresh(t.Context())
	block := s.Prompt()
	if !strings.Contains(block, "55") || !strings.Contains(block, "Состояние дома на ") || strings.Contains(block, "sensor.bad") || strings.Contains(block, "sensor.empty") || strings.Contains(block, "sensor.big") || utf8.RuneCountInString(block) > cfg.MaxChars {
		t.Fatalf("invalid block: %q", block)
	}
	for range 5 {
		_ = s.Prompt()
	}
	if calls != 1 {
		t.Fatal("cache performed I/O")
	}
	s.refresh(t.Context())
	if s.Prompt() != block {
		t.Fatal("MCP error lost cached data")
	}
	if s.promptAt(s.updated.Add(2*time.Minute)) == "" || s.promptAt(s.updated.Add(2*time.Minute+time.Nanosecond)) != "" {
		t.Fatal("wrong stale boundary")
	}
	s.config.Enabled = false
	if s.Prompt() != "" {
		t.Fatal("disabled snapshot")
	}
}

func TestSnapshotMCPBatchAndPrompt(t *testing.T) {
	var calls atomic.Int64
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "ha_eval_template", InputSchema: map[string]any{"type": "object"}}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		calls.Add(1)
		if !strings.Contains(string(req.Params.Arguments), "area_entities") || !strings.Contains(string(req.Params.Arguments), "sensor.water") {
			t.Error("missing batch selectors")
		}
		return &mcp.CallToolResult{StructuredContent: map[string]any{"success": true, "result": `[["sensor.water","Вода","Спальня","55","°C"]]`}}, nil
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true}))
	defer httpServer.Close()
	cfg := DefaultSnapshotConfig()
	cfg.Enabled = true
	cfg.Entities = []string{"sensor.water"}
	cfg.Areas = []string{"Спальня"}
	tools := DefaultConfig()
	tools.Enabled = true
	tools.MCPServers = []MCPServerConfig{{Name: cfg.Server, URL: httpServer.URL, AllowedTools: []string{"ha_eval_template"}}}
	if err := cfg.Validate(tools); err != nil {
		t.Fatal(err)
	}
	s := NewSnapshot(cfg, tools)
	s.refresh(t.Context())
	if calls.Load() != 1 || !strings.Contains(s.Prompt(), "55") {
		t.Fatalf("calls=%d block=%q", calls.Load(), s.Prompt())
	}
	agent := Agent{Snapshot: s, Tools: &Tools{}, Client: chatFunc(func(_ context.Context, m []llm.Message, _ []llm.Tool) (llm.Message, error) {
		if !strings.Contains(m[0].Content, "55") || !strings.Contains(m[0].Content, "только за отсутствующими") {
			t.Error("snapshot absent from prompt")
		}
		return llm.Message{Role: "assistant", Content: "Вода горячая."}, nil
	})}
	if _, err := agent.Complete(t.Context(), []llm.Message{{Role: "user", Content: "Есть ли горячая вода?"}}, false); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshotValidationAndResult(t *testing.T) {
	cfg := DefaultSnapshotConfig()
	tools := DefaultConfig()
	if cfg.Validate(tools) != nil {
		t.Fatal("disabled default rejected")
	}
	cfg.Enabled = true
	if cfg.Validate(tools) == nil {
		t.Fatal("enabled without backend accepted")
	}
	for _, raw := range []string{`null`, `{"success":false,"result":"[]"}`, `{"result":2}`, `{"result":""}`} {
		if _, ok := snapshotResult([]byte(raw)); ok {
			t.Fatalf("accepted %s", raw)
		}
	}
	if got, ok := snapshotResult([]byte(`{"success":true,"result":"[]"}`)); !ok || got != "[]" {
		t.Fatal("text result rejected")
	}
	cfg.Enabled = false
	cfg.Entities = []string{"sensor.x') }}"}
	if cfg.Validate(tools) == nil {
		t.Fatal("invalid entity accepted")
	}
	cfg.Entities = nil
	cfg.Areas = []string{"Bedroom\nInjected"}
	if cfg.Validate(tools) == nil {
		t.Fatal("control character accepted")
	}
}

func TestSnapshotBackgroundCancellationAndEmpty(t *testing.T) {
	cfg := DefaultSnapshotConfig()
	cfg.Enabled = true
	s := NewSnapshot(cfg, DefaultConfig())
	called := make(chan struct{})
	s.fetch = func(ctx context.Context, _ string) (string, error) { close(called); <-ctx.Done(); return "", ctx.Err() }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	<-called
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker ignored cancellation")
	}
	agent := Agent{Snapshot: s, Tools: &Tools{}, Client: chatFunc(func(_ context.Context, m []llm.Message, _ []llm.Tool) (llm.Message, error) {
		if strings.Contains(m[0].Content, "Состояние дома на") {
			t.Error("failed snapshot leaked")
		}
		return llm.Message{Content: "Ответ"}, nil
	})}
	if _, err := agent.Complete(t.Context(), nil, false); err != nil {
		t.Fatal(err)
	}
	s.fetch = func(context.Context, string) (string, error) { return `[]`, nil }
	s.refresh(t.Context())
	if s.Prompt() != "" {
		t.Fatal("empty result inserted")
	}
}
