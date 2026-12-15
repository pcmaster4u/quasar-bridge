package bridge

import (
	"encoding/binary"
	"log/slog"
	"slices"
	"time"

	"github.com/coder/websocket"
	directive "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/directives"
	response "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_response"
	header "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/common/event_header"
	stream "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/stream_control"
	server "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/server"
	deferred "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/streaming"
	"google.golang.org/protobuf/encoding/protowire"
	"quasarbridge/internal/reply"
	"quasarbridge/internal/wire"
)

// progress starts only after the executor is known. Stop joins the pump so no
// partial can race with the final answer or continue after cancellation.
func (n *Native) progress(p *nativeRequest) func() {
	return n.progressWithDelay(p, n.ProgressAfter)
}

func (n *Native) progressWithDelay(p *nativeRequest, after time.Duration) func() {
	ready := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan struct{})
	n.wg.Go(func() {
		defer close(done)
		signaled := false
		defer func() {
			if !signaled {
				close(ready)
			}
		}()
		timer := time.NewTimer(after)
		defer timer.Stop()
		select {
		case <-stop:
			return
		case <-p.ctx.Done():
			return
		case <-timer.C:
		}
		n.mu.Lock()
		if p.canceled || p.ctx.Err() != nil {
			n.mu.Unlock()
			return
		}
		p.local = true
		p.streaming = true
		p.responseID = newID()
		p.ttsID = newID()
		p.progressTTS = p.ttsID
		p.progressAttempts = []string{p.ttsID}
		p.progressAccepted = ""
		p.progressAudioDone = make(chan struct{})
		n.tts[p.ttsID] = p
		n.mu.Unlock()
		if p.gated || p.cloud {
			if n.sendCancel(p.ctx, p.id) != nil {
				p.cancel()
				return
			}
		} else {
			if n.ack(p) != nil {
				p.cancel()
				return
			}
		}
		if n.beginDeferred(p) != nil {
			p.cancel()
			return
		}
		close(ready)
		signaled = true
		slog.Info("native_progress_started", "request", requestTag(p.id))
		interval := n.ProgressInterval
		if interval <= 0 {
			interval = 4 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-p.ctx.Done():
				return
			case <-ticker.C:
				if err := n.deferredPart(p, "", "", false); err != nil {
					p.cancel()
					return
				}
			}
		}
	})
	if after == 0 {
		<-ready
	}
	return func() { close(stop); <-done }
}
func (p *nativeRequest) applicationID() string {
	if id := p.request.GetHeader().GetRequestId(); id != "" {
		return id
	}
	return p.id
}
func (n *Native) beginDeferred(p *nativeRequest) error {
	n.mu.Lock()
	openStream := p.cloudEnvelope
	n.mu.Unlock()
	if openStream {
		// The station already holds the cloud's streaming envelope with its
		// placeholder and animation. A second envelope for the same request
		// leaves it waiting forever; continue the open stream instead.
		slog.Info("native_progress_on_cloud_stream", "request", requestTag(p.id))
		return n.continueDeferred(p)
	}
	r :=&response.TAliceResponseProto{Header: &response.TAliceResponseProto_THeader{RequestId: new(p.applicationID()), ResponseId: new(p.responseID), DialogId: new(p.request.GetHeader().GetDialogId()), SequenceNumber: new(p.request.GetHeader().GetSequenceNumber())}, VoiceResponse: &response.TAliceResponseProto_TVoiceResponse{HasVoiceResponse: true, OutputSpeech: &response.TAliceResponseProto_TVoiceResponse_TOutputSpeech{Text: new("")}}, Response: &response.TAliceResponseProto_TResponse{IsStreaming: true, Directives: []*directive.TDirective{{Type: "client_action", Name: "tts_play_placeholder"}}}}
	// Station schedules post-speech listening from the initial stream envelope.
	// Only retry is guaranteed informational; other routes may start silent media.
	r.VoiceResponse.ShouldListen = n.ShouldListen && p.listenOnStreamStart && reply.ListeningAllowed(p.ctx)
	m := &server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{Header: &header.TEventHeader{MessageId: newID(), RefMessageId: p.id}, Event: &server.TServerMessage_TEvent_AliceResponse{AliceResponse: r}}}}
	b, err := (wire.Frame{Server: m, Prefix: []byte("AAPI")}).Marshal()
	if err != nil {
		return err
	}
	if err := n.down(p.ctx, websocket.MessageBinary, b); err != nil {
		return err
	}
	return n.continueDeferred(p)
}

// continueDeferred sends the first empty chunk and starts the placeholder
// synthesis that supplies the provider's Opus headers.
func (n *Native) continueDeferred(p *nativeRequest) error {
	if err := n.deferredPart(p, "", "", false); err != nil {
		return err
	}
	// Obtain the provider's actual Opus headers; its speech payload is discarded.
	if err := n.synthesize(p, "а"); err != nil {
		return err
	}
	n.watchProgress(p)
	n.retryProgressTTS(p)
	return nil
}

// retryProgressTTS re-sends the placeholder synthesis while the cloud stays
// silent. Every attempt has its own message id; the first TtsSpeak to arrive
// wins (acceptProgressLocked) and the other attempts become stale.
func (n *Native) retryProgressTTS(p *nativeRequest) {
	after, retries := n.ProgressTTSRetryAfter, n.ProgressTTSRetries
	if after <= 0 || retries <= 0 {
		return
	}
	n.wg.Go(func() {
		for range retries {
			timer := time.NewTimer(after)
			select {
			case <-p.ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			n.mu.Lock()
			if p.canceled || p.progressFailed || p.progressAccepted != "" || p.audioStarted {
				n.mu.Unlock()
				return
			}
			id := newID()
			p.progressAttempts = append(p.progressAttempts, id)
			p.ttsID, p.progressTTS = id, id
			n.tts[id] = p
			attempt := len(p.progressAttempts)
			n.mu.Unlock()
			slog.Info("native_progress_tts_retry", "request", requestTag(p.id), "attempt", attempt)
			if err := n.synthesizeID(p, id, "а"); err != nil {
				return
			}
		}
	})
}

// acceptProgressLocked runs under n.mu for a TtsSpeak matched to p, before its
// header is rewritten.
func (n *Native) acceptProgressLocked(p *nativeRequest, h *header.TEventHeader) {
	if p.progressAccepted != "" || len(p.progressAttempts) == 0 {
		return
	}
	id := ""
	for _, candidate := range []string{h.GetRefMessageId(), h.GetSubRequestRef().GetMessageId(), h.GetSubRequestRef().GetRequestId()} {
		if slices.Contains(p.progressAttempts, candidate) {
			id = candidate
			break
		}
	}
	if id == "" {
		return
	}
	p.progressAccepted = id
	p.ttsID, p.progressTTS = id, id
	for _, other := range p.progressAttempts {
		if other != id {
			delete(n.tts, other)
			n.stale[other] = p
		}
	}
}

// staleLocked reports the request of a losing placeholder synthesis.
func (n *Native) staleLocked(h *header.TEventHeader) *nativeRequest {
	if h == nil || len(n.stale) == 0 {
		return nil
	}
	for _, id := range []string{h.GetRefMessageId(), h.GetSubRequestRef().GetMessageId(), h.GetSubRequestRef().GetRequestId()} {
		if q := n.stale[id]; q != nil {
			return q
		}
	}
	return nil
}
func (n *Native) deferredPart(p *nativeRequest, text, voice string, last bool) error {
	if err := p.ctx.Err(); err != nil {
		return err
	}
	p.partial++
	base := &deferred.TDeferedAliceResponseProto_TBaseResponse{}
	if last {
		silentPlayback := n.hasSilentPlayback(p)
		base.ShouldListen = n.ShouldListen && !silentPlayback && reply.ListeningAllowed(p.ctx)
		if silentPlayback {
			voice = ""
		}
		base.Directives = n.takeSound(p)
	}
	if text != "" {
		base.Text = new(text)
	}
	// Older Station SDKs still consume reserved field 2 (Voice), separately
	// from Text. Observed cloud responses send speech deltas here.
	unknown := protowire.AppendTag(nil, 2, protowire.BytesType)
	unknown = protowire.AppendString(unknown, voice)
	base.ProtoReflect().SetUnknown(unknown)
	r := &deferred.TDeferedAliceResponseProto{RequestId: p.applicationID(), ResponsePartialNum: p.partial, IsLast: last, TDeferredResponse: &deferred.TDeferedAliceResponseProto_BaseResponse{BaseResponse: base}}
	m := &server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{Header: &header.TEventHeader{MessageId: newID(), RefMessageId: p.id}, Event: &server.TServerMessage_TEvent_DeferredAliceResponse{DeferredAliceResponse: r}}}}
	b, err := (wire.Frame{Server: m, Prefix: []byte("AAPI")}).Marshal()
	if err != nil {
		return err
	}
	if err := n.down(p.ctx, websocket.MessageBinary, b); err != nil {
		return err
	}
	n.captureDelivered(p, text, last, len(base.Directives) > 0, true)
	return nil
}
func (n *Native) finishDeferred(p *nativeRequest, text, voice, speech string) error {
	select {
	case <-p.ctx.Done():
		return p.ctx.Err()
	case <-p.progressAudioDone:
	}
	if n.hasSilentPlayback(p) {
		if err := n.finishSilentAudio(p); err != nil {
			return err
		}
		return n.deferredPart(p, text, voice, true)
	}
	n.mu.Lock()
	p.ttsID = newID()
	n.tts[p.ttsID] = p
	n.mu.Unlock()
	if err := n.deferredPart(p, text, voice, true); err != nil {
		return err
	}
	return n.synthesize(p, speech)
}

// Content audio must start after the silent Dialog player releases its focus.
func (n *Native) finishSilentAudio(p *nativeRequest) error {
	n.mu.Lock()
	p.audioWaiting = false
	end := p.audio.finishSilence()
	streamID := p.audioStream
	n.mu.Unlock()
	if err := n.down(p.ctx, websocket.MessageBinary, append(binary.BigEndian.AppendUint32(nil, streamID), end...)); err != nil {
		return err
	}
	m := &server.TServerMessage{Message: &server.TServerMessage_StreamControl{StreamControl: &stream.TStreamControl{MessageId: p.id, StreamId: int64(streamID), Action: &stream.TStreamControl_Close{Close: &stream.TStreamControl_TActionClose{}}}}}
	b, err := (wire.Frame{Server: m, Prefix: []byte("AAPI")}).Marshal()
	if err != nil {
		return err
	}
	return n.down(p.ctx, websocket.MessageBinary, b)
}

// Called under n.mu after the first synthesized segment closes. Keep the audio
// alive through final TTS synthesis, until its TtsSpeak starts the next segment.
func (n *Native) waitAudio(p *nativeRequest) {
	n.wg.Go(func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-p.ctx.Done():
				return
			case <-ticker.C:
				n.mu.Lock()
				if p.canceled || !p.audioWaiting {
					n.mu.Unlock()
					return
				}
				b := append(binary.BigEndian.AppendUint32(nil, p.audioStream), p.audio.silence()...)
				err := n.down(p.ctx, websocket.MessageBinary, b)
				n.mu.Unlock()
				if err != nil {
					p.cancel()
					return
				}
			}
		}
	})
}
