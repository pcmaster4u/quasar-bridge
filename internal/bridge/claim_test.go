package bridge

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	response "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_response"
	header "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/common/event_header"
	server "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/server"
	"quasarbridge/internal/dialogue"
	"quasarbridge/internal/llm"
	"quasarbridge/internal/wire"
)

type claimFunc func(context.Context, string, string) (bool, error)

func (f claimFunc) Claim(ctx context.Context, key, speaker string) (bool, error) {
	return f(ctx, key, speaker)
}

func TestClaimModes(t *testing.T) {
	for _, tc := range []struct {
		mode, route string
		won         bool
		err         error
		allowed     bool
		calls       int
	}{
		{"off", "llm", false, nil, true, 0},
		{"", "home", false, nil, true, 0},
		{"observe", "llm", false, nil, true, 1},
		{"observe", "home", false, nil, true, 1},
		{"enforce", "llm", false, nil, false, 1},
		{"enforce", "home", false, nil, false, 1},
		{"enforce", "llm", true, nil, true, 1},
		{"enforce", "home", false, errors.New("unavailable"), true, 1},
		{"enforce", "yandex", false, nil, true, 0},
	} {
		calls := 0
		e := &Engine{ClaimMode: tc.mode, Claimer: claimFunc(func(_ context.Context, key, speaker string) (bool, error) {
			calls++
			if len(key) != 64 || speaker == "" {
				t.Error("missing anonymous identity")
			}
			return tc.won, tc.err
		})}
		if got := e.ClaimLocal(dialogue.WithSpeaker(t.Context(), "a"), "private text", tc.route); got != tc.allowed || calls != tc.calls {
			t.Fatalf("%+v: allowed=%v calls=%d", tc, got, calls)
		}
	}
}

func TestNativeClaimBeforeLocalExecution(t *testing.T) {
	for _, mode := range []string{"observe", "enforce"} {
		for _, route := range []string{"llm", "home", "yandex"} {
			t.Run(mode+"/"+route, func(t *testing.T) {
				var calls, claims atomic.Int32
				var cancels, output atomic.Int32
				e := &Engine{ClaimMode: mode, Claimer: claimFunc(func(context.Context, string, string) (bool, error) { claims.Add(1); return false, nil })}
				e.Assistant = completionFunc(func(context.Context, []llm.Message, bool) (string, error) { calls.Add(1); return "ответ", nil })
				e.Home = homeFunc(func(context.Context, string) (string, error) { calls.Add(1); return "ответ", nil })
				cfg := DefaultRoutingConfig()
				cfg.Rules = nil
				cfg.DefaultRoute = route
				cfg.Classifier.Enabled = new(false)
				if err := e.SetRouting(cfg); err != nil {
					t.Fatal(err)
				}
				n := NewNative(t.Context(), func(_ context.Context, _ websocket.MessageType, data []byte) error {
					if wire.Decode(data, wire.ClientToServer).Kind() == "CancelRequest" {
						cancels.Add(1)
					}
					return nil
				}, func(context.Context, websocket.MessageType, []byte) error { output.Add(1); return nil }, e)
				defer n.Close()
				ctx, cancel := context.WithCancel(dialogue.WithSpeaker(t.Context(), "speaker"))
				p := &nativeRequest{id: "claim-test", text: "вопрос о состоянии", ctx: ctx, cancel: cancel}
				// A retained canceled request suppresses late cloud events until expiry.
				p.expires = time.NewTimer(time.Hour)
				n.requests[p.id] = p
				n.ProgressAfter = time.Hour
				n.maybeResolve(p)
				n.wg.Wait()
				local := route != "yandex"
				wantCalls := int32(0)
				if local && mode == "observe" {
					wantCalls = 1
				}
				wantClaims := int32(0)
				if local {
					wantClaims = 1
				}
				if calls.Load() != wantCalls || claims.Load() != wantClaims {
					t.Fatalf("calls=%d claims=%d", calls.Load(), claims.Load())
				}
				if local && mode == "enforce" {
					if !p.canceled || p.ctx.Err() == nil || p.streaming || len(p.progressAttempts) != 0 {
						t.Fatal("loser started progress or was not canceled")
					}
					if cancels.Load() != 1 || output.Load() != 0 {
						t.Fatal("loser must cancel cloud without replying")
					}
					if err := n.Server(t.Context(), websocket.MessageBinary, refusalClaimFrame(p.id)); err != nil {
						t.Fatal(err)
					}
					if output.Load() != 0 {
						t.Fatal("late cloud reply escaped cancellation")
					}
				}
			})
		}
	}
}

func refusalClaimFrame(id string) []byte {
	return aa(&server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{Header: &header.TEventHeader{RefMessageId: id}, Event: &server.TServerMessage_TEvent_AliceResponse{AliceResponse: &response.TAliceResponseProto{VoiceResponse: &response.TAliceResponseProto_TVoiceResponse{OutputSpeech: &response.TAliceResponseProto_TVoiceResponse_TOutputSpeech{Text: new("Я не знаю")}}}}}}})
}

type claimFallbackResolver struct {
	*Engine
	calls atomic.Int32
}

func (r *claimFallbackResolver) Fallback(context.Context, string) (Resolution, error) {
	r.calls.Add(1)
	return Resolution{Route: "llm", Answer: "ответ"}, nil
}

func TestNativeClaimFallback(t *testing.T) {
	for _, mode := range []string{"observe", "enforce"} {
		t.Run(mode, func(t *testing.T) {
			r := &claimFallbackResolver{Engine: &Engine{ClaimMode: mode, Claimer: claimFunc(func(context.Context, string, string) (bool, error) { return false, nil })}}
			n := NewNative(t.Context(), func(context.Context, websocket.MessageType, []byte) error { return nil }, func(context.Context, websocket.MessageType, []byte) error { return nil }, r)
			defer n.Close()
			ctx, cancel := context.WithCancel(dialogue.WithSpeaker(t.Context(), "a"))
			p := &nativeRequest{id: "fallback", text: "кто сейчас дома", cloud: true, ctx: ctx, cancel: cancel, expires: time.NewTimer(time.Hour)}
			n.requests[p.id] = p
			// Reuse a real refusal fixture to exercise Server's fallback branch.
			frame := refusalClaimFrame(p.id)
			if wire.Decode(frame, wire.ServerToClient).Kind() != "AliceResponse" {
				t.Fatal("invalid fixture")
			}
			if err := n.Server(t.Context(), websocket.MessageBinary, frame); err != nil {
				t.Fatal(err)
			}
			n.wg.Wait()
			want := int32(1)
			if mode == "enforce" {
				want = 0
			}
			if r.calls.Load() != want {
				t.Fatalf("fallback calls=%d", r.calls.Load())
			}
		})
	}
}
