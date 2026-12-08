package bridge

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/coder/websocket"
	common "github.com/skrashevich/quasar-go-genproto/proto/alice/megamind/protos/common"
	request "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_request"
	header "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/common/event_header"
	stream "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/stream_control"
	client "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/client"
	server "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/server"
	"quasarbridge/internal/wire"
)

// The cloud never answers the first placeholder synthesis: the bridge must
// re-send it, play the retry, drop the late first reply and still deliver the
// final answer.
func TestProgressRetriesSilentPlaceholderSynthesis(t *testing.T) {
	release := make(chan struct{})
	down := make(chan wire.Frame, 64)
	up := make(chan wire.Frame, 64)
	n := NewNative(t.Context(), func(ctx context.Context, k websocket.MessageType, b []byte) error {
		up <- wire.Decode(b, wire.ClientToServer)
		return nil
	}, func(ctx context.Context, k websocket.MessageType, b []byte) error {
		down <- wire.Decode(b, wire.ServerToClient)
		return nil
	}, delayedRoute{release})
	defer n.Close()
	n.ProgressAfter = 5 * time.Millisecond
	n.ProgressInterval = time.Hour
	n.ProgressTTSRetryAfter = 30 * time.Millisecond
	input := &client.TClientMessage{Message: &client.TClientMessage_Event{Event: &client.TClientMessage_TEvent{Header: &header.TEventHeader{MessageId: "slow-request"}, Event: &client.TClientMessage_TEvent_TextInput{TextInput: &request.TAliceRequestProto{Header: &request.TAliceRequestProto_THeader{RequestId: new("application-request")}, Request: &request.TAliceRequestProto_TRequest{Event: &common.TEvent{Text: new("история")}}}}}}}
	if err := n.Client(t.Context(), websocket.MessageBinary, aa(input)); err != nil {
		t.Fatal(err)
	}
	synthesis := func() string {
		t.Helper()
		for {
			select {
			case f := <-up:
				if f.Kind() == "TtsGenerate" {
					return f.Client.GetEvent().GetHeader().GetMessageId()
				}
			case <-time.After(time.Second):
				t.Fatal("missing synthesis")
				return ""
			}
		}
	}
	first := synthesis()
	// The cloud closes the first attempt without any speech: not fatal.
	closeFirst := &server.TServerMessage{Message: &server.TServerMessage_StreamControl{StreamControl: &stream.TStreamControl{MessageId: first, StreamId: 91, Action: &stream.TStreamControl_Close{Close: &stream.TStreamControl_TActionClose{}}}}}
	if err := n.Server(t.Context(), websocket.MessageBinary, aa(closeFirst)); err != nil {
		t.Fatal(err)
	}
	retry := synthesis() // the cloud stayed silent on the first one
	if retry == first {
		t.Fatal("retry reused the first message id")
	}
	feedSpeech(t, n, retry, 72, false, []byte{0xf8, 0x12, 0x34, 0x56})
	// No further retry once a placeholder played.
	time.Sleep(100 * time.Millisecond)
	for len(up) > 0 {
		if f := <-up; f.Kind() == "TtsGenerate" {
			t.Fatal("retried after the placeholder arrived")
		}
	}
	for len(down) > 0 {
		<-down
	}
	// The late reply to the first attempt must not reach the speaker.
	late := []byte{0xf8, 0x99, 0x98, 0x97}
	feedSpeech(t, n, first, 90, false, late)
	// The accepted placeholder keeps stream 72 alive with silence; nothing of
	// stream 90 may appear.
	for len(down) > 0 {
		f := <-down
		switch {
		case f.Kind() == "opaque" && (bytes.Contains(f.Raw, late) || binary.BigEndian.Uint32(f.Raw) == 90):
			t.Fatal("late placeholder audio forwarded")
		case f.Kind() == "TtsSpeak":
			t.Fatal("late placeholder started a player")
		case f.Server.GetStreamControl() != nil:
			t.Fatal("late placeholder closed a stream")
		}
	}
	close(release)
	deadline := time.After(time.Second)
	for {
		select {
		case f := <-down:
			if r := f.Server.GetEvent().GetDeferredAliceResponse(); r != nil && r.GetIsLast() {
				if r.GetBaseResponse().GetText() != "Готовый ответ" {
					t.Fatal("wrong final text")
				}
				final := synthesis()
				if final == first || final == retry {
					t.Fatal("final synthesis reused a placeholder id")
				}
				return
			}
		case <-deadline:
			t.Fatal("final answer was not delivered")
		}
	}
}
