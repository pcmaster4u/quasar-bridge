package bridge

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	asr "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/asr_result"
	recognition "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/asr_result/common"
	header "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/common/event_header"
	tts "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/tts_speak"
	client "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/client"
	server "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/server"
	"quasarbridge/internal/latency"
	"quasarbridge/internal/llm"
	"quasarbridge/internal/wire"
)

func TestNativeLatencyFromFinalASRWithoutText(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(previous)
	e := &Engine{Assistant: completionFunc(func(ctx context.Context, _ []llm.Message, _ bool) (string, error) {
		latency.Mark(ctx, "model_start")
		latency.Tool(ctx, "ha_get_state", time.Millisecond)
		latency.Mark(ctx, "first_chunk")
		return "Приватный ответ", nil
	})}
	cfg := DefaultRoutingConfig()
	cfg.Rules = nil
	cfg.DefaultRoute = "llm"
	cfg.Classifier.Enabled = new(false)
	if err := e.SetRouting(cfg); err != nil {
		t.Fatal(err)
	}
	n, up, _ := soundSession(t, e)
	input := wire.Decode(soundInput("private-request-id"), wire.ClientToServer).Client
	event := input.GetEvent()
	voice := event.GetTextInput()
	voice.Request.Event.Text = nil
	event.Event = &client.TClientMessage_TEvent_VoiceInput{VoiceInput: voice}
	if err := n.Client(t.Context(), websocket.MessageBinary, aa(input)); err != nil {
		t.Fatal(err)
	}
	result := &server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{Header: &header.TEventHeader{RefMessageId: "private-request-id"}, Event: &server.TServerMessage_TEvent_AsrResult{AsrResult: &asr.TAsrResult{EndOfUtt: new(true), Recognition: []*recognition.TAsrRecognition{{Normalized: new("Приватный вопрос")}}}}}}}
	if err := n.Server(t.Context(), websocket.MessageBinary, aa(result)); err != nil {
		t.Fatal(err)
	}
	var synthesis string
	for synthesis == "" {
		f := nextSoundFrame(t, up)
		if f.Client.GetEvent().GetTtsGenerate() != nil {
			synthesis = f.Client.GetEvent().GetHeader().GetMessageId()
		}
	}
	// A placeholder arriving before the answer must not define speech_start.
	n.mu.Lock()
	p := n.requests["private-request-id"]
	p.progressAttempts = []string{"placeholder"}
	n.tts["placeholder"] = p
	n.mu.Unlock()
	for _, id := range []string{"placeholder", synthesis} {
		packet := &server.TServerMessage{Message: &server.TServerMessage_Event{Event: &server.TServerMessage_TEvent{Header: &header.TEventHeader{RefMessageId: id, StreamId: new(int64(72))}, Event: &server.TServerMessage_TEvent_TtsSpeak{TtsSpeak: &tts.TTtsSpeak{Format: "audio/opus"}}}}}
		if err := n.Server(t.Context(), websocket.MessageBinary, aa(packet)); err != nil {
			t.Fatal(err)
		}
		if id == "placeholder" && strings.Contains(logs.String(), `"stage":"speech_start"`) {
			t.Fatal("placeholder counted as answer speech")
		}
	}
	n.Close()
	stages := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		if event["msg"] != "native_latency" {
			continue
		}
		if strings.Contains(line, "Приватный") || strings.Contains(line, "private-request-id") || event["text"] != nil || event["speech"] != nil {
			t.Fatalf("private data: %s", line)
		}
		stages[event["stage"].(string)] = true
	}
	for _, stage := range []string{"route_decision", "model_start", "tool", "first_chunk", "answer_ready", "speech_start"} {
		if !stages[stage] {
			t.Fatalf("missing %s", stage)
		}
	}
}
