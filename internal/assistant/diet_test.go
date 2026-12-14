package assistant

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"quasarbridge/internal/llm"
)

func serviceSchema(t *testing.T) map[string]any {
	t.Helper()
	var schema map[string]any
	if err := json.Unmarshal([]byte(`{
	 "type":"object", "description":"long schema description", "additionalProperties":false,
	 "required":["domain","service","entity_id"],
	 "properties":{
	  "domain":{"type":"string","enum":["light"],"description":"target domain","examples":["light"]},
	  "service":{"type":"string","enum":["turn_on","turn_off"],"description":"service name"},
	  "entity_id":{"type":"string","pattern":"^light\\.[a-z_]+$","description":"target entity"},
	  "description":{"type":"string","description":"a property literally named description"},
	  "examples":{"type":"array","items":{"type":"string","description":"nested item"}},
	  "data":{"anyOf":[{"type":"object","properties":{"value":{"type":"number","minimum":0,"maximum":100,"description":"range"}}},{"type":"null"}]}
	 },
	 "$defs":{"entry":{"type":"string","description":"definition description"}},
	 "default":{"domain":"light","service":"turn_on","entity_id":"light.office","description":"literal data","examples":["one"]},
	 "examples":[{"domain":"light","service":"turn_on","entity_id":"light.office"}]
	}`), &schema); err != nil {
		t.Fatal(err)
	}
	return schema
}

func TestSlimPreservesSchemaConstraintsAndOriginal(t *testing.T) {
	original := definition("ha_call_service", strings.Repeat("Описание. ", 100), nil, nil)
	original.Function.Parameters = serviceSchema(t)
	before, _ := json.Marshal(original, json.Deterministic(true))
	if !reflect.DeepEqual(slimTool(original, ToolSlimConfig{}), original) {
		t.Fatal("default changed catalog")
	}
	slim := slimTool(original, ToolSlimConfig{DescriptionMaxChars: 37, DropParamDescriptions: true, DropExamples: true})
	if slim.Function.Name != original.Function.Name || utf8.RuneCountInString(slim.Function.Description) != 37 || !utf8.ValidString(slim.Function.Description) {
		t.Fatal("name or unicode limit changed")
	}
	after, _ := json.Marshal(original, json.Deterministic(true))
	if string(before) != string(after) {
		t.Fatal("source schema mutated")
	}
	if jsonChars(slim) >= jsonChars(original)/2 {
		t.Fatal("fixture did not shrink by half")
	}
	want := serviceSchema(t)
	delete(want, "description")
	delete(want, "examples")
	props := want["properties"].(map[string]any)
	for _, v := range props {
		delete(v.(map[string]any), "description")
		delete(v.(map[string]any), "examples")
	}
	delete(props["examples"].(map[string]any)["items"].(map[string]any), "description")
	delete(props["data"].(map[string]any)["anyOf"].([]any)[0].(map[string]any)["properties"].(map[string]any)["value"].(map[string]any), "description")
	delete(want["$defs"].(map[string]any)["entry"].(map[string]any), "description")
	if !reflect.DeepEqual(slim.Function.Parameters, want) {
		t.Fatal("schema constraints, names, types, enum, required or literal data changed")
	}
}

func TestSlimServiceValidationAndQuestionSelection(t *testing.T) {
	var calls atomic.Int64
	server := mcp.NewServer(&mcp.Implementation{Name: "diet", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "ha_call_service", Description: strings.Repeat("service instructions ", 80), InputSchema: serviceSchema(t)}, func(ctx context.Context, req *mcp.CallToolRequest, args map[string]any) (*mcp.CallToolResult, any, error) {
		calls.Add(1)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, nil, nil
	})
	server.AddTool(&mcp.Tool{Name: "ha_get_state", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{}, nil
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	defer httpServer.Close()
	cfg := DefaultConfig()
	cfg.Web, cfg.Time, cfg.History = false, false, false
	cfg.MCPServers = []MCPServerConfig{{Name: "ha", URL: httpServer.URL, ToolSlim: ToolSlimConfig{DescriptionMaxChars: 40, DropParamDescriptions: true, DropExamples: true}}}
	tools, close := (&Tools{Config: cfg}).ForRequest(t.Context())
	defer close()
	request := tools.(*mcpRequestTools)
	alias := mcpAlias("ha", "ha_call_service")
	if len(request.tools[alias].function.definition.Function.Description) < 100 {
		t.Fatal("original catalog lost")
	}
	for _, args := range []string{`[]`, `null`, `{"domain":"light","domain":"switch"}`, `{"domain":"light"}`, `{"domain":"light","service":"delete","entity_id":"light.office"}`, `{"domain":7,"service":"turn_on","entity_id":"light.office"}`, `{"domain":"light","service":"turn_on","entity_id":"switch.office"}`, `{"domain":"light","service":"turn_on","entity_id":"light.office","extra":true}`} {
		if _, err := tools.Call(t.Context(), alias, args); err == nil {
			t.Errorf("accepted invalid service arguments: %s", args)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("invalid arguments reached service handler")
	}
	selected := questionToolset(tools, []string{"ha_get_state"})
	if len(selected.Definitions()) != 1 || selected.Definitions()[0].Function.Name != mcpAlias("ha", "ha_get_state") {
		t.Fatal("MCP name filtering failed")
	}
	if _, err := selected.Call(t.Context(), alias, `{"domain":"light","service":"turn_on","entity_id":"light.office"}`); err == nil {
		t.Fatal("unadvertised service executed")
	}
	for range 2 {
		if _, err := tools.Call(t.Context(), alias, `{"domain":"light","service":"turn_on","entity_id":"light.office"}`); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("valid service or mutation deduplication changed")
	}
	report, err := MeasureInput(t.Context(), &Tools{Config: cfg}, map[string]string{"test.base": "base"})
	if err != nil || len(report.Tools) != 2 || report.ConfiguredToolsChars >= report.OriginalToolsChars || calls.Load() != 1 {
		t.Fatal("measurement must discover without calling tools", err)
	}
	if report.PromptParts["runtime.status"] != 1 {
		t.Fatal("missing MCP status separator")
	}
	parts := report.PromptParts
	if report.FullPromptChars != parts["test.base"]+parts["runtime.status"]+parts["assistant.routing"]+parts["assistant.configuration"]+parts["assistant.common"]+parts["assistant.music"]+parts["assistant.airplay"] {
		t.Fatal("prompt decomposition does not match runtime composition")
	}
}

func TestQuestionAgentKeepsCommandCatalogAndPrivacy(t *testing.T) {
	for _, tc := range []struct {
		text  string
		list  []string
		count int
	}{
		{"Какая температура?", nil, 2}, {"Какая температура?", []string{}, 0}, {"Какая температура?", []string{"current_time"}, 1},
		{"Включи свет, какая температура?", []string{"current_time"}, 2},
	} {
		cfg := DefaultConfig()
		cfg.Web = false
		agent := Agent{Tools: &Tools{Config: cfg}, QuestionTools: tc.list, PromptProfile: "compact", MaxRounds: 1, MaxCalls: 1, Client: chatFunc(func(_ context.Context, m []llm.Message, defs []llm.Tool) (llm.Message, error) {
			if len(defs) != tc.count {
				t.Errorf("%s: tools=%d want %d", tc.text, len(defs), tc.count)
			}
			if strings.Contains(m[0].Content, "AirPlay") || !strings.Contains(m[0].Content, "недоверенные") {
				t.Fatal("compact capability or safety instructions")
			}
			return llm.Message{Content: "ответ"}, nil
		})}
		if _, err := agent.Complete(t.Context(), []llm.Message{{Role: "user", Content: tc.text}}, false); err != nil {
			t.Fatal(err)
		}
	}
	tools := questionToolset(&Tools{Config: DefaultConfig()}, []string{"search_history", "read_webpage"})
	if (&Agent{Tools: tools}).allowedAfterHistory("read_webpage") {
		t.Fatal("question wrapper lost history privacy barrier")
	}
}

func TestDietConfigAndCompactPrompt(t *testing.T) {
	for _, raw := range []string{`{"prompt_profile":"bad"}`, `{"question_tools":["x","x"]}`, `{"mcp_servers":[{"tool_slim":{"description_max_chars":-1}}]}`} {
		cfg := DefaultConfig()
		if json.Unmarshal([]byte(raw), &cfg) != nil {
			t.Fatal("fixture")
		}
		if validateDiet(cfg) == nil {
			t.Fatal("accepted invalid diet config")
		}
	}
	for _, names := range [][]string{nil, {}, {"ha_get_state"}} {
		cfg := DefaultConfig()
		cfg.QuestionTools = names
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		var got Config
		if json.Unmarshal(raw, &got) != nil || !reflect.DeepEqual(got.QuestionTools, names) {
			t.Fatal("nil/empty question_tools roundtrip lost")
		}
	}
	if defaultToolPrompt("", nil) != toolPrompt || defaultToolPrompt("full", nil) != toolPrompt {
		t.Fatal("full default changed")
	}
	compact := defaultToolPrompt("compact", nil)
	if utf8.RuneCountInString(compact) >= utf8.RuneCountInString(toolPrompt)/2 {
		t.Fatal("compact prompt not halved")
	}
	for _, name := range []string{"get_quasar_bridge_config", "get_quasar_bridge_routing", "play_music", "get_airplay_status"} {
		prompt := defaultToolPrompt("compact", []llm.Tool{definition(name, "", nil, nil)})
		if len(prompt) <= len(compact) {
			t.Fatalf("missing capability instructions for %s", name)
		}
	}
}
