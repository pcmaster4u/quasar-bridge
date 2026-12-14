package bridge

import (
	"testing"

	common "github.com/skrashevich/quasar-go-genproto/proto/alice/megamind/protos/common"
	request "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_request"
	response "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/alice_response"
	header "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/events/common/event_header"
	client "github.com/skrashevich/quasar-go-genproto/proto/alice/protos/api/alicekit/protocol/client"
	"quasarbridge/internal/wire"
)

// Shared TextInput helpers. The names are kept from the removed AirPlay tests
// so the remaining native tests stay unchanged.
func airPlayListeningInput(id, text string) []byte {
	return aa(&client.TClientMessage{Message: &client.TClientMessage_Event{Event: &client.TClientMessage_TEvent{Header: &header.TEventHeader{MessageId: id}, Event: &client.TClientMessage_TEvent_TextInput{TextInput: &request.TAliceRequestProto{Request: &request.TAliceRequestProto_TRequest{Event: &common.TEvent{Text: new(text)}}}}}}})
}

func airPlayListeningResponse(t *testing.T, down <-chan wire.Frame) *response.TAliceResponseProto {
	t.Helper()
	for {
		if r := nextSoundFrame(t, down).Server.GetEvent().GetAliceResponse(); r != nil {
			return r
		}
	}
}
