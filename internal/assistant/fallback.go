package assistant

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"quasarbridge/internal/llm"
)

func (a *Agent) complete(ctx context.Context, messages []llm.Message, structured bool, historyRead *bool) (string, error) {
	// Classify only the last user turn. Commands keep the existing agent budget.
	question := false
	if a.Fallback != nil && !structured {
		for i := len(messages) - 1; i >= 0; i-- {
			if messages[i].Role == "user" {
				question = InformationalQuestion(messages[i].Content)
				break
			}
		}
	}
	primaryTimeout := 65 * time.Second
	if question {
		primaryTimeout = cmp.Or(a.PrimaryTimeout, 10*time.Second)
	}
	start := time.Now()
	ctx, calls := withToolRecorder(ctx)
	primaryCtx, cancelPrimary := context.WithTimeout(ctx, primaryTimeout)
	answer, err := a.completeOnce(primaryCtx, messages, structured, historyRead)
	if question && errors.Is(primaryCtx.Err(), context.DeadlineExceeded) {
		answer, err = "", context.DeadlineExceeded
	}
	cancelPrimary()
	primaryMS := time.Since(start).Milliseconds()
	if !question || ctx.Err() != nil || *historyRead {
		return answer, err
	}
	// The primary may have run a state-changing tool before failing. Repeating it
	// through another model would do the action twice, so any call outside the
	// read-only set (the question toolset or built-in readers) blocks the fallback.
	if errors.Is(err, context.Canceled) || !calls.onlyReadOnly() {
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
	fallbackCtx, cancelFallback := context.WithTimeout(ctx, cmp.Or(a.FallbackTimeout, 15*time.Second))
	defer cancelFallback()
	fallbackAnswer, fallbackErr := a.Fallback.completeOnce(fallbackCtx, messages, false, &private)
	if fallbackCtx.Err() != nil {
		fallbackErr = fallbackCtx.Err()
	}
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
	// Check the first sentence before collapsing whitespace, so line breaks
	// also delimit the opening statement.
	answer = strings.TrimSpace(answer)
	if end := strings.IndexAny(answer, ".!?…\n"); end >= 0 {
		answer = answer[:end]
	}
	answer = strings.ReplaceAll(strings.ToLower(strings.Join(strings.Fields(answer), " ")), "ё", "е")
	// An opening about missing evidence of an event can be followed by a
	// separate factual clause. In that form, judge the following clause.
	for _, lead := range []string{"нет данных о том, что ", "у меня нет данных о том, что "} {
		if reported, ok := strings.CutPrefix(answer, lead); ok {
			if _, clause, ok := strings.Cut(reported, ", "); ok && !strings.Contains(clause, "не могу") && !strings.Contains(clause, "не знаю") && !strings.Contains(clause, "нет ") {
				answer = clause
			}
			break
		}
	}
	// Whole phrases about missing data: bare «отсутствует»/«недоступен» are
	// normal state answers («Илай отсутствует дома», «Кондиционер недоступен»).
	for _, phrase := range []string{"недостаточно данных", "не удалось найти", "нет данных", "нет информации", "нет сведений", "не нашел", "не нашла", "нет доступа", "не могу найти", "не имею доступа", "данные отсутствуют", "информация отсутствует", "отсутствуют данные", "отсутствует информация", "данные недоступны", "информация недоступна", "не могу определить", "не знаю"} {
		if strings.Contains(answer, phrase) {
			return true
		}
	}
	return false
}
