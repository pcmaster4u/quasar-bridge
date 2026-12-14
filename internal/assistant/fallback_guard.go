package assistant

import (
	"context"
	"sync"
)

// toolRecorder remembers which tools the primary model reached while answering,
// so the fallback never repeats a possibly state-changing call.
type toolRecorder struct {
	mu    sync.Mutex
	names []string
}

type toolRecorderKey struct{}

func withToolRecorder(ctx context.Context) (context.Context, *toolRecorder) {
	r := &toolRecorder{}
	return context.WithValue(ctx, toolRecorderKey{}, r), r
}

func recordTool(ctx context.Context, name string) {
	if r, ok := ctx.Value(toolRecorderKey{}).(*toolRecorder); ok {
		r.mu.Lock()
		r.names = append(r.names, name)
		r.mu.Unlock()
	}
}

// builtinReadOnly are bridge tools that cannot change the house.
var builtinReadOnly = map[string]bool{"current_time": true, "search_history": true, "search_tts_catalog": true}

// onlyReadOnly reports whether every recorded call was a built-in read tool.
// Calls through the question toolset are never recorded: that set is read-only
// by configuration.
func (r *toolRecorder) onlyReadOnly() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, n := range r.names {
		if !builtinReadOnly[n] {
			return false
		}
	}
	return true
}
