package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"time"

	"quasarbridge/internal/assistant"
	"quasarbridge/internal/bridge"
	"quasarbridge/internal/update"
)

func measureDiet(ctx context.Context, cfg config, out io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	// Construct capabilities without starting services or performing prefetch.
	tools := &assistant.Tools{Config: cfg.AssistantTools, TTSMarkup: cfg.LLMTTSMarkup, Updater: update.New(""), Configuration: &configurationControl{active: cfg}}
	if cfg.Mode == "hybrid" && !cfg.AirPlay.Disabled {
		tools.AirPlay = &airPlayControl{}
	}
	if cfg.AssistantTools.PlaySound && cfg.AssistantTools.Web && musicBaseURL(cfg) != "" {
		tools.Playback = &assistant.MusicPlayback{}
	}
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
