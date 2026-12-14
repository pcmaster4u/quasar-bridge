package bridge

import (
	"context"
	"errors"
	"quasarbridge/internal/assist"
	"quasarbridge/internal/dialogue"
)

type AssistHandler interface {
	Process(context.Context, string, string) assist.Result
}

func (e *Engine) resolveAssist(ctx context.Context, text string, ticket dialogue.Ticket) (Resolution, error) {
	r := Resolution{Route: "assist"}
	if e.Assist == nil {
		return r, errors.New("Assist is unavailable")
	}
	question := e.stripModelPrefix(text)
	answer := e.Assist.Process(ctx, dialogue.SpeakerKey(ctx), question)
	if !e.dialogue().Current(ctx, ticket) {
		return r, context.Canceled
	}
	switch answer.Status {
	case assist.NoMatch:
		return e.Fallback(ctx, text)
	case assist.Matched:
		if !e.dialogue().CommitRoute(ctx, ticket, "assist", question, answer.Speech, false) {
			return r, context.Canceled
		}
		r.Answer = answer.Speech
		return r, nil
	default:
		if answer.Err != nil {
			return r, answer.Err
		}
		return r, errors.New("Assist failed")
	}
}
