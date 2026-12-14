package assistant

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"quasarbridge/internal/llm"
)

// ToolSlimConfig changes only the model-facing catalog, never the MCP schema
// or arguments sent to tools/call. Zero values preserve the existing catalog.
type ToolSlimConfig struct {
	DescriptionMaxChars   int  `json:"description_max_chars"`
	DropParamDescriptions bool `json:"drop_param_descriptions"`
	DropExamples          bool `json:"drop_examples"`
}

func validateDiet(c Config) error {
	if c.PromptProfile != "" && c.PromptProfile != "full" && c.PromptProfile != "compact" {
		return errors.New("assistant_tools.prompt_profile must be full or compact")
	}
	if len(c.QuestionTools) > 128 {
		return errors.New("assistant_tools.question_tools exceeds 128 tools")
	}
	seen := map[string]bool{}
	for _, name := range c.QuestionTools {
		if strings.TrimSpace(name) == "" || len(name) > 128 || seen[name] || strings.ContainsAny(name, "\r\n\x00") {
			return errors.New("invalid or repeated assistant_tools.question_tools name")
		}
		seen[name] = true
	}
	for _, server := range c.MCPServers {
		if server.ToolSlim.DescriptionMaxChars < 0 || server.ToolSlim.DescriptionMaxChars > 4000 {
			return errors.New("tool_slim.description_max_chars must be 0..4000")
		}
	}
	return nil
}

func slimTool(tool llm.Tool, cfg ToolSlimConfig) llm.Tool {
	if n := cfg.DescriptionMaxChars; n > 0 && utf8.RuneCountInString(tool.Function.Description) > n {
		tool.Function.Description = string([]rune(tool.Function.Description)[:n])
	}
	if cfg.DropParamDescriptions || cfg.DropExamples {
		tool.Function.Parameters = slimSchema(tool.Function.Parameters, cfg)
	}
	return tool
}

// Walk schema positions only. Property names such as "description", literal
// enum/default objects, and extension payloads must retain their exact meaning.
func slimSchema(schema map[string]any, cfg ToolSlimConfig) map[string]any {
	out := make(map[string]any, len(schema))
	child := func(v any) any {
		if m, ok := v.(map[string]any); ok {
			return slimSchema(m, cfg)
		}
		return v
	}
	for key, value := range schema {
		if key == "description" && cfg.DropParamDescriptions || key == "examples" && cfg.DropExamples {
			continue
		}
		switch key {
		case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas", "dependencies":
			if m, ok := value.(map[string]any); ok {
				copy := make(map[string]any, len(m))
				for name, v := range m {
					copy[name] = child(v)
				}
				value = copy
			}
		case "allOf", "anyOf", "oneOf", "prefixItems", "items":
			if list, ok := value.([]any); ok {
				copy := make([]any, len(list))
				for i, v := range list {
					copy[i] = child(v)
				}
				value = copy
			} else {
				value = child(value)
			}
		case "additionalProperties", "unevaluatedProperties", "additionalItems", "unevaluatedItems", "not", "if", "then", "else", "contains", "propertyNames", "contentSchema":
			value = child(value)
		}
		out[key] = value
	}
	return out
}

type selectedTools struct {
	Toolset
	definitions []llm.Tool
}

func questionToolset(tools Toolset, names []string) Toolset {
	selected := &selectedTools{Toolset: tools}
	for _, def := range tools.Definitions() {
		name := def.Function.Name
		if request, ok := tools.(*mcpRequestTools); ok {
			if tool, ok := request.tools[name]; ok {
				name = tool.function.original
			}
		}
		if slices.Contains(names, name) || slices.Contains(names, def.Function.Name) {
			selected.definitions = append(selected.definitions, def)
		}
	}
	return selected
}

func (t *selectedTools) Definitions() []llm.Tool { return t.definitions }
func (t *selectedTools) allows(name string) bool {
	for _, def := range t.definitions {
		if def.Function.Name == name {
			return true
		}
	}
	return false
}
func (t *selectedTools) Call(ctx context.Context, name, args string) (any, error) {
	if !t.allows(name) {
		return nil, errors.New("tool is unavailable for this question")
	}
	return t.Toolset.Call(ctx, name, args)
}
func (t *selectedTools) AllowedAfterHistory(name string) bool {
	if policy, ok := t.Toolset.(interface{ AllowedAfterHistory(string) bool }); ok {
		return policy.AllowedAfterHistory(name)
	}
	return (&Agent{Tools: t.Toolset}).allowedAfterHistory(name)
}
func (t *selectedTools) ToolStatus() string {
	if status, ok := t.Toolset.(interface{ ToolStatus() string }); ok {
		return status.ToolStatus()
	}
	return ""
}
func (t *selectedTools) InitialCalls(text string) []llm.FunctionCall {
	return t.InitialCallsForConversation([]llm.Message{{Role: "user", Content: text}})
}
func (t *selectedTools) InitialCallsForConversation(messages []llm.Message) []llm.FunctionCall {
	var calls []llm.FunctionCall
	if p, ok := t.Toolset.(interface {
		InitialCallsForConversation([]llm.Message) []llm.FunctionCall
	}); ok {
		calls = p.InitialCallsForConversation(messages)
	} else if p, ok := t.Toolset.(Prefetcher); ok {
		for i := len(messages) - 1; i >= 0; i-- {
			if messages[i].Role == "user" {
				calls = p.InitialCalls(messages[i].Content)
				break
			}
		}
	}
	var selected []llm.FunctionCall
	for _, call := range calls {
		if t.allows(call.Name) {
			selected = append(selected, call)
		}
	}
	return selected
}
