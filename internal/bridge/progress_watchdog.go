package bridge

import (
	"log/slog"
	"time"

	"github.com/coder/websocket"
	stream "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/stream_control"
	server "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/server"
	"quasarbridge/internal/wire"
)

func (p *nativeRequest) releaseProgressLocked() {
	if !p.progressReleased {
		p.progressReleased = true
		close(p.progressAudioDone)
	}
}

// Outlives the keepalive pump: a ready final answer may still await headers.
func (n *Native) watchProgress(p *nativeRequest) {
	after := n.ProgressWatchdogAfter
	if after <= 0 {
		after = 4 * time.Second
	}
	n.wg.Go(func() {
		timer := time.NewTimer(after)
		defer timer.Stop()
		select {
		case <-p.ctx.Done():
			return
		case <-p.progressAudioDone:
			return
		case <-timer.C:
		}
		n.mu.Lock()
		if p.canceled || p.ctx.Err() != nil || p.progressReleased {
			n.mu.Unlock()
			return
		}
		p.progressFailed = true
		for _, id := range p.progressAttempts {
			delete(n.tts, id)
			n.stale[id] = p
		}
		for id, owner := range n.streams {
			if owner == p {
				delete(n.streams, id)
				n.blocked[id] = p
			}
		}
		started, streamID := p.audioStarted, p.audioStream
		p.audioWaiting = false
		p.audioStarted = false
		p.audioIsProgress = false
		p.audio = oggSpeech{}
		n.mu.Unlock()
		slog.Warn("native_progress_watchdog", "request", requestTag(p.id), "tts_started", started)
		if started {
			m := &server.TServerMessage{Message: &server.TServerMessage_StreamControl{StreamControl: &stream.TStreamControl{MessageId: p.id, StreamId: int64(streamID), Action: &stream.TStreamControl_Close{Close: &stream.TStreamControl_TActionClose{}}}}}
			b, err := (wire.Frame{Server: m, Prefix: []byte("AAPI")}).Marshal()
			if err == nil {
				err = n.down(p.ctx, websocket.MessageBinary, b)
			}
			if err != nil {
				p.cancel()
			}
		}
		n.mu.Lock()
		p.releaseProgressLocked()
		n.mu.Unlock()
	})
}
