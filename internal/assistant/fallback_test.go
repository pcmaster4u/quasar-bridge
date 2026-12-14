package assistant

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"quasarbridge/internal/llm"
)

func TestFallbackSelection(t *testing.T) {
	primaryErr := errors.New("primary failure")
	fallbackErr := errors.New("fallback failure")
	const noData = "К сожалению, у меня недостаточно данных"
	for _, tc := range []struct {
		name, question, answer      string
		primaryErr, fallbackErr     error
		structured, private, cancel bool
		wantFallback                bool
	}{
		{name: "error", primaryErr: primaryErr, wantFallback: true},
		{name: "timeout", primaryErr: fmt.Errorf("request: %w", context.DeadlineExceeded), wantFallback: true},
		{name: "no data", answer: noData, wantFallback: true},
		{name: "both errors", primaryErr: primaryErr, fallbackErr: fallbackErr, wantFallback: true},
		{name: "no data then error", answer: noData, fallbackErr: fallbackErr, wantFallback: true},
		{name: "command", question: "включи свет", primaryErr: primaryErr},
		{name: "last turn is command", question: "открой дверь", primaryErr: primaryErr},
		{name: "private dialogue", private: true, primaryErr: primaryErr},
		{name: "normal answer", answer: "Вода горячая"},
		{name: "regret alone", answer: "К сожалению, вода холодная"},
		{name: "canceled error", primaryErr: fmt.Errorf("request: %w", context.Canceled)},
		{name: "canceled context", primaryErr: primaryErr, cancel: true},
		{name: "structured", structured: true, primaryErr: primaryErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancel {
				cancel()
			}
			question := tc.question
			if question == "" {
				question = "Есть ли горячая вода?"
			}
			messages := []llm.Message{{Role: "user", Content: "Какая температура?"}, {Role: "assistant", Content: "Тепло"}, {Role: "user", Content: question}}
			calls := 0
			fb := &Agent{Tools: &privacyTools{}, Client: chatFunc(func(_ context.Context, got []llm.Message, _ []llm.Tool) (llm.Message, error) {
				calls++
				// Primary-generated prompts and tool results must not leak into fallback.
				if !reflect.DeepEqual(got[1:], messages) {
					t.Fatal("fallback did not receive original conversation")
				}
				return llm.Message{Content: "Запасной ответ"}, tc.fallbackErr
			})}
			a := &Agent{Tools: &privacyTools{}, Fallback: fb, Client: chatFunc(func(context.Context, []llm.Message, []llm.Tool) (llm.Message, error) {
				return llm.Message{Content: tc.answer}, tc.primaryErr
			})}
			private := tc.private
			got, err := a.complete(ctx, messages, tc.structured, &private)
			want, wantErr := tc.answer, tc.primaryErr
			if tc.cancel {
				want, wantErr = "", context.Canceled
			}
			if tc.structured {
				want = ""
				if err == nil {
					t.Fatal("structured request accepted")
				}
				wantErr = err
			}
			if tc.wantFallback && tc.fallbackErr == nil {
				want, wantErr = "Запасной ответ", nil
			}
			wantCalls := 0
			if tc.wantFallback {
				wantCalls = 1
			}
			if got != want || !errors.Is(err, wantErr) || calls != wantCalls {
				t.Fatalf("answer=%q err=%v calls=%d; want %q %v calls=%d", got, err, calls, want, wantErr, wantCalls)
			}
		})
	}
}

func TestFallbackNoDataPhrases(t *testing.T) {
	for _, phrase := range []string{"НЕДОСТАТОЧНО ДАННЫХ", "не удалось найти", "нет данных", "нет информации", "не нашёл", "не нашла", "нет доступа", "не могу найти", "не имею доступа", "датчик недоступен", "информация отсутствует", "не могу определить", "не знаю"} {
		if !fallbackNoData("Ответ: " + phrase + ".") {
			t.Errorf("missed %q", phrase)
		}
	}
	if fallbackNoData("К сожалению, свет выключен") {
		t.Fatal("regret alone triggered fallback")
	}
}

func TestFallbackHistoryPrivacy(t *testing.T) {
	for _, fallbackReads := range []bool{false, true} {
		t.Run(fmt.Sprint("fallback reads=", fallbackReads), func(t *testing.T) {
			fbCalls := 0
			a := Agent{Tools: &privacyTools{}, MaxCalls: 1, MaxRounds: 1}
			reader := chatFunc(func(_ context.Context, m []llm.Message, _ []llm.Tool) (llm.Message, error) {
				if m[len(m)-1].Role == "tool" {
					return llm.Message{}, errors.New("failed after reading history")
				}
				return llm.Message{ToolCalls: []llm.ToolCall{{ID: "history", Type: "function", Function: llm.FunctionCall{Name: "search_history", Arguments: "{}"}}}}, nil
			})
			fb := a
			fb.Client = chatFunc(func(ctx context.Context, m []llm.Message, defs []llm.Tool) (llm.Message, error) {
				fbCalls++
				if fallbackReads {
					return reader.Chat(ctx, m, defs)
				}
				t.Fatal("fallback called after primary read private history")
				return llm.Message{}, nil
			})
			a.Fallback = &fb
			a.Client = reader
			if fallbackReads {
				a.Client = chatFunc(func(context.Context, []llm.Message, []llm.Tool) (llm.Message, error) {
					return llm.Message{}, errors.New("primary failed")
				})
			}
			_, private, err := a.CompleteDialogue(t.Context(), []llm.Message{{Role: "user", Content: "Какие были разговоры?"}}, false)
			if !private || err == nil {
				t.Fatalf("private=%v err=%v", private, err)
			}
			if fallbackReads && fbCalls != 2 {
				t.Fatalf("fallback budget was not fresh: %d calls", fbCalls)
			}
		})
	}
}

func TestFallbackNoDataNormalizesText(t *testing.T) {
	for _, s := range []string{"К сожалению, у меня нет данных о погоде.", "Нет  данных", "Я не нашёл такой датчик", "НЕДОСТАТОЧНО ДАННЫХ"} {
		if !fallbackNoData(s) {
			t.Errorf("missed %q", s)
		}
	}
	for _, s := range []string{
		"Дома только Сиван.",
		"Дверь закрыта.",
		"Дверь закрыта. Про другие двери нет данных.",
		"Дверь закрыта\nНе знаю, когда её закрыли.",
		"Нет данных о том, что дверь открывали, она закрыта весь день",
	} {
		if fallbackNoData(s) {
			t.Errorf("false positive %q", s)
		}
	}
}

func TestFallbackBlockedAfterNonReadOnlyTool(t *testing.T) {
	fallbackCalls := 0
	tools := &fakeMutatingTools{}
	primary := &Agent{Tools: tools, MaxRounds: 3, MaxCalls: 5, Client: chatFunc(func(_ context.Context, m []llm.Message, defs []llm.Tool) (llm.Message, error) {
		for _, msg := range m {
			if msg.Role == "tool" {
				return llm.Message{}, errors.New("LLM returned HTTP 500")
			}
		}
		return llm.Message{ToolCalls: []llm.ToolCall{{ID: "x", Type: "function", Function: llm.FunctionCall{Name: "add_to_list", Arguments: "{}"}}}}, nil
	})}
	primary.Fallback = &Agent{Tools: tools, MaxRounds: 3, MaxCalls: 5, Client: chatFunc(func(context.Context, []llm.Message, []llm.Tool) (llm.Message, error) {
		fallbackCalls++
		return llm.Message{Content: "ответ"}, nil
	})}
	_, err := primary.Complete(t.Context(), []llm.Message{{Role: "user", Content: "Есть ли молоко? Запиши его в список"}}, false)
	if err == nil || fallbackCalls != 0 || tools.calls != 1 {
		t.Fatalf("err=%v fallback=%d tool calls=%d", err, fallbackCalls, tools.calls)
	}
}

type fakeMutatingTools struct{ calls int }

func (f *fakeMutatingTools) Definitions() []llm.Tool {
	return []llm.Tool{{Type: "function", Function: llm.Function{Name: "add_to_list", Parameters: map[string]any{"type": "object"}}}}
}
func (f *fakeMutatingTools) Call(context.Context, string, string) (any, error) {
	f.calls++
	return map[string]string{"ok": "1"}, nil
}

func TestFallbackQuestionDeadlines(t *testing.T) {
	for _, tc := range []struct {
		name, question    string
		primary, fallback time.Duration
		fallbackWait      time.Duration
		want              string
		wantErr           error
		wantFallback      bool
	}{
		{"defaults", "Кто дома?", 0, 0, time.Second, "Запасной ответ", nil, true},
		{"fallback expires", "Кто дома?", 2 * time.Second, 3 * time.Second, 4 * time.Second, "", context.DeadlineExceeded, true},
		{"command retains budget", "Включи свет", time.Second, time.Second, 0, "Готово", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fallbackCalled := false
				primary := &Agent{Tools: &privacyTools{}, PrimaryTimeout: tc.primary, FallbackTimeout: tc.fallback}
				primary.Client = chatFunc(func(ctx context.Context, _ []llm.Message, _ []llm.Tool) (llm.Message, error) {
					deadline, ok := ctx.Deadline()
					wantBudget := tc.primary
					if wantBudget == 0 {
						wantBudget = 10 * time.Second
					}
					if !tc.wantFallback {
						wantBudget = 65 * time.Second
					}
					if !ok || time.Until(deadline) != wantBudget {
						t.Fatalf("primary budget = %v, want %v", time.Until(deadline), wantBudget)
					}
					if !tc.wantFallback {
						time.Sleep(2 * time.Second)
						return llm.Message{Content: "Готово"}, ctx.Err()
					}
					<-ctx.Done()
					return llm.Message{}, ctx.Err()
				})
				primary.Fallback = &Agent{Tools: primary.Tools, Client: chatFunc(func(ctx context.Context, _ []llm.Message, _ []llm.Tool) (llm.Message, error) {
					fallbackCalled = true
					deadline, ok := ctx.Deadline()
					wantBudget := tc.fallback
					if wantBudget == 0 {
						wantBudget = 15 * time.Second
					}
					if !ok || time.Until(deadline) != wantBudget {
						t.Fatalf("fallback budget = %v, want %v", time.Until(deadline), wantBudget)
					}
					select {
					case <-time.After(tc.fallbackWait):
						return llm.Message{Content: "Запасной ответ"}, nil
					case <-ctx.Done():
						return llm.Message{}, ctx.Err()
					}
				})}
				got, err := primary.Complete(t.Context(), []llm.Message{{Role: "user", Content: tc.question}}, false)
				if got != tc.want || !errors.Is(err, tc.wantErr) || fallbackCalled != tc.wantFallback {
					t.Fatalf("answer=%q err=%v fallback=%v", got, err, fallbackCalled)
				}
			})
		})
	}
}

func TestFallbackTimeoutRespectsToolRecorder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tools := &fakeMutatingTools{}
		a := Agent{
			Tools: tools, MaxRounds: 2, MaxCalls: 2, PrimaryTimeout: time.Second,
			Client: chatFunc(func(ctx context.Context, m []llm.Message, _ []llm.Tool) (llm.Message, error) {
				if m[len(m)-1].Role == "tool" {
					<-ctx.Done()
					return llm.Message{}, ctx.Err()
				}
				return llm.Message{ToolCalls: []llm.ToolCall{{
					ID: "x", Type: "function", Function: llm.FunctionCall{Name: "add_to_list", Arguments: "{}"},
				}}}, nil
			}),
			Fallback: &Agent{Tools: tools, Client: chatFunc(func(context.Context, []llm.Message, []llm.Tool) (llm.Message, error) {
				t.Fatal("called fallback after a mutating tool")
				return llm.Message{}, nil
			})},
		}
		_, err := a.Complete(t.Context(), []llm.Message{{Role: "user", Content: "Есть ли молоко?"}}, false)
		if !errors.Is(err, context.DeadlineExceeded) || tools.calls != 1 {
			t.Fatalf("error=%v, tool calls=%d", err, tools.calls)
		}
	})
}
