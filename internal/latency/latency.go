// Package latency records request timings without retaining conversation data.
package latency

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

type key struct{}
type chunksDisabledKey struct{}

// WithoutChunks excludes classifier/planner output from answer-token timings.
func WithoutChunks(ctx context.Context) context.Context {
	return context.WithValue(ctx, chunksDisabledKey{}, true)
}

type Trace struct {
	mu      sync.Mutex
	request string
	start   time.Time
	active  bool
	seen    map[string]bool
	pending []sample
}
type sample struct {
	stage, tool  string
	at, duration int64
}

func WithTrace(ctx context.Context, request string) context.Context {
	return context.WithValue(ctx, key{}, &Trace{request: request, seen: map[string]bool{}})
}
func Start(ctx context.Context) {
	if t, ok := ctx.Value(key{}).(*Trace); ok {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.start.IsZero() {
			t.start = time.Now()
		}
	}
}

// Activate flushes pre-route measurements only when a local answer is chosen.
func Activate(ctx context.Context) {
	if t, ok := ctx.Value(key{}).(*Trace); ok {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.active = true
		for _, s := range t.pending {
			t.emit(s)
		}
		t.pending = nil
	}
}
func Mark(ctx context.Context, stage string) {
	if stage == "first_chunk" && ctx.Value(chunksDisabledKey{}) == true {
		return
	}
	record(ctx, sample{stage: stage}, true)
}
func Tool(ctx context.Context, name string, duration time.Duration) {
	record(ctx, sample{stage: "tool", tool: name, duration: duration.Milliseconds()}, false)
}
func record(ctx context.Context, s sample, once bool) {
	if t, ok := ctx.Value(key{}).(*Trace); ok {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.start.IsZero() || once && t.seen[s.stage] {
			return
		}
		t.seen[s.stage] = true
		s.at = time.Since(t.start).Milliseconds()
		if t.active {
			t.emit(s)
		} else if len(t.pending) < 64 {
			t.pending = append(t.pending, s)
		}
	}
}
func (t *Trace) emit(s sample) {
	slog.Info("native_latency", "request", t.request, "stage", s.stage, "ms", s.at, "tool", s.tool, "duration_ms", s.duration)
}
