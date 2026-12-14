package assist

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"quasarbridge/internal/home"
)

type callFunc func(context.Context, string, map[string]any) (jsontext.Value, error)

func (f callFunc) Call(ctx context.Context, name string, args map[string]any) (jsontext.Value, error) {
	return f(ctx, name, args)
}

func TestAssistResponse(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     Status
		speech     string
	}{
		{"action", `{"service_response":{"response":{"response_type":"action_done","speech":{"plain":{"speech":"Готово"}}}}}`, Matched, "Готово"},
		{"query", `{"service_response":{"response":{"response_type":"query_answer","speech":{"plain":{"speech":"Не знаю"}}}}}`, Matched, "Не знаю"},
		{"no_match", `{"service_response":{"response":{"response_type":"error","data":{"code":"no_intent_match"},"speech":{"plain":{"speech":"Готово"}}}}}`, NoMatch, ""},
		{"error", `{"service_response":{"response":{"response_type":"error","data":{"code":"failed_to_handle"}}}}`, Failed, ""},
		{"speech_is_not_status", `{"service_response":{"response":{"speech":{"plain":{"speech":"no_intent_match"}}}}}`, Failed, ""},
		{"missing", `{}`, Failed, ""},
		{"invalid", `{`, Failed, ""},
		{"empty_speech", `{"service_response":{"response":{"response_type":"action_done"}}}`, Failed, ""},
		{"unknown", `{"service_response":{"response":{"response_type":"other"}}}`, Failed, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := parse(jsontext.Value(tc.body))
			if r.Status != tc.status || r.Speech != tc.speech || (r.Err != nil) != (tc.status == Failed) {
				t.Fatalf("result=%+v", r)
			}
		})
	}
}

func TestAssistTimeoutAndTransportFailure(t *testing.T) {
	for _, timeout := range []bool{true, false} {
		calls := 0
		client, err := New(callFunc(func(ctx context.Context, _ string, _ map[string]any) (jsontext.Value, error) {
			calls++
			if timeout {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return nil, errors.New("secret endpoint and text")
		}), Config{TimeoutMS: 10})
		if err != nil {
			t.Fatal(err)
		}
		r := client.Process(t.Context(), "speaker", "Есть горячая вода?")
		if r.Status != Failed || r.Err == nil || calls != 1 {
			t.Fatalf("result=%+v calls=%d", r, calls)
		}
		if timeout && !errors.Is(r.Err, context.DeadlineExceeded) {
			t.Fatal(r.Err)
		}
		if !timeout && r.Err.Error() != "Assist MCP call failed" {
			t.Fatal("raw error leaked")
		}
	}
}

func TestAssistConversationIsolationAndFixedConfig(t *testing.T) {
	ids := []string{}
	client, err := New(callFunc(func(_ context.Context, name string, args map[string]any) (jsontext.Value, error) {
		data := args["data"].(map[string]any)
		if name != "ha_call_service" || args["domain"] != "conversation" || args["service"] != "process" || args["return_response"] != true || data["agent_id"] != "homeassistant" || data["language"] != "ru" || data["text"] != "Вопрос" {
			t.Fatalf("unexpected call: %v", args)
		}
		id := data["conversation_id"].(string)
		ids = append(ids, id)
		if len(ids) == 1 {
			id = "server-conversation"
		}
		raw, _ := json.Marshal(map[string]any{"service_response": map[string]any{"conversation_id": id, "response": map[string]any{"response_type": "query_answer", "speech": map[string]any{"plain": map[string]any{"speech": "Ответ"}}}}})
		return raw, nil
	}), Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, speaker := range []string{"one", "one", "two"} {
		if r := client.Process(t.Context(), speaker, "Вопрос"); r.Status != Matched {
			t.Fatal(r.Err)
		}
	}
	if ids[0] == "" || ids[1] != "server-conversation" || ids[2] == ids[0] || ids[2] == ids[1] {
		t.Fatalf("conversation IDs=%v", ids)
	}
}

func TestAssistValidationAndDefaults(t *testing.T) {
	if c := (Config{}).Defaults(); c.TimeoutMS != 3000 || c.AgentID != "homeassistant" || c.Language != "ru" {
		t.Fatal(c)
	}
	for _, cfg := range []Config{{TimeoutMS: -1}, {TimeoutMS: 60001}, {AgentID: " "}, {Language: "ru\n"}} {
		if cfg.Validate() == nil {
			t.Fatalf("accepted %+v", cfg)
		}
	}
	calls := 0
	client, _ := New(callFunc(func(context.Context, string, map[string]any) (jsontext.Value, error) { calls++; return nil, nil }), Config{})
	for _, input := range [][2]string{{"", "text"}, {"speaker", " "}} {
		if r := client.Process(t.Context(), input[0], input[1]); r.Status != Failed {
			t.Fatal(r)
		}
	}
	if calls != 0 {
		t.Fatal("invalid input called MCP")
	}
	if _, err := New(nil, Config{}); err == nil {
		t.Fatal("nil client accepted")
	}
}

func TestAssistWaitingTurnRespectsTimeout(t *testing.T) {
	client, _ := New(callFunc(func(context.Context, string, map[string]any) (jsontext.Value, error) {
		t.Fatal("must not call MCP")
		return nil, nil
	}), Config{TimeoutMS: 10})
	busy := make(chan struct{}, 1)
	busy <- struct{}{}
	client.conversations["speaker"] = &conversation{id: "id", busy: busy, used: time.Now()}
	if r := client.Process(t.Context(), "speaker", "Вопрос"); r.Status != Failed || !errors.Is(r.Err, context.DeadlineExceeded) {
		t.Fatal(r)
	}
}

func TestAssistConversationBounds(t *testing.T) {
	client, _ := New(callFunc(func(context.Context, string, map[string]any) (jsontext.Value, error) {
		return jsontext.Value(`{"service_response":{"response":{"response_type":"error","data":{"code":"no_intent_match"}}}}`), nil
	}), Config{})
	for i := range 1024 {
		client.conversations[fmt.Sprint(i)] = &conversation{id: "id", busy: make(chan struct{}, 1), used: time.Now()}
	}
	if r := client.Process(t.Context(), "new", "Вопрос"); r.Status != Failed {
		t.Fatal("unbounded conversation map")
	}
	client.conversations["0"].used = time.Now().Add(-31 * time.Minute)
	if r := client.Process(t.Context(), "new", "Вопрос"); r.Status != NoMatch {
		t.Fatal(r)
	}
	if _, ok := client.conversations["0"]; ok || len(client.conversations) != 1024 {
		t.Fatal("idle conversation not expired")
	}
}

func TestAssistConcurrentTurns(t *testing.T) {
	var mu sync.Mutex
	inflight, peak := 0, 0
	client, _ := New(callFunc(func(_ context.Context, _ string, args map[string]any) (jsontext.Value, error) {
		mu.Lock()
		inflight++
		peak = max(peak, inflight)
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		inflight--
		mu.Unlock()
		return jsontext.Value(`{"service_response":{"conversation_id":"updated","response":{"response_type":"query_answer","speech":{"plain":{"speech":"Ответ"}}}}}`), nil
	}), Config{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if r := client.Process(t.Context(), "same", "Вопрос"); r.Status != Matched {
				t.Errorf("result=%+v", r)
			}
		})
	}
	wg.Wait()
	if peak != 1 {
		t.Fatalf("concurrent calls for one speaker=%d", peak)
	}
}

func TestAssistUsesExistingMCPEnvelope(t *testing.T) {
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID     int64  `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if err := json.UnmarshalRead(r.Body, &request); err != nil {
			t.Error(err)
			return
		}
		if request.Method == "initialize" {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{}}`, request.ID)
			return
		}
		calls++
		if request.Params.Name != "ha_call_service" || request.Params.Arguments["return_response"] != true {
			t.Error("incorrect MCP request")
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"structuredContent":{"success":true,"service_response":{"response":{"response_type":"query_answer","speech":{"plain":{"speech":"Есть вода"}}}}}}}`, request.ID)
	}))
	defer s.Close()
	client, _ := New(&home.MCP{URL: s.URL}, Config{})
	r := client.Process(t.Context(), "speaker", "Есть ли вода?")
	if r.Status != Matched || r.Speech != "Есть вода" || calls != 1 {
		t.Fatalf("result=%+v calls=%d", r, calls)
	}
}
