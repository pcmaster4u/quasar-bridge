// Package assistant runs built-in and configured MCP tools for LLM answers.
package assistant

import (
	"errors"
	"time"
	_ "time/tzdata" // Speaker firmware may not have an IANA zoneinfo database.
)

type Config struct {
	PromptProfile     string            `json:"prompt_profile,omitempty"`
	QuestionTools     []string          `json:"question_tools,omitzero"`
	SystemPrompt      string            `json:"system_prompt,omitempty"`
	MCPServers        []MCPServerConfig `json:"mcp_servers,omitempty"`
	Enabled           bool              `json:"enabled"`
	History           bool              `json:"history"`
	Time              bool              `json:"time"`
	PlaySound         bool              `json:"play_sound"`
	Timezone          string            `json:"timezone"`
	QuestionMaxRounds int               `json:"question_max_rounds"`
	MaxRounds         int               `json:"max_rounds"`
	MaxCalls          int               `json:"max_calls"`
	HistoryMaxScanMB  int               `json:"history_max_scan_mb"`
	// Removed features (web page reading, music playback, self-update, voice
	// configuration): existing configuration files may still contain these
	// keys. They are accepted and ignored so an upgrade does not reject the file.
	LegacyConfiguration any `json:"configuration,omitempty"`
	LegacyUpdates       any `json:"updates,omitempty"`
	LegacyWeb           any `json:"web,omitempty"`
	LegacyWebTimeoutMS  any `json:"web_timeout_ms,omitempty"`
	LegacyWebMaxBytes   any `json:"web_max_bytes,omitempty"`
	LegacyWebMaxChars   any `json:"web_max_chars,omitempty"`
	LegacyMusicBaseURL  any `json:"music_base_url,omitempty"`
}

func DefaultConfig() Config {
	return Config{Enabled: false, History: true, Time: true, Timezone: "UTC", QuestionMaxRounds: 2, MaxRounds: 3, MaxCalls: 4, HistoryMaxScanMB: 16}
}
func (c Config) Validate() error {
	if err := validateDiet(c); err != nil {
		return err
	}
	if err := validateMCP(c.MCPServers); err != nil {
		return err
	}
	for _, server := range c.MCPServers {
		if !server.Disabled && !c.Enabled {
			return errors.New("MCP servers require assistant_tools.enabled")
		}
	}
	if c.QuestionMaxRounds < 1 || c.QuestionMaxRounds > 5 || c.MaxRounds < 1 || c.MaxRounds > 5 || c.MaxCalls < 1 || c.MaxCalls > 10 || c.HistoryMaxScanMB < 1 || c.HistoryMaxScanMB > 64 {
		return errors.New("invalid assistant_tools limits")
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		return errors.New("invalid assistant_tools timezone")
	}
	return nil
}
