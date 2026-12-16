package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"quasarbridge/internal/llm"
)

func TestAgentUsesRequestSnapshotWithoutMutatingDefault(t *testing.T) {
	c := DefaultSnapshotConfig()
	c.Enabled = true
	shared := &Snapshot{config: c, text: "SHARED", updated: time.Now()}
	private := &Snapshot{config: c, text: "BEDROOM", updated: time.Now()}
	agent := &Agent{Snapshot: shared, Tools: &Tools{}, SnapshotFor: func(ctx context.Context) *Snapshot {
		device, remote := SnapshotSpeaker(ctx)
		if device == "bedroom" && remote == "192.0.2.1" {
			return private
		}
		return shared
	}, Client: chatFunc(func(ctx context.Context, m []llm.Message, _ []llm.Tool) (llm.Message, error) {
		device, _ := SnapshotSpeaker(ctx)
		want, absent := "SHARED", "BEDROOM"
		if device == "bedroom" {
			want, absent = absent, want
		}
		if !strings.Contains(m[0].Content, want) || strings.Contains(m[0].Content, absent) {
			t.Error("incorrect snapshot prompt")
		}
		return llm.Message{Content: "Ответ."}, nil
	})}
	for _, ctx := range []context.Context{WithSnapshotDevice(WithSnapshotRemote(t.Context(), "192.0.2.1"), "bedroom"), t.Context()} {
		if _, err := agent.Complete(ctx, []llm.Message{{Role: "user", Content: "Какая температура?"}}, false); err != nil {
			t.Fatal(err)
		}
	}
	if agent.Snapshot != shared {
		t.Fatal("default snapshot mutated")
	}
}
