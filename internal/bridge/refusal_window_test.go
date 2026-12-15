package bridge

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	directives "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/directives"
	request "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_request"
	response "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_response"
	header "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/common/event_header"
	tts "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/tts_speak"
	server "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/server"
	"quasarbridge/internal/wire"
)

func TestRefusalRealPhrases(t *testing.T) {
	for _, text := range []string{"Да правда не в курсе…", "Не нашла подходящих устройств", "Не знаю…", "Не знаю, сколько…", "Понятия не имею", "Я затрудняюсь ответить", "Я не нашла подходящих устройств", "Нет данных", "Нет доступа", "У меня нет доступа к данным", "Не могу ответить"} {
		if !IsRefusal(text) {
			t.Errorf("missed %q", text)
		}
	}
	for _, text := range []string{"Сейчас +12…", "Температура воды 21 градус", "Устройство недоступно", "Устройство не умеет это делать", "Не могу выполнить: устройство недоступно", "Не знающее усталости устройство", "Сейчас не знаю, но температура воды 21 градус"} {
		if IsRefusal(text) {
			t.Errorf("false refusal %q", text)
		}
	}
	if builtInRouting.refusalAnswer("Не знаю", "повтори фразу не знаю") {
		t.Fatal("question marker reused")
	}
	if !builtInRouting.refusalAnswer("Не в курсе", "повтори фразу не знаю") {
		t.Fatal("unrelated refusal excluded")
	}
}

func TestRefusalWindowBounds(t *testing.T) {
	for _, chunks := range [][]string{{"Да правда не ", "в курсе…"}, {"Не зна", "ю, сколько…"}, {"Не нашла подходящих ", "устройств"}, {"Не зна", "Не знаю…"}} {
		var w refusalWindow
		var text string
		for _, chunk := range chunks {
			text = w.append(chunk)
		}
		if !IsRefusal(text) {
			t.Errorf("missed chunks %q", chunks)
		}
	}
	for _, first := range []string{"Температура воды 21 градус.", strings.Repeat("а", refusalWindowRunes), "Сейчас +12…"} {
		var w refusalWindow
		w.append(first)
		if got := w.append("Не знаю"); got != "" {
			t.Fatal("window reopened")
		}
		if len([]rune(w.text)) > refusalWindowRunes {
			t.Fatal("unbounded window")
		}
	}
}

func refusalTestNative(t *testing.T, resolver Resolver) (*Native, *nativeRequest, chan wire.Frame, chan wire.Frame) {
	t.Helper()
	up, down := make(chan wire.Frame, 64), make(chan wire.Frame, 64)
	n := NewNative(t.Context(), func(ctx context.Context, _ websocket.MessageType, b []byte) error {
		select {
		case up <- wire.Decode(b, wire.ClientToServer):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, func(ctx context.Context, _ websocket.MessageType, b []byte) error {
		select {
		case down <- wire.Decode(b, wire.ServerToClient):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, resolver)
	ctx, cancel := context.WithCancel(n.ctx)
	p := &nativeRequest{id: "refusal-test", request: &request.TAliceRequestProto{}, header: &header.TEventHeader{}, ctx: ctx, cancel: cancel, cloud: true, started: true, text: "кто сейчас дома", expires: time.NewTimer(time.Hour)}
	n.requests[p.id] = p
	t.Cleanup(n.Close)
	return n, p, up, down
}

func TestRefusalSafetyAcrossChunks(t *testing.T) {
	for _, kind := range []string{"tts", "directive"} {
		t.Run(kind, func(t *testing.T) {
			n, p, up, down := refusalTestNative(t, fallbackResolver{})
			first := deferredChunk(p.id, "Не зна")
			if kind == "tts" {
				first = aa(&server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{Header: &header.TEventHeader{RefMessageId: p.id, StreamId: new(int64(91))}, Event: &server.TServerMessage_TEvent_TtsSpeak{TtsSpeak: &tts.TTtsSpeak{Format: "audio/opus"}}}}})
			} else {
				f := wire.Decode(first, wire.ServerToClient)
				f.Server.GetEvent().GetDeferredAliceResponse().GetBaseResponse().Directives = []*directives.TDirective{{Type: "client_action", Name: "device_action"}}
				var err error
				first, err = f.Marshal()
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, b := range [][]byte{first, deferredChunk(p.id, "Не знаю…")} {
				if err := n.Server(t.Context(), websocket.MessageBinary, b); err != nil {
					t.Fatal(err)
				}
				if got := <-down; string(got.Raw) != string(b) {
					t.Fatal("protected response changed")
				}
			}
			n.mu.Lock()
			local := p.local
			n.mu.Unlock()
			if local || len(up) != 0 {
				t.Fatal("unsafe fallback")
			}
		})
	}
}

type heldFallback struct{ release <-chan struct{} }

func (heldFallback) Resolve(context.Context, string) (Resolution, error) {
	return Resolution{Route: "yandex"}, nil
}
func (h heldFallback) Fallback(ctx context.Context, _ string) (Resolution, error) {
	select {
	case <-h.release:
		return Resolution{Route: "llm", Answer: "Готовый ответ"}, nil
	case <-ctx.Done():
		return Resolution{}, ctx.Err()
	}
}

func TestCrossChunkRefusalStartsProgressBeforeFallbackCompletes(t *testing.T) {
	release := make(chan struct{})
	n, p, up, down := refusalTestNative(t, heldFallback{release})
	n.ProgressAfter = time.Hour
	n.ProgressInterval = time.Hour
	for _, text := range []string{"Да правда не ", "в курсе…"} {
		if err := n.Server(t.Context(), websocket.MessageBinary, deferredChunk(p.id, text)); err != nil {
			t.Fatal(err)
		}
	}
	canceled := false
	deadline := time.After(time.Second)
	for {
		select {
		case f := <-up:
			if f.Kind() == "CancelRequest" {
				canceled = true
			}
			if f.Kind() == "TtsGenerate" {
				if !canceled {
					t.Fatal("cloud was not canceled before progress")
				}
				feedSpeech(t, n, f.Client.GetEvent().GetHeader().GetMessageId(), 72, false)
				close(release)
				for {
					select {
					case f := <-down:
						if r := f.Server.GetEvent().GetDeferredAliceResponse(); r != nil && r.GetIsLast() {
							if r.GetBaseResponse().GetText() != "Готовый ответ" {
								t.Fatal("wrong final")
							}
							return
						}
					case <-deadline:
						t.Fatal("no final")
					}
				}
			}
		case <-deadline:
			t.Fatal("fallback did not immediately start progress")
		}
	}
}

func TestCrossChunkDeviceErrorIsNotRefusal(t *testing.T) {
	n, p, _, down := refusalTestNative(t, fallbackResolver{})
	for _, text := range []string{"Не могу выполнить, ", "устройство недоступно."} {
		b := deferredChunk(p.id, text)
		if err := n.Server(t.Context(), websocket.MessageBinary, b); err != nil {
			t.Fatal(err)
		}
		if got := <-down; string(got.Raw) != string(b) {
			t.Fatal("device error replaced")
		}
	}
	n.mu.Lock()
	local := p.local
	n.mu.Unlock()
	if local {
		t.Fatal("device failure routed to fallback")
	}
}

func TestFinalRefusalChunkWithoutPunctuation(t *testing.T) {
	n, p, _, down := refusalTestNative(t, fallbackResolver{})
	n.ProgressWatchdogAfter = 5 * time.Millisecond
	b := deferredChunk(p.id, "Не нашла подходящих устройств")
	f := wire.Decode(b, wire.ServerToClient)
	f.Server.GetEvent().GetDeferredAliceResponse().IsLast = true
	b, err := f.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := n.Server(t.Context(), websocket.MessageBinary, b); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(time.Second)
	for {
		select {
		case f := <-down:
			if r := f.Server.GetEvent().GetDeferredAliceResponse(); r != nil && r.GetIsLast() {
				if r.GetBaseResponse().GetText() != "Ответ после отказа" {
					t.Fatal("wrong final")
				}
				return
			}
		case <-deadline:
			t.Fatal("final chunk refusal missed")
		}
	}
}

func TestRefusalWindowSpansInitialAndDeferredResponse(t *testing.T) {
	n, p, _, _ := refusalTestNative(t, nil)
	e := &server.TServerMessage_TEvent{Event: &server.TServerMessage_TEvent_AliceResponse{AliceResponse: &response.TAliceResponseProto{Response: &response.TAliceResponseProto_TResponse{IsStreaming: true, Cards: []*response.TAliceResponseProto_TResponse_TCard{{Text: new("Не зна")}}}}}}
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, ready := n.refusalCandidateLocked(p, e); ready {
		t.Fatal("incomplete opening was classified")
	}
	e = wire.Decode(deferredChunk(p.id, "ю…"), wire.ServerToClient).Server.GetEvent()
	text, ready := n.refusalCandidateLocked(p, e)
	if !ready || !n.isRefusalAnswer(text, p.text) {
		t.Fatal("mixed response chunks lost refusal")
	}
}

func TestObservedRefusalAndNormalAnswers(t *testing.T) {
	for text, want := range map[string]bool{
		"Этого я не знаю: я не вижу, кто и когда приходит домой.":                         true,
		"Этого я не знаю: у меня нет данных о том, когда включали кондиционер в спальне.": true,
		"Не нашла подходящих устройств. Проверьте настройки умного дома.":                 true,
		"Хм, этого не знаю.":            true,
		"Боюсь, у меня нет информации.": true,
		"Ой, я не вижу показания.":      true,
		"Мне не известно, кто дома.":    true,
		"Мне неизвестно, кто дома.":     true,
		// 15.12: Alice mixes the previous command into the answer.
		"Выключить свет в гостиной я сейчас не могу. А кто последним пришёл домой, я не знаю: мне это не видно.": true,
		"Не вижу, кто сейчас дома. А кондиционер в спальне я включить не могу.":                                  true,
		"Выключить свет в гостиной я сейчас не могу. Температура в спальне 20 градусов.":                         false,
		"Выключить свет в гостиной я сейчас не могу! А кто дома, я не знаю.":                                     true,
		"Выключить свет в гостиной я сейчас не могу… Кто дома, я не знаю.":                                       true,
		// 15.12 16:34: no «я» in front of «не вижу данных».
		"Не вижу данных о включении света на веранде. Проверьте, подключён ли светильник в приложении умного дома.": true,
		"Горячей воды хватит на один душ.": false,
		"Сделано": false,
		// «я не вижу» alone is not a refusal marker.
		"Я не вижу проблем: все двери закрыты.": false,
		// A refusal with a generic estimate still opens with a refusal.
		"Этого я не знаю, но обычно бойлер греет час": true,
	} {
		if got := IsRefusal(text); got != want {
			t.Errorf("IsRefusal(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestStreamingAnimationBeforeFinalAnswer(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		wantFallback bool
	}{
		{"refusal", "Этого я не знаю: я не вижу, кто и когда приходит домой.", true},
		{"answer", "Илай пришёл домой последним.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, p, _, down := refusalTestNative(t, fallbackResolver{})
			p.text = "кто последний пришёл домой"
			n.ProgressWatchdogAfter = 5 * time.Millisecond
			initial := aa(&server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{
				Header: &header.TEventHeader{RefMessageId: p.id},
				Event: &server.TServerMessage_TEvent_AliceResponse{AliceResponse: &response.TAliceResponseProto{
					Response: &response.TAliceResponseProto_TResponse{IsStreaming: true, Directives: []*directives.TDirective{
						{Type: "client_action", Name: "draw_scled_animations"},
						{Type: "client_action", Name: "tts_play_placeholder"},
					}},
				}},
			}}})
			final := wire.Decode(deferredChunk(p.id, tc.answer), wire.ServerToClient)
			final.Server.GetEvent().GetDeferredAliceResponse().IsLast = true
			last, err := final.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			speech := aa(&server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{
				Header: &header.TEventHeader{RefMessageId: p.id, StreamId: new(int64(91))},
				Event:  &server.TServerMessage_TEvent_TtsSpeak{TtsSpeak: &tts.TTtsSpeak{Format: "audio/opus"}},
			}}})
			for _, b := range [][]byte{initial, deferredChunk(p.id, ""), last, speech} {
				if err := n.Server(t.Context(), websocket.MessageBinary, b); err != nil {
					t.Fatal(err)
				}
			}
			n.mu.Lock()
			local, blocked := p.local, n.blocked[91] == p
			n.mu.Unlock()
			if local != tc.wantFallback || blocked != tc.wantFallback {
				t.Fatalf("local=%v, cloud speech blocked=%v", local, blocked)
			}
			want := tc.answer
			if tc.wantFallback {
				want = "Ответ после отказа"
			}
			timeout := time.NewTimer(time.Second)
			defer timeout.Stop()
			envelopes := 0
			for {
				select {
				case f := <-down:
					if f.Server.GetEvent().GetAliceResponse() != nil {
						envelopes++
					}
					r := f.Server.GetEvent().GetDeferredAliceResponse()
					if r.GetIsLast() {
						if got := r.GetBaseResponse().GetText(); got != want {
							t.Fatalf("final answer = %q, want %q", got, want)
						}
						// The cloud's envelope already reached the station: a
						// second one for the same request would hang it.
						if envelopes != 1 {
							t.Fatalf("streaming envelopes sent down = %d, want 1", envelopes)
						}
						return
					}
				case <-timeout.C:
					t.Fatal("missing final answer")
				}
			}
		})
	}
}

func TestAliceDeviceRefusalFallsBackOnlyForQuestion(t *testing.T) {
	for _, tc := range []struct {
		text         string
		wantFallback bool
	}{
		{"Включи свет в гараже", false},
		{"Какая температура на улице", true},
	} {
		t.Run(tc.text, func(t *testing.T) {
			n, p, _, down := refusalTestNative(t, fallbackResolver{})
			n.ProgressWatchdogAfter = 5 * time.Millisecond
			p.text = tc.text
			frame := deferredChunk(p.id, "Не нашла подходящих устройств. Проверьте настройки умного дома.")
			if err := n.Server(t.Context(), websocket.MessageBinary, frame); err != nil {
				t.Fatal(err)
			}
			n.mu.Lock()
			local := p.local
			n.mu.Unlock()
			if local != tc.wantFallback {
				t.Fatalf("fallback=%v, want %v", local, tc.wantFallback)
			}
			if !tc.wantFallback {
				select {
				case got := <-down:
					if string(got.Raw) != string(frame) {
						t.Fatal("Alice's answer was changed")
					}
				default:
					t.Fatal("Alice's answer was dropped")
				}
			}
		})
	}
}

type failingRefusalFallback struct{ fallbackResolver }

func (failingRefusalFallback) Fallback(context.Context, string) (Resolution, error) {
	return Resolution{}, errors.New("model unavailable")
}

func TestNativeRefusalFailureReplyAndDetectionLog(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	n, p, _, down := refusalTestNative(t, failingRefusalFallback{})
	n.ProgressWatchdogAfter = 5 * time.Millisecond
	if err := n.Server(t.Context(), websocket.MessageBinary, deferredChunk(p.id, "Не знаю.")); err != nil {
		t.Fatal(err)
	}
	n.wg.Wait()
	for len(down) > 0 {
		f := <-down
		if r := f.Server.GetEvent().GetDeferredAliceResponse(); r.GetIsLast() {
			if got := r.GetBaseResponse().GetText(); got != "Сейчас не получилось получить ответ." {
				t.Fatalf("error reply = %q", got)
			}
			lines := logs.String()
			detected := strings.Index(lines, `"msg":"native_refusal_detected","request":"`+requestTag(p.id)+`"}`)
			finished := strings.Index(lines, `"msg":"native_fallback"`)
			if detected < 0 || finished <= detected {
				t.Fatalf("refusal events missing or out of order: %s", lines)
			}
			return
		}
	}
	t.Fatal("missing error reply")
}

func TestRefusalWindowExtendsOverLeadActionRefusal(t *testing.T) {
	var w refusalWindow
	text := w.append("Выключить свет в гостиной я сейчас не могу.")
	if w.closed {
		t.Fatal("window closed before the second sentence")
	}
	text = w.append(" А кто последним пришёл домой, я не знаю.")
	if !w.closed || !IsRefusal(text) {
		t.Fatalf("second sentence not caught: closed=%v text=%q", w.closed, text)
	}
	for _, first := range []string{"Не могу ответить.", "Извините, я не могу ответить.", "К сожалению, я не могу этого сделать.", "Я не могу помочь."} {
		var plain refusalWindow
		plain.append(first)
		if !plain.closed {
			t.Fatalf("a plain refusal %q must close at its first sentence", first)
		}
	}
}

func TestFallbackContinuesCloudPartialNumbers(t *testing.T) {
	n, p, _, down := refusalTestNative(t, fallbackResolver{})
	n.ProgressWatchdogAfter = 5 * time.Millisecond
	p.text = "кто сейчас дома"
	first := wire.Decode(deferredChunk(p.id, "Не зна"), wire.ServerToClient)
	first.Server.GetEvent().GetDeferredAliceResponse().ResponsePartialNum = 3
	b, err := first.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	for _, frame := range [][]byte{b, deferredChunk(p.id, "ю…")} {
		if err := n.Server(t.Context(), websocket.MessageBinary, frame); err != nil {
			t.Fatal(err)
		}
	}
	timeout := time.After(time.Second)
	for {
		select {
		case f := <-down:
			r := f.Server.GetEvent().GetDeferredAliceResponse()
			if r == nil || string(f.Raw) == string(b) {
				continue
			}
			if r.GetResponsePartialNum() <= 3 {
				t.Fatalf("partial %d does not continue the cloud's 3", r.GetResponsePartialNum())
			}
			if r.GetIsLast() {
				return
			}
		case <-timeout:
			t.Fatal("missing final chunk")
		}
	}
}
