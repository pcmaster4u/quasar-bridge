package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"time"

	"quasarbridge/internal/assistant"
	"quasarbridge/internal/bridge"
)

func measureDiet(ctx context.Context, cfg config, out io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	// Construct capabilities without starting services or performing prefetch.
	tools := &assistant.Tools{Config: cfg.AssistantTools, TTSMarkup: cfg.LLMTTSMarkup}
	engine := &bridge.Engine{SystemPrompt: cfg.LLMSystemPrompt, TTSMarkup: cfg.LLMTTSMarkup}
	report, err := assistant.MeasureInput(ctx, tools, engine.InputPromptParts())
	raw, encodeErr := json.Marshal(report, json.Deterministic(true))
	if encodeErr != nil {
		return fmt.Errorf("cannot encode input measurement")
	}
	if _, writeErr := fmt.Fprintln(out, string(raw)); writeErr != nil {
		return writeErr
	}
	return err
}
