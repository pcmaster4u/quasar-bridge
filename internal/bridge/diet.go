package bridge

import "strings"

// InputPromptParts shares the exact base prompt used by Fallback with the
// read-only input-size diagnostic. It never includes a user's request.
func (e *Engine) InputPromptParts() map[string]string {
	system := e.SystemPrompt
	if strings.TrimSpace(system) == "" {
		system = defaultSystemPrompt
	}
	return map[string]string{"bridge.system": system, "bridge.tts": e.ttsInstructions(), "bridge.separator": "\n"}
}
