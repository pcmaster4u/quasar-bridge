package bridge

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	header "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/common/event_header"
	tts "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/tts_speak"
	server "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/server"
	"quasarbridge/internal/wire"
)

func TestProgressWatchdogReleasesFinalAndDropsLateAttempts(t *testing.T) {
	for _, speak := range []bool{false, true} {
		t.Run(map[bool]string{false: "no_tts", true: "tts_without_audio"}[speak], func(t *testing.T) {
			n, p, up, down := refusalTestNative(t, nil)
			n.ProgressInterval = time.Hour
			n.ProgressWatchdogAfter = 80 * time.Millisecond
			n.ProgressTTSRetryAfter = 5 * time.Millisecond
			stop := n.progressWithDelay(p, 0)
			var attempts []string
			deadline := time.After(time.Second)
			for len(attempts) < 3 {
				select {
				case f := <-up:
					if f.Kind() == "TtsGenerate" {
						attempts = append(attempts, f.Client.GetEvent().GetHeader().GetMessageId())
					}
				case <-deadline:
					t.Fatal("missing placeholder retries")
				}
			}
			if speak {
				b := aa(&server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{Header: &header.TEventHeader{RefMessageId: attempts[0], StreamId: new(int64(91))}, Event: &server.TServerMessage_TEvent_TtsSpeak{TtsSpeak: &tts.TTtsSpeak{Format: "audio/opus"}}}}})
				if err := n.Server(t.Context(), websocket.MessageBinary, b); err != nil {
					t.Fatal(err)
				}
			}
			stop()
			result := make(chan error, 1)
			go func() {
				result <- n.finishDeferred(p, "Готовый ответ", "Готовый ответ", "Готовый ответ")
			}()
			select {
			case err := <-result:
				t.Fatalf("final released before watchdog: %v", err)
			case <-time.After(5 * time.Millisecond):
			}
			select {
			case err := <-result:
				if err != nil {
					t.Fatal(err)
				}
			case <-deadline:
				t.Fatal("final stuck after retries exhausted")
			}
			n.mu.Lock()
			failed, released := p.progressFailed, p.progressReleased
			n.mu.Unlock()
			if !failed || !released {
				t.Fatal("watchdog did not release progress")
			}
			// The next synthesis is the answer, with a fresh id.
			select {
			case f := <-up:
				if f.Kind() != "TtsGenerate" || f.Client.GetEvent().GetTtsGenerate().GetText() != "Готовый ответ" {
					t.Fatal("no final synthesis")
				}
				finalID := f.Client.GetEvent().GetHeader().GetMessageId()
				for _, id := range attempts {
					if id == finalID {
						t.Fatal("final reused placeholder id")
					}
				}
				for len(down) > 0 {
					<-down
				}
				for _, id := range attempts {
					feedSpeech(t, n, id, 92, false)
				}
				if len(down) != 0 {
					t.Fatal("late placeholder reached speaker")
				}
				feedSpeech(t, n, finalID, 93, false)
				if len(down) == 0 {
					t.Fatal("final audio suppressed")
				}
			case <-deadline:
				t.Fatal("missing final synthesis")
			}
		})
	}
}

func TestProgressWatchdogLeavesSuccessfulPlaceholderAlone(t *testing.T) {
	n, p, up, _ := refusalTestNative(t, nil)
	n.ProgressWatchdogAfter = 30 * time.Millisecond
	n.ProgressTTSRetries = 0
	stop := n.progressWithDelay(p, 0)
	defer stop()
	var id string
	for id == "" {
		if f := <-up; f.Kind() == "TtsGenerate" {
			id = f.Client.GetEvent().GetHeader().GetMessageId()
		}
	}
	feedSpeech(t, n, id, 72, false)
	time.Sleep(60 * time.Millisecond)
	n.mu.Lock()
	failed := p.progressFailed
	n.mu.Unlock()
	if failed {
		t.Fatal("watchdog retired working audio")
	}
}

func TestProgressWatchdogSurvivesRetrySendFailure(t *testing.T) {
	n, p, _, _ := refusalTestNative(t, nil)
	n.ProgressWatchdogAfter = 40 * time.Millisecond
	n.ProgressTTSRetryAfter = 5 * time.Millisecond
	send := n.up
	var attempts atomic.Int32
	n.up = func(ctx context.Context, k websocket.MessageType, b []byte) error {
		if wire.Decode(b, wire.ClientToServer).Kind() == "TtsGenerate" && attempts.Add(1) == 2 {
			return errors.New("unavailable")
		}
		return send(ctx, k, b)
	}
	stop := n.progressWithDelay(p, 0)
	stop()
	result := make(chan error, 1)
	go func() { result <- n.finishDeferred(p, "Ответ", "Ответ", "Ответ") }()
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("failed retry left final suspended")
	}
	if attempts.Load() != 3 {
		t.Fatal("missing final synthesis after retry failure")
	}
}

func TestProgressWatchdogWaitHonorsCancellation(t *testing.T) {
	n, p, _, _ := refusalTestNative(t, nil)
	stop := n.progressWithDelay(p, 0)
	stop()
	p.cancel()
	if err := n.finishDeferred(p, "Ответ", "Ответ", "Ответ"); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
