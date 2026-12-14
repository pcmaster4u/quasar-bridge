package main

import "testing"

func TestLLMFallbackValidation(t *testing.T) {
	ok := llmFallbackConfig{BaseURL: "https://api.anthropic.com/v1", Model: "claude-sonnet-5-5", APIKeyEnv: "QUASAR_LLM_FALLBACK_API_KEY"}
	if err := ok.validate(); err != nil {
		t.Fatal(err)
	}
	if err := (llmFallbackConfig{}).validate(); err != nil {
		t.Fatalf("empty must be disabled: %v", err)
	}
	for name, c := range map[string]llmFallbackConfig{
		"http":     {BaseURL: "http://api.example.com/v1", Model: "m", APIKeyEnv: "K"},
		"no model": {BaseURL: ok.BaseURL, APIKeyEnv: "K"},
		"no key":   {BaseURL: ok.BaseURL, Model: "m"},
		"bad key":  {BaseURL: ok.BaseURL, Model: "m", APIKeyEnv: "sk-ant-secret"},
		"orphan":   {Model: "m"},
		"userinfo": {BaseURL: "https://user:pw@api.example.com/v1", Model: "m", APIKeyEnv: "K"},
	} {
		if c.validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
	cfg := config{LLMFallback: ok}
	if _, err := newFallbackClient(cfg, func(string) string { return "" }); err == nil {
		t.Fatal("empty key accepted")
	}
	c, err := newFallbackClient(cfg, func(string) string { return "k" })
	if err != nil || c.APIKey != "k" || c.API != "chat_completions" || c.Model != "claude-sonnet-5-5" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestLLMFallbackTimeoutValidation(t *testing.T) {
	cfg := llmFallbackConfig{BaseURL: "https://example.com/v1", Model: "test", APIKeyEnv: "TEST_KEY", PrimaryTimeoutMS: 2000, FallbackTimeoutMS: 4000}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	cfg.PrimaryTimeoutMS = -1
	if cfg.validate() == nil {
		t.Fatal("negative timeout accepted")
	}
}
