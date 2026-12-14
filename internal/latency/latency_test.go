package latency

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLatencyPrivacyAndLocalActivation(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	defer slog.SetDefault(previous)
	ctx := WithTrace(context.Background(), "a1b2")
	Start(ctx)
	Mark(ctx, "route_decision")
	Mark(ctx, "model_start")
	if output.Len() != 0 {
		t.Fatal("cloud request logged")
	}
	Activate(ctx)
	Mark(ctx, "model_start")
	Mark(WithoutChunks(ctx), "first_chunk")
	Mark(ctx, "first_chunk")
	Tool(ctx, "ha_search", time.Millisecond)
	Mark(ctx, "answer_ready")
	Mark(ctx, "speech_start")
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("duplicate/missing measurements: %s", output.String())
	}
	for _, line := range lines {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		if event["msg"] != "native_latency" || event["request"] != "a1b2" || event["ms"].(float64) < 0 {
			t.Fatalf("bad event: %s", line)
		}
		for field := range event {
			switch field {
			case "time", "level", "msg", "request", "stage", "ms", "tool", "duration_ms":
			default:
				t.Fatalf("unexpected data field %s", field)
			}
		}
	}
}
