// Package assist calls HA's configured conversation agent without replaying actions.
package assist

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

type Config struct {
	Enabled   bool   `json:"enabled"`
	TimeoutMS int    `json:"timeout_ms"`
	AgentID   string `json:"agent_id"`
	Language  string `json:"language"`
}

func (c Config) Defaults() Config {
	if c.TimeoutMS == 0 {
		c.TimeoutMS = 3000
	}
	if c.AgentID == "" {
		c.AgentID = "homeassistant"
	}
	if c.Language == "" {
		c.Language = "ru"
	}
	return c
}

func (c Config) Validate() error {
	c = c.Defaults()
	if c.TimeoutMS < 1 || c.TimeoutMS > 60000 {
		return errors.New("assist.timeout_ms must be between 1 and 60000")
	}
	for _, s := range []string{c.AgentID, c.Language} {
		if strings.TrimSpace(s) != s || s == "" || len(s) > 256 || !utf8.ValidString(s) || strings.ContainsAny(s, "\r\n\x00") {
			return errors.New("invalid Assist agent_id or language")
		}
	}
	return nil
}

type Status uint8

const (
	Failed Status = iota
	Matched
	NoMatch
)

type Result struct {
	Status Status
	Speech string
	Err    error
}
type Caller interface {
	Call(context.Context, string, map[string]any) (jsontext.Value, error)
}
type conversation struct {
	id   string
	busy chan struct{}
	used time.Time
}
type Client struct {
	tools         Caller
	cfg           Config
	mu            sync.Mutex
	conversations map[string]*conversation
}

func New(tools Caller, cfg Config) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if tools == nil {
		return nil, errors.New("Assist MCP client is unavailable")
	}
	return &Client{tools: tools, cfg: cfg.Defaults(), conversations: map[string]*conversation{}}, nil
}

// Process serializes turns per speaker; waiting also consumes the timeout budget.
func (c *Client) Process(ctx context.Context, deviceID, text string) Result {
	if deviceID == "" || len(deviceID) > 256 || strings.TrimSpace(text) == "" || len(text) > 65536 || !utf8.ValidString(text) {
		return Result{Err: errors.New("invalid Assist input")}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(c.cfg.TimeoutMS)*time.Millisecond)
	defer cancel()
	c.mu.Lock()
	for key, item := range c.conversations {
		if time.Since(item.used) > 30*time.Minute && len(item.busy) == 0 {
			delete(c.conversations, key)
		}
	}
	item := c.conversations[deviceID]
	if item == nil {
		if len(c.conversations) >= 1024 {
			c.mu.Unlock()
			return Result{Err: errors.New("Assist conversation limit reached")}
		}
		item = &conversation{id: uuid.NewString(), busy: make(chan struct{}, 1)}
		c.conversations[deviceID] = item
	}
	item.used = time.Now()
	c.mu.Unlock()
	select {
	case item.busy <- struct{}{}:
		defer func() { <-item.busy }()
	case <-ctx.Done():
		return Result{Err: ctx.Err()}
	}
	if ctx.Err() != nil {
		return Result{Err: ctx.Err()}
	}
	data := map[string]any{"text": text, "language": c.cfg.Language, "agent_id": c.cfg.AgentID, "conversation_id": item.id}
	raw, err := c.tools.Call(ctx, "ha_call_service", map[string]any{"domain": "conversation", "service": "process", "data": data, "return_response": true, "wait": true})
	if ctx.Err() != nil {
		return Result{Err: ctx.Err()}
	}
	if err != nil {
		return Result{Err: errors.New("Assist MCP call failed")}
	}
	result, id := parse(raw)
	if result.Status != Failed && id != "" {
		item.id = id
	}
	return result
}

func parse(raw jsontext.Value) (Result, string) {
	var envelope struct {
		ServiceResponse struct {
			ConversationID string `json:"conversation_id"`
			Response       struct {
				Type string `json:"response_type"`
				Data struct {
					Code string `json:"code"`
				} `json:"data"`
				Speech struct {
					Plain struct {
						Speech string `json:"speech"`
					} `json:"plain"`
				} `json:"speech"`
			} `json:"response"`
		} `json:"service_response"`
	}
	failed := Result{Err: errors.New("invalid or failed Assist response")}
	if json.Unmarshal(raw, &envelope) != nil {
		return failed, ""
	}
	s := envelope.ServiceResponse
	if len(s.ConversationID) > 256 {
		return failed, ""
	}
	switch s.Response.Type {
	case "action_done", "query_answer":
		if strings.TrimSpace(s.Response.Speech.Plain.Speech) == "" {
			return failed, ""
		}
		return Result{Status: Matched, Speech: s.Response.Speech.Plain.Speech}, s.ConversationID
	case "error":
		if s.Response.Data.Code == "no_intent_match" {
			return Result{Status: NoMatch}, s.ConversationID
		}
	}
	return failed, ""
}
