package assistant

import (
	"context"
	"fmt"
	"quasarbridge/internal/llm"
	"testing"
)

func TestQuestionRoundsPreserveCommandBudget(t *testing.T) {
	for _, tc := range []struct {
		text  string
		calls int
	}{
		{"Узнай, есть ли горячая вода", 3}, {"Какая температура в спальне", 3},
		{"Включи свет", 5}, {"Есть ли вода? Включи бойлер", 5}, {"Можешь выключить свет?", 5},
	} {
		t.Run(tc.text, func(t *testing.T) {
			count := 0
			a := Agent{MaxRounds: 4, QuestionMaxRounds: 2, MaxCalls: 10, Tools: &Tools{Config: DefaultConfig()}, Client: chatFunc(func(_ context.Context, _ []llm.Message, defs []llm.Tool) (llm.Message, error) {
				count++
				if len(defs) == 0 {
					return llm.Message{Role: "assistant", Content: "Ответ"}, nil
				}
				return llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: fmt.Sprint(count), Type: "function", Function: llm.FunctionCall{Name: "current_time", Arguments: "{}"}}}}, nil
			})}
			if _, err := a.Complete(t.Context(), []llm.Message{{Role: "user", Content: tc.text}}, false); err != nil {
				t.Fatal(err)
			}
			if count != tc.calls || a.MaxRounds != 4 {
				t.Fatalf("calls=%d shared budget=%d", count, a.MaxRounds)
			}
		})
	}
	cfg := DefaultConfig()
	cfg.QuestionMaxRounds = 0
	if cfg.Validate() == nil {
		t.Fatal("invalid question limit accepted")
	}
}

func TestInformationalQuestionVoicePhrases(t *testing.T) {
	for _, q := range []string{"Узнай кто сейчас дома", "кто сейчас дома", "Что сейчас играет", "Скажи, где Нешама", "Проверь закрыта ли дверь", "узнай есть ли горячая вода"} {
		if !InformationalQuestion(q) {
			t.Errorf("not a question: %q", q)
		}
	}
	for _, q := range []string{"Включи свет в спальне", "Узнай и включи свет", "Что-нибудь сделай со светом", "Закрой ворота, что с ними", "Поставь музыку", "Выключи бойлер"} {
		if InformationalQuestion(q) {
			t.Errorf("command treated as question: %q", q)
		}
	}
}
