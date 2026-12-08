package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"
	common "github.com/skrashevich/quasar-go-genproto/proto/alice/megamind/protos/common"
	directive "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/directives"
	request "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_request"
	response "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_response"
	header "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/common/event_header"
	client "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/client"
	server "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/server"
	deferred "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/streaming"
	"quasarbridge/internal/wire"
)

// First chunks of the neural Alice seen on the four speakers, 06–08.12.2026.
func TestStreamRefusalRealChunks(t *testing.T) {
	refusals := []string{
		" Да правда не в курсе.",
		"Честно — не знаю, сколько у Вас кондиционеров.",
		" Честно — не знаю.",
		"Понятия не имею, кто пришёл.",
		"У меня нет доступа к датчикам дома.",
		"Не нашла подходящих устройств. Проверьте настройки умного дома.",
	}
	answers := []string{
		"Хорошо, следующий будильник в 8 часов утра.",
		" Доброе утро!",
		"В квартире больше кондиционеров нет.",
		"Да‑да, я тут.",
		" Странно, я видела только три.",
		" Сейчас узнаю, что с бойлером.",
		"Да, горячая вода есть, хоть бойлер и выключен.",
		"Есть.",
		" Зависит от квартиры.",
		"До Луны около 384 тысяч километров. Точно не знаю, сколько лететь.",
		"Горячей воды нет, нужно нагреть.",
		"Бойлер сейчас греет воду, уже есть запас на три душа. Бойлер сейчас греет.",
		"Сегодня температура воды до 21 градуса.",
		"Сейчас в Реховоте +12, ощущается как +10. Сегодня от +10 до +15.",
		"Окей, поехали.",
	}
	for _, s := range refusals {
		if !IsStreamRefusal("кто последний пришел домой", s) {
			t.Errorf("refusal missed: %q", s)
		}
	}
	for _, s := range answers {
		if IsStreamRefusal("кто последний пришел домой", s) {
			t.Errorf("answer taken for a refusal: %q", s)
		}
	}
	if IsStreamRefusal("что значит нет доступа", "«Нет доступа» значит, что войти нельзя.") {
		t.Error("a marker quoted from the question taken for a refusal")
	}
}

type slowFallbackResolver struct{ delay time.Duration }

func (slowFallbackResolver) Resolve(context.Context, string) (Resolution, error) {
	return Resolution{Route: "yandex"}, nil
}
func (r slowFallbackResolver) Fallback(ctx context.Context, _ string) (Resolution, error) {
	select {
	case <-time.After(r.delay):
		return Resolution{Route: "llm", Answer: "Последним пришёл Илай."}, nil
	case <-ctx.Done():
		return Resolution{}, ctx.Err()
	}
}

// The sequence seen in the bedroom (request ac9c0e78): the cloud envelope with
// LED animations reaches the speaker, then the first chunk refuses. The model
// answers slowly; the speaker must get empty chunks meanwhile, then the answer
// as the last chunk, and nothing more from the cloud.
func TestNativeStreamedRefusalKeepsSpeakerWaiting(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	up := make(chan []byte, 16)
	down := make(chan []byte, 64)
	n := NewNative(ctx, func(_ context.Context, _ websocket.MessageType, b []byte) error { up <- b; return nil }, func(_ context.Context, _ websocket.MessageType, b []byte) error { down <- b; return nil }, slowFallbackResolver{delay: 400 * time.Millisecond})
	n.ProgressInterval = 50 * time.Millisecond
	defer n.Close()
	input := aa(&client.TClientMessage{Message: &client.TClientMessage_Event{Event: &client.TClientMessage_TEvent{Header: &header.TEventHeader{MessageId: "bedroom"}, Event: &client.TClientMessage_TEvent_TextInput{TextInput: &request.TAliceRequestProto{Request: &request.TAliceRequestProto_TRequest{Event: &common.TEvent{Text: new("кто последний пришел домой")}}}}}}})
	if err := n.Client(ctx, websocket.MessageBinary, input); err != nil {
		t.Fatal(err)
	}
	<-up
	envelope := aa(&server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{Header: &header.TEventHeader{RefMessageId: "bedroom"}, Event: &server.TServerMessage_TEvent_AliceResponse{AliceResponse: &response.TAliceResponseProto{Response: &response.TAliceResponseProto_TResponse{IsStreaming: true, Directives: []*directive.TDirective{{Type: "client_action", Name: "draw_scled_animations"}, {Type: "client_action", Name: "tts_play_placeholder"}}}}}}}})
	_ = n.Server(ctx, websocket.MessageBinary, envelope)
	_ = n.Server(ctx, websocket.MessageBinary, deferredChunk("bedroom", " Да правда не в курсе."))
	_ = n.Server(ctx, websocket.MessageBinary, deferredChunk("bedroom", " Да правда не в курсе. Скажите хоть имена тех, кто дома бывает, — попробую угадать."))
	envelopes, empty := 0, 0
	for {
		select {
		case b := <-down:
			f := wire.Decode(b, wire.ServerToClient)
			switch f.Kind() {
			case "AliceResponse":
				envelopes++
				if envelopes > 1 {
					t.Fatal("a second envelope reached the speaker")
				}
			case "DeferredAliceResponse":
				d := f.Server.GetEvent().GetDeferredAliceResponse()
				switch got := d.GetBaseResponse().GetText(); got {
				case "":
					empty++
				case "Последним пришёл Илай.":
					if !d.GetIsLast() {
						t.Fatal("answer is not the last chunk")
					}
					if envelopes != 1 {
						t.Fatal("cloud envelope did not reach the speaker")
					}
					if empty < 4 {
						t.Fatalf("speaker kept waiting with %d empty chunks only", empty)
					}
					return
				default:
					t.Fatalf("cloud chunk leaked: %q", got)
				}
			default:
				t.Fatalf("unexpected %s to the speaker", f.Kind())
			}
		case <-ctx.Done():
			t.Fatal("no fallback answer")
		}
	}
}

// Empty cloud chunks that reached the speaker before the refusal keep their
// numbers: the bridge's own chunks continue after them.
func TestNativeStreamedFallbackContinuesNumbering(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	up := make(chan []byte, 16)
	down := make(chan []byte, 64)
	n := NewNative(ctx, func(_ context.Context, _ websocket.MessageType, b []byte) error { up <- b; return nil }, func(_ context.Context, _ websocket.MessageType, b []byte) error { down <- b; return nil }, slowFallbackResolver{delay: 100 * time.Millisecond})
	n.ProgressInterval = 30 * time.Millisecond
	defer n.Close()
	input := aa(&client.TClientMessage{Message: &client.TClientMessage_Event{Event: &client.TClientMessage_TEvent{Header: &header.TEventHeader{MessageId: "numbered"}, Event: &client.TClientMessage_TEvent_TextInput{TextInput: &request.TAliceRequestProto{Request: &request.TAliceRequestProto_TRequest{Event: &common.TEvent{Text: new("кто дома")}}}}}}})
	if err := n.Client(ctx, websocket.MessageBinary, input); err != nil {
		t.Fatal(err)
	}
	<-up
	chunk := func(num uint32, text string) []byte {
		base := &deferred.TDeferedAliceResponseProto_TBaseResponse{Text: &text}
		return aa(&server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{
			Header: &header.TEventHeader{RefMessageId: "numbered"},
			Event:  &server.TServerMessage_TEvent_DeferredAliceResponse{DeferredAliceResponse: &deferred.TDeferedAliceResponseProto{ResponsePartialNum: num, TDeferredResponse: &deferred.TDeferedAliceResponseProto_BaseResponse{BaseResponse: base}}},
		}}})
	}
	_ = n.Server(ctx, websocket.MessageBinary, chunk(1, ""))
	_ = n.Server(ctx, websocket.MessageBinary, chunk(2, ""))
	_ = n.Server(ctx, websocket.MessageBinary, chunk(3, "Понятия не имею."))
	last := uint32(0)
	for {
		select {
		case b := <-down:
			d := wire.Decode(b, wire.ServerToClient).Server.GetEvent().GetDeferredAliceResponse()
			if d == nil {
				continue
			}
			if d.GetResponsePartialNum() <= last {
				t.Fatalf("chunk number %d after %d", d.GetResponsePartialNum(), last)
			}
			last = d.GetResponsePartialNum()
			if d.GetIsLast() {
				if last < 4 {
					t.Fatalf("answer numbered %d, cloud already sent 2", last)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("no fallback answer")
		}
	}
}
