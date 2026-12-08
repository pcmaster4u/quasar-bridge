package bridge

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"time"
)

// streamKeepAliveMax bounds the pause between empty chunks: the station drops
// a streamed answer that stays silent for 10 s.
const streamKeepAliveMax = 3 * time.Second

// streamedFallbackLocked hands a refused neural answer to the model. By then
// the cloud's streaming envelope has already reached the station, which waits
// only ~10 s for the stream to go on, while the model answers in 8–16 s. So
// the station is kept waiting with empty chunks of that same stream, and the
// answer goes as its last chunk with fresh speech. Called with n.mu held.
func (n *Native) streamedFallbackLocked(p *nativeRequest, resolver FallbackResolver) {
	p.local = true
	if n.OnRoute != nil {
		n.OnRoute(p.id, "llm")
	}
	query := p.text
	n.wg.Go(func() {
		_ = n.sendCancel(p.ctx, p.id)
		stop := n.keepStreamAlive(p)
		result, err := resolver.Fallback(p.ctx, query)
		stop()
		if p.ctx.Err() != nil {
			return
		}
		if errors.Is(err, context.Canceled) {
			n.discardStale(p)
			return
		}
		if err != nil {
			n.discardSound(p)
			result.Route = "llm"
			result.Answer = "Сейчас не получилось получить ответ локальной модели."
		}
		text := result.Answer
		voice, speech := text, cmp.Or(result.speech, text)
		if result.Route == "llm" {
			voice, speech = speechText(voice), speechText(speech)
		}
		silent := n.hasSilentPlayback(p)
		n.mu.Lock()
		p.ttsID = newID()
		n.tts[p.ttsID] = p
		n.mu.Unlock()
		err = n.deferredPart(p, text, voice, true)
		if err == nil {
			n.captureDelivered(p, text, true, silent, true)
			if !silent {
				err = n.synthesize(p, speech)
			}
		}
		if err != nil {
			slog.Warn("native_reply_failed", "request", requestTag(p.id))
		}
		slog.Info("native_fallback", "request", requestTag(p.id), "route", "llm", "streamed", true)
	})
}

// keepStreamAlive sends empty chunks of the request's stream until stopped.
// Stop joins the sender, so no empty chunk can follow the final one.
func (n *Native) keepStreamAlive(p *nativeRequest) func() {
	stop, done := make(chan struct{}), make(chan struct{})
	interval := n.ProgressInterval
	if interval <= 0 || interval > streamKeepAliveMax {
		interval = streamKeepAliveMax
	}
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if err := n.deferredPart(p, "", "", false); err != nil {
				return
			}
			select {
			case <-stop:
				return
			case <-p.ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { close(stop); <-done }
}

