package assistant

import (
	"context"
	"encoding/json/v2"
	"errors"
	"sort"
	"strings"
	"unicode/utf8"
)

type InputToolSize struct {
	Server           string `json:"server"`
	Name             string `json:"name"`
	NameChars        int    `json:"name_chars"`
	DescriptionChars int    `json:"description_chars"`
	ParametersChars  int    `json:"parameters_json_chars"`
	JSONChars        int    `json:"tool_json_chars"`
	SlimChars        int    `json:"slim_json_chars"`
}

type InputMeasurement struct {
	Tools                      []InputToolSize `json:"tools"`
	OriginalToolsChars         int             `json:"original_tools_json_chars"`
	ConfiguredToolsChars       int             `json:"configured_tools_json_chars"`
	QuestionToolsChars         int             `json:"question_tools_json_chars"`
	PromptParts                map[string]int  `json:"prompt_parts_chars"`
	FullPromptChars            int             `json:"full_prompt_chars"`
	CompactPromptChars         int             `json:"compact_prompt_chars"`
	QuestionCompactPromptChars int             `json:"question_compact_prompt_chars"`
	Statuses                   []MCPStatus     `json:"mcp_status"`
}

func jsonChars(value any) int {
	raw, _ := json.Marshal(value)
	return utf8.RuneCount(raw)
}

// MeasureInput performs the same discovery as CheckMCP, without tools/call or
// any model request. Output contains only names and counts, never prompt text,
// schemas, credentials, endpoints, arguments or results.
// baseParts must describe the actual caller's system message (including TTS).
func MeasureInput(ctx context.Context, t *Tools, baseParts map[string]string) (InputMeasurement, error) {
	if err := validateDiet(t.Config); err != nil {
		return InputMeasurement{}, err
	}
	if err := validateMCP(t.Config.MCPServers); err != nil {
		return InputMeasurement{}, err
	}
	tools, close := t.ForRequest(ctx)
	defer close()
	original := t.Definitions()
	report := InputMeasurement{PromptParts: map[string]int{}}
	for _, def := range original {
		report.Tools = append(report.Tools, InputToolSize{Server: "builtin", Name: def.Function.Name,
			NameChars: jsonChars(def.Function.Name), DescriptionChars: jsonChars(def.Function.Description),
			ParametersChars: jsonChars(def.Function.Parameters), JSONChars: jsonChars(def), SlimChars: jsonChars(def)})
	}
	failed := false
	if request, ok := tools.(*mcpRequestTools); ok {
		for _, connection := range request.connections {
			if connection == nil {
				continue
			}
			report.Statuses = append(report.Statuses, connection.status)
			failed = failed || connection.status.Error != ""
			for _, f := range connection.functions {
				original = append(original, f.definition)
				report.Tools = append(report.Tools, InputToolSize{
					Server: connection.config.Name, Name: f.original,
					NameChars:        jsonChars(f.definition.Function.Name),
					DescriptionChars: jsonChars(f.definition.Function.Description),
					ParametersChars:  jsonChars(f.definition.Function.Parameters),
					JSONChars:        jsonChars(f.definition), SlimChars: jsonChars(slimTool(f.definition, connection.config.ToolSlim)),
				})
			}
		}
	}
	sort.Slice(report.Tools, func(i, j int) bool { return report.Tools[i].JSONChars > report.Tools[j].JSONChars })
	report.OriginalToolsChars = jsonChars(original)
	report.ConfiguredToolsChars = jsonChars(tools.Definitions())
	question := tools
	if t.Config.QuestionTools != nil {
		question = questionToolset(tools, t.Config.QuestionTools)
	}
	report.QuestionToolsChars = jsonChars(question.Definitions())
	// Decompose the existing default prompt at stable capability boundaries.
	common := strings.TrimPrefix(toolPrompt, configurationPrompt)
	common, music, _ := strings.Cut(common, "Когда просят включить музыку с сайта")
	music, airplay, _ := strings.Cut(music, "Если доступны инструменты AirPlay")
	parts := map[string]string{
		"assistant.routing":       routingPrompt,
		"assistant.configuration": strings.TrimPrefix(configurationPrompt, routingPrompt),
		"assistant.common":        common,
		"assistant.music":         "Когда просят включить музыку с сайта" + music,
		"assistant.airplay":       "Если доступны инструменты AirPlay" + airplay,
	}
	if strings.TrimSpace(t.Config.SystemPrompt) != "" {
		parts = map[string]string{"assistant.custom": t.Config.SystemPrompt}
	}
	base := 0
	for name, part := range baseParts {
		report.PromptParts[name] = utf8.RuneCountInString(part)
		base += utf8.RuneCountInString(part)
	}
	if status, ok := tools.(interface{ ToolStatus() string }); ok {
		n := utf8.RuneCountInString("\n" + status.ToolStatus())
		report.PromptParts["runtime.status"] = n
		base += n
	}
	full := 0
	for name, part := range parts {
		report.PromptParts[name] = utf8.RuneCountInString(part)
		full += utf8.RuneCountInString(part)
	}
	compact, questionCompact := full, full
	if strings.TrimSpace(t.Config.SystemPrompt) == "" {
		compact = utf8.RuneCountInString(defaultToolPrompt("compact", tools.Definitions()))
		questionCompact = utf8.RuneCountInString(defaultToolPrompt("compact", question.Definitions()))
	}
	questionBase := base - report.PromptParts["runtime.status"]
	if status, ok := question.(interface{ ToolStatus() string }); ok {
		questionBase += utf8.RuneCountInString("\n" + status.ToolStatus())
	}
	// The Agent inserts one newline before each incoming system message. The
	// caller includes it in baseParts; a live snapshot is not fetched here.
	report.FullPromptChars, report.CompactPromptChars, report.QuestionCompactPromptChars = base+full, base+compact, questionBase+questionCompact
	report.PromptParts["snapshot.instructions_if_present"] = utf8.RuneCountInString(snapshotPrompt)
	if failed {
		return report, errors.New("one or more MCP servers are unavailable; measurement is incomplete")
	}
	return report, nil
}
