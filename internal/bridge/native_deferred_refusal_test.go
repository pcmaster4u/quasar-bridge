package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"
	common "github.com/skrashevich/quasar-go-genproto/proto/alice/megamind/protos/common"
	request "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_request"
	header "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/common/event_header"
	tts "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/tts_speak"
	client "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/client"
	server "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/server"
	deferred "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/streaming"
	"quasarbridge/internal/wire"
)

func TestStripRefusalLead(t *testing.T) {
	for in, want := range map[string]string{
		"честно — не знаю. откройте кран": "не знаю. откройте кран",
		"если честно, не могу ответить":   "не могу ответить",
		"честность — лучшая политика":     "честность — лучшая политика",
		"честно": "",
		"сегодня хорошая погода": "сегодня хорошая погода",
	} {
		if got := stripRefusalLead(in); got != want {
			t.Errorf("stripRefusalLead(%q) = %q, want %q", in, got, want)
		}
	}
	if !IsRefusal(" Честно — не знаю. Откройте кран и проверьте.") {
		t.Error("«Честно — не знаю» not treated as refusal")
	}
	if IsRefusal("Честно говоря, сегодня хорошая погода, не знаю как вам.") {
		t.Error("benign answer treated as refusal")
	}
}

func deferredChunk(ref, text string) []byte {
	base := &deferred.TDeferedAliceResponseProto_TBaseResponse{Text: &text}
	return aa(&server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{
		Header: &header.TEventHeader{RefMessageId: ref},
		Event:  &server.TServerMessage_TEvent_DeferredAliceResponse{DeferredAliceResponse: &deferred.TDeferedAliceResponseProto{TDeferredResponse: &deferred.TDeferedAliceResponseProto_BaseResponse{BaseResponse: base}}},
	}}})
}

// A refusal in the first streamed chunk goes to the fallback and never
// reaches the speaker, nor does the audio that follows it.
func TestNativeStreamedRefusalUsesLLM(t *testing.T) {
	for _, query := range []string{"есть горячая вода", "придумай сказку про кота"} {
		t.Run(query, func(t *testing.T) { streamedRefusalUsesLLM(t, query) })
	}
}

func streamedRefusalUsesLLM(t *testing.T, query string) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	up := make(chan []byte, 8)
	down := make(chan []byte, 16)
	n := NewNative(ctx, func(_ context.Context, _ websocket.MessageType, b []byte) error { up <- b; return nil }, func(_ context.Context, _ websocket.MessageType, b []byte) error { down <- b; return nil }, fallbackResolver{})
	defer n.Close()
	n.ProgressWatchdogAfter = 5 * time.Millisecond
	input := aa(&client.TClientMessage{Message: &client.TClientMessage_Event{Event: &client.TClientMessage_TEvent{Header: &header.TEventHeader{MessageId: "stream-refusal"}, Event: &client.TClientMessage_TEvent_TextInput{TextInput: &request.TAliceRequestProto{Request: &request.TAliceRequestProto_TRequest{Event: &common.TEvent{Text: new(query)}}}}}}})
	if err := n.Client(ctx, websocket.MessageBinary, input); err != nil {
		t.Fatal(err)
	}
	select {
	case <-up:
	case <-ctx.Done():
		t.Fatal("no cloud input")
	}
	_ = n.Server(ctx, websocket.MessageBinary, deferredChunk("stream-refusal", " Честно — не знаю."))
	_ = n.Server(ctx, websocket.MessageBinary, deferredChunk("stream-refusal", " Честно — не знаю. Откройте кран и проверьте."))
	oldtts := aa(&server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{Header: &header.TEventHeader{RefMessageId: "stream-refusal", StreamId: new(int64(23))}, Event: &server.TServerMessage_TEvent_TtsSpeak{TtsSpeak: &tts.TTtsSpeak{Format: "audio/opus"}}}}})
	_ = n.Server(ctx, websocket.MessageBinary, oldtts)
	for {
		select {
		case b := <-down:
			f := wire.Decode(b, wire.ServerToClient)
			switch f.Kind() {
			case "TtsSpeak", "opaque":
				t.Fatalf("cloud refusal leaked to the speaker: %s", f.Kind())
			case "AliceResponse":
				if !f.Server.GetEvent().GetAliceResponse().GetResponse().GetIsStreaming() {
					t.Fatal("unexpected nonstreaming response")
				}
			case "DeferredAliceResponse":
				r := f.Server.GetEvent().GetDeferredAliceResponse()
				if !r.GetIsLast() {
					if r.GetBaseResponse().GetText() != "" {
						t.Fatal("cloud refusal leaked")
					}
					continue
				}
				if r.GetBaseResponse().GetText() != "Ответ после отказа" {
					t.Fatal("wrong fallback answer")
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("no fallback answer")
		}
	}
}

// A normal streamed answer passes through untouched.
func TestNativeStreamedAnswerPassesThrough(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	up := make(chan []byte, 8)
	down := make(chan []byte, 16)
	n := NewNative(ctx, func(_ context.Context, _ websocket.MessageType, b []byte) error { up <- b; return nil }, func(_ context.Context, _ websocket.MessageType, b []byte) error { down <- b; return nil }, fallbackResolver{})
	defer n.Close()
	input := aa(&client.TClientMessage{Message: &client.TClientMessage_Event{Event: &client.TClientMessage_TEvent{Header: &header.TEventHeader{MessageId: "stream-ok"}, Event: &client.TClientMessage_TEvent_TextInput{TextInput: &request.TAliceRequestProto{Request: &request.TAliceRequestProto_TRequest{Event: &common.TEvent{Text: new("сколько до луны")}}}}}}})
	if err := n.Client(ctx, websocket.MessageBinary, input); err != nil {
		t.Fatal(err)
	}
	<-up
	_ = n.Server(ctx, websocket.MessageBinary, deferredChunk("stream-ok", "До Луны около 384 тысяч километров."))
	select {
	case b := <-down:
		if f := wire.Decode(b, wire.ServerToClient); f.Kind() != "DeferredAliceResponse" {
			t.Fatalf("unexpected message %s", f.Kind())
		}
	case <-ctx.Done():
		t.Fatal("normal answer was held back")
	}
}

// Only the first chunk is judged: a refusal-like sentence in the middle of a
// normal streamed answer must not hand the request to the fallback.
func TestNativeStreamedMidAnswerRefusalIgnored(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	up := make(chan []byte, 8)
	down := make(chan []byte, 16)
	n := NewNative(ctx, func(_ context.Context, _ websocket.MessageType, b []byte) error { up <- b; return nil }, func(_ context.Context, _ websocket.MessageType, b []byte) error { down <- b; return nil }, fallbackResolver{})
	defer n.Close()
	input := aa(&client.TClientMessage{Message: &client.TClientMessage_Event{Event: &client.TClientMessage_TEvent{Header: &header.TEventHeader{MessageId: "stream-mid"}, Event: &client.TClientMessage_TEvent_TextInput{TextInput: &request.TAliceRequestProto{Request: &request.TAliceRequestProto_TRequest{Event: &common.TEvent{Text: new("расскажи сказку")}}}}}}})
	if err := n.Client(ctx, websocket.MessageBinary, input); err != nil {
		t.Fatal(err)
	}
	<-up
	_ = n.Server(ctx, websocket.MessageBinary, deferredChunk("stream-mid", "Жил-был старик."))
	_ = n.Server(ctx, websocket.MessageBinary, deferredChunk("stream-mid", "Не знаю, что сказать, говорил он."))
	for i := 0; i < 2; i++ {
		select {
		case b := <-down:
			if f := wire.Decode(b, wire.ServerToClient); f.Kind() != "DeferredAliceResponse" {
				t.Fatalf("chunk %d replaced by %s", i, f.Kind())
			}
		case <-ctx.Done():
			t.Fatalf("chunk %d held back", i)
		}
	}
}
