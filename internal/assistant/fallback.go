package assistant

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"quasarbridge/internal/llm"
)

func (a *Agent) complete(ctx context.Context, messages []llm.Message, structured bool, historyRead *bool) (string, error) {
	start := time.Now()
	ctx, calls := withToolRecorder(ctx)
	answer, err := a.completeOnce(ctx, messages, structured, historyRead)
	primaryMS := time.Since(start).Milliseconds()
	if a.Fallback == nil || structured || ctx.Err() != nil || *historyRead {
		return answer, err
	}
	// Never retry commands with another model: repeating a modifying tool call
	// could execute the user's action twice. Classify only the last user turn.
	question := false
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			question = InformationalQuestion(messages[i].Content)
			break
		}
	}
	// The primary may have run a state-changing tool before failing. Repeating it
	// through another model would do the action twice, so any call outside the
	// read-only set (the question toolset or built-in readers) blocks the fallback.
	if !question || errors.Is(err, context.Canceled) || !calls.onlyReadOnly() {
		return answer, err
	}
	reason := ""
	if err != nil {
		reason = "error"
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "timeout"
		}
	} else if fallbackNoData(answer) {
		reason = "no_data"
	}
	if reason == "" {
		return answer, err
	}
	attrs := []any{"reason", reason, "primary_ms", primaryMS}
	if err != nil {
		attrs = append(attrs, "error", err.Error())
	}
	slog.Info("llm_fallback", attrs...)
	start = time.Now()
	private := false
	fallbackAnswer, fallbackErr := a.Fallback.completeOnce(ctx, messages, false, &private)
	// Preserve the dialogue privacy barrier even if the fallback later fails.
	*historyRead = *historyRead || private
	// still_no_data counts questions neither model could answer.
	done := []any{"reason", reason, "ok", fallbackErr == nil, "still_no_data", fallbackErr == nil && fallbackNoData(fallbackAnswer), "fallback_ms", time.Since(start).Milliseconds()}
	for _, entry := range []struct {
		key    string
		client Chatter
	}{{"primary_model", a.Client}, {"fallback_model", a.Fallback.Client}} {
		if client, ok := entry.client.(*llm.Client); ok && client != nil {
			model := client.Model
			if client.SubscriptionModel != nil {
				model = client.SubscriptionModel()
			}
			if model != "" {
				done = append(done, entry.key, model)
			}
		}
	}
	if fallbackErr != nil {
		done = append(done, "error", fallbackErr.Error())
	}
	slog.Info("llm_fallback_done", done...)
	if fallbackErr != nil {
		return answer, err
	}
	return fallbackAnswer, nil
}

func fallbackNoData(answer string) bool {
	// Models mix NBSP, double spaces and ё/е: compare on normalized text.
	answer = strings.ReplaceAll(strings.ToLower(strings.Join(strings.Fields(answer), " ")), "ё", "е")
	for _, phrase := range []string{"недостаточно данных", "не удалось найти", "нет данных", "нет информации", "не нашел", "не нашла", "нет доступа", "не могу найти", "не имею доступа"} {
		if strings.Contains(answer, phrase) {
			return true
		}
	}
	return false
}
