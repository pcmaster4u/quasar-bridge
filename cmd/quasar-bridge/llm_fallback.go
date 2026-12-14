package main

import (
	"errors"
	"regexp"

	"quasarbridge/internal/llm"
)

// llmFallbackConfig describes a second chat_completions provider that answers an
// informational question when the primary model fails or has no data.
type llmFallbackConfig struct {
	BaseURL           string         `json:"base_url,omitempty"`
	Model             string         `json:"model,omitempty"`
	APIKeyEnv         string         `json:"api_key_env,omitempty"`
	PrimaryTimeoutMS  int32          `json:"primary_timeout_ms,omitempty"`
	FallbackTimeoutMS int32          `json:"fallback_timeout_ms,omitempty"`
	ChatParameters    map[string]any `json:"chat_parameters,omitempty"`
}

var envNamePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

func (c llmFallbackConfig) enabled() bool { return c.BaseURL != "" }

func (c llmFallbackConfig) validate() error {
	if c.PrimaryTimeoutMS < 0 || c.FallbackTimeoutMS < 0 {
		return errors.New("llm_fallback timeouts must be non-negative")
	}
	if !c.enabled() {
		if c.Model != "" || c.APIKeyEnv != "" || len(c.ChatParameters) > 0 || c.PrimaryTimeoutMS != 0 || c.FallbackTimeoutMS != 0 {
			return errors.New("llm_fallback requires base_url")
		}
		return nil
	}
	if !validEndpoint(c.BaseURL, "https") {
		return errors.New("llm_fallback.base_url must be an HTTPS URL")
	}
	if c.Model == "" {
		return errors.New("llm_fallback.model is required")
	}
	if c.APIKeyEnv == "" || !envNamePattern.MatchString(c.APIKeyEnv) {
		return errors.New("llm_fallback.api_key_env must name an environment variable")
	}
	if len(c.ChatParameters) > 0 {
		if err := llm.ValidateChatParameters(c.ChatParameters); err != nil {
			return err
		}
	}
	return nil
}

// newFallbackClient builds the secondary client. The key is read from the named
// environment variable, never from the config file.
func newFallbackClient(cfg config, getenv func(string) string) (*llm.Client, error) {
	f := cfg.LLMFallback
	key := getenv(f.APIKeyEnv)
	if key == "" {
		return nil, errors.New("llm_fallback key variable " + f.APIKeyEnv + " is empty")
	}
	return &llm.Client{
		BaseURL: f.BaseURL, Model: f.Model, APIKey: key, API: "chat_completions",
		MaxOutputTokens: cfg.LLMMaxOutputTokens, ChatParameters: f.ChatParameters,
	}, nil
}
