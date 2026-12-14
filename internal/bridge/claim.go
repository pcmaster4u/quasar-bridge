package bridge

import (
	"context"
	"log/slog"
	"time"

	"quasarbridge/internal/claim"
	"quasarbridge/internal/dialogue"
)

// ClaimLocal is called after routing, before local execution or progress starts.
func (e *Engine) ClaimLocal(ctx context.Context, text, route string) bool {
	if (route != "llm" && route != "home" && route != "assist") || (e.ClaimMode != "observe" && e.ClaimMode != "enforce") || e.Claimer == nil {
		return true
	}
	speaker := dialogue.SpeakerKey(ctx)
	won, err := e.Claimer.Claim(ctx, claim.Key(text, time.Now()), speaker)
	if err != nil {
		won = true
	}
	slog.Info("native_claim_duplicate", "speaker", speaker, "won", won, "mode", e.ClaimMode, "fail_open", err != nil)
	return won || e.ClaimMode != "enforce"
}

func (n *Native) claimLocal(p *nativeRequest, text, route string) bool {
	if c, ok := n.resolver.(interface {
		ClaimLocal(context.Context, string, string) bool
	}); ok && !c.ClaimLocal(p.ctx, text, route) {
		n.discardStale(p)
		return false
	}
	return p.ctx.Err() == nil
}
