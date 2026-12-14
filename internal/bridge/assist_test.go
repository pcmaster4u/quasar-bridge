package bridge

import (
	"context"
	"errors"
	"quasarbridge/internal/assist"
	"quasarbridge/internal/dialogue"
	"quasarbridge/internal/llm"
	"testing"
)

type assistFunc func(context.Context, string, string) assist.Result

func (f assistFunc) Process(ctx context.Context, device, text string) assist.Result {
	return f(ctx, device, text)
}

func assistRouting() RoutingConfig {
	cfg := DefaultRoutingConfig()
	cfg.Rules = []RoutingRule{{Name: "home_questions", Route: "assist", Match: RoutingMatch{StartsWithAny: []string{"Есть ли"}}}}
	cfg.DefaultRoute = "yandex"
	cfg.Classifier.Enabled = new(false)
	return cfg
}

func TestAssistRoutingAndFallback(t *testing.T) {
	for _, status := range []assist.Status{assist.Matched, assist.NoMatch, assist.Failed} {
		llmCalls, assistCalls := 0, 0
		e := &Engine{Assistant: completionFunc(func(_ context.Context, messages []llm.Message, classify bool) (string, error) {
			llmCalls++
			if classify || messages[len(messages)-1].Content != "Есть ли вода?" {
				t.Fatal("wrong LLM path")
			}
			return "LLM answer", nil
		}), Assist: assistFunc(func(_ context.Context, device, text string) assist.Result {
			assistCalls++
			if device == "" || text != "Есть ли вода?" {
				t.Fatal("lost input or speaker")
			}
			r := assist.Result{Status: status, Speech: "HA answer"}
			if status == assist.Failed {
				r.Err = context.DeadlineExceeded
			}
			return r
		})}
		if err := e.SetRouting(assistRouting()); err != nil {
			t.Fatal(err)
		}
		ctx := dialogue.WithSpeaker(t.Context(), "device_id")
		d := e.Decide(ctx, "Есть ли вода?")
		if d.Route != "assist" || d.Source != "rule" {
			t.Fatal(d)
		}
		r, err := e.ResolveDecision(ctx, "Есть ли вода?", d)
		if assistCalls != 1 {
			t.Fatal(assistCalls)
		}
		switch status {
		case assist.Matched:
			if err != nil || r.Route != "assist" || r.Answer != "HA answer" || llmCalls != 0 {
				t.Fatalf("result=%+v err=%v", r, err)
			}
		case assist.NoMatch:
			if err != nil || r.Route != "llm" || r.Answer != "LLM answer" || llmCalls != 1 {
				t.Fatalf("result=%+v err=%v", r, err)
			}
		case assist.Failed:
			if !errors.Is(err, context.DeadlineExceeded) || r.Route != "assist" || llmCalls != 0 {
				t.Fatalf("result=%+v err=%v", r, err)
			}
		}
	}
}

func TestAssistEmptyConfigAndStaticOnly(t *testing.T) {
	e := &Engine{}
	before := e.Decide(t.Context(), "Есть ли вода?")
	e.Assist = assistFunc(func(context.Context, string, string) assist.Result {
		t.Fatal("unexpected Assist")
		return assist.Result{}
	})
	after := e.Decide(t.Context(), "Есть ли вода?")
	if before.Route != after.Route || before.Source != after.Source {
		t.Fatalf("before=%+v after=%+v", before, after)
	}
	cfg := assistRouting()
	if err := e.SetRouting(cfg); err != nil {
		t.Fatal(err)
	}
	e.Assist = nil
	if d := e.Decide(t.Context(), "Есть ли вода?"); d.Route != "llm" || d.Source != "assist_disabled" {
		t.Fatal(d)
	}
	cfg.DefaultRoute = "assist"
	if _, err := CompileRouting(cfg); err == nil {
		t.Fatal("Assist accepted as default")
	}
	cfg = assistRouting()
	cfg.Classifier.OnError = "assist"
	if _, err := CompileRouting(cfg); err == nil {
		t.Fatal("Assist accepted as classifier fallback")
	}
	cfg = assistRouting()
	cfg.Rules = nil
	cfg.Classifier.Enabled = new(true)
	e.LLM = completionFunc(func(context.Context, []llm.Message, bool) (string, error) { return `{"route":"assist"}`, nil })
	if err := e.SetRouting(cfg); err != nil {
		t.Fatal(err)
	}
	if d := e.Decide(t.Context(), "Вопрос"); d.Route == "assist" || d.Source != "classifier_error" {
		t.Fatal(d)
	}
}

func TestAssistNoMatchPreservesLLMDialogue(t *testing.T) {
	ctx := dialogue.WithSpeaker(t.Context(), "speaker")
	calls := 0
	e := &Engine{Assistant: completionFunc(func(_ context.Context, messages []llm.Message, _ bool) (string, error) {
		calls++
		if calls == 2 && (len(messages) != 4 || messages[1].Content != "Первый вопрос" || messages[2].Content != "Первый ответ") {
			t.Fatalf("lost dialogue: %+v", messages)
		}
		return "Первый ответ", nil
	}), Assist: assistFunc(func(context.Context, string, string) assist.Result { return assist.Result{Status: assist.NoMatch} })}
	if _, err := e.ResolveDecision(ctx, "Первый вопрос", RouteDecision{Route: "llm"}); err != nil {
		t.Fatal(err)
	}
	if err := e.SetRouting(assistRouting()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Resolve(ctx, "Есть ли вода?"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}
