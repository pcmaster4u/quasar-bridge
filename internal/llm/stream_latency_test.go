package llm

import (
	"strings"
	"testing"
)

func TestStreamFirstTextObservationRetainsTerminalValidation(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		input := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"\"}\n\n" +
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\"Private answer\"}\n\n" +
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\" more\"}\n\n"
		if terminal {
			input += completedEvent(responseAnswer)
		}
		calls := 0
		result, err := readResponseStreamObserved(strings.NewReader(input), func() { calls++ })
		if calls != 1 {
			t.Fatalf("callback count=%d", calls)
		}
		if terminal && (err != nil || len(result) == 0) || !terminal && (err == nil || len(result) != 0) {
			t.Fatalf("terminal validation changed: terminal=%v err=%v", terminal, err)
		}
	}
}
