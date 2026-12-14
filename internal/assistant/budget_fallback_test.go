package assistant

import (
	"context"
	"strings"
	"testing"

	"quasarbridge/internal/llm"
)

func twoToolCalls() []llm.ToolCall {
	return []llm.ToolCall{
		{ID: "a", Type: "function", Function: llm.FunctionCall{Name: "current_time", Arguments: "{}"}},
		{ID: "b", Type: "function", Function: llm.FunctionCall{Name: "current_time", Arguments: "{}"}},
	}
}

func TestBudgetExceededFallsBackToToolLessAnswer(t *testing.T) {
	calls := 0
	agent := Agent{Tools: &Tools{Config: DefaultConfig()}, MaxRounds: 3, MaxCalls: 1, Client: chatFunc(func(_ context.Context, m []llm.Message, defs []llm.Tool) (llm.Message, error) {
		calls++
		if len(defs) > 0 {
			return llm.Message{ToolCalls: twoToolCalls()}, nil // more calls than the budget allows
		}
		last := m[len(m)-1]
		if last.Role != "user" || !strings.Contains(last.Content, "Лимит вызовов") {
			t.Fatalf("fallback request lacks the limit instruction: %+v", last)
		}
		for _, msg := range m {
			for _, call := range msg.ToolCalls {
				if call.ID == "a" || call.ID == "b" {
					t.Fatal("unanswered tool calls leaked into history")
				}
			}
		}
		return llm.Message{Content: "Горячей воды хватит на один душ."}, nil
	})}
	got, err := agent.Complete(t.Context(), []llm.Message{{Role: "user", Content: "Узнай, есть ли горячая вода"}}, false)
	if err != nil || got != "Горячей воды хватит на один душ." || calls != 2 {
		t.Fatalf("got %q, %v after %d calls", got, err, calls)
	}
}

func TestBudgetExceededStubbornModelStillFails(t *testing.T) {
	agent := Agent{Tools: &Tools{Config: DefaultConfig()}, MaxRounds: 3, MaxCalls: 1, Client: chatFunc(func(context.Context, []llm.Message, []llm.Tool) (llm.Message, error) {
		return llm.Message{ToolCalls: twoToolCalls()}, nil
	})}
	if _, err := agent.Complete(t.Context(), []llm.Message{{Role: "user", Content: "вопрос"}}, false); err == nil || !strings.Contains(err.Error(), "budget exceeded") {
		t.Fatalf("expected budget error, got %v", err)
	}
}
