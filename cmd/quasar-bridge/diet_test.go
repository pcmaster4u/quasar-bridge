package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"quasarbridge/internal/assistant"
)

func TestDietConfigRoundtripAndMeasurement(t *testing.T) {
	var calls atomic.Int64
	server := mcp.NewServer(&mcp.Implementation{Name: "diet", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "ha_get_state", Description: strings.Repeat("description ", 100), InputSchema: map[string]any{"type": "object"}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		calls.Add(1)
		return &mcp.CallToolResult{}, nil
	})
	api := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	defer api.Close()
	cfg, err := parseConfig([]byte(`{"assistant_tools":{"enabled":true,"prompt_profile":"compact","question_tools":[],"mcp_servers":[{"name":"ha","url":"`+api.URL+`","tool_slim":{"description_max_chars":80,"drop_param_descriptions":true,"drop_examples":true}}]},"airplay":{"disabled":true}}`), false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseConfig(raw, false)
	if err != nil || !reflect.DeepEqual(got.AssistantTools, cfg.AssistantTools) {
		t.Fatal("diet options lost in persistence", err)
	}
	var output bytes.Buffer
	if err := measureDiet(t.Context(), got, &output); err != nil {
		t.Fatal(err)
	}
	var report assistant.InputMeasurement
	if json.Unmarshal(output.Bytes(), &report) != nil || calls.Load() != 0 || len(report.Tools) == 0 || report.QuestionToolsChars != 2 {
		t.Fatal("measurement performed calls or lost empty selection")
	}
	if strings.Contains(output.String(), api.URL) || strings.Contains(output.String(), "description description") {
		t.Fatal("measurement leaked endpoint or descriptions")
	}
}
