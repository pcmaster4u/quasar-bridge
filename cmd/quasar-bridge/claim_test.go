package main

import (
	"testing"

	"quasarbridge/internal/bridge"
	"quasarbridge/internal/claim"
)

func TestClaimConfiguration(t *testing.T) {
	for _, raw := range []string{`{}`, `{"claim":{"mode":"off"}}`, `{"claim":{"mode":"observe","url":"http://localhost:8091","token_env":"TEST_QB_TOKEN"}}`, `{"claim":{"mode":"enforce","url":"https://example.com","token_env":"TEST_QB_TOKEN"}}`} {
		cfg, err := parseConfig([]byte(raw), true)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("TEST_QB_TOKEN", "fixture-token")
		e := new(bridge.Engine)
		if err := configureClaim(e, cfg.Claim); err != nil {
			t.Fatal(err)
		}
		active := cfg.Claim.Mode == "observe" || cfg.Claim.Mode == "enforce"
		if (e.Claimer != nil) != active {
			t.Fatal("claim activation mismatch")
		}
	}
	for _, raw := range []string{`{"claim":{"mode":"other"}}`, `{"claim":{"mode":"observe"}}`, `{"claim":{"mode":"enforce","url":"http://user:password@localhost","token_env":"T"}}`} {
		if _, err := parseConfig([]byte(raw), true); err == nil {
			t.Fatal("invalid claim configuration accepted")
		}
	}
	t.Setenv("TEST_QB_TOKEN", "")
	if err := configureClaim(new(bridge.Engine), claim.Config{Mode: "observe", URL: "http://localhost:8091", TokenEnv: "TEST_QB_TOKEN"}); err == nil {
		t.Fatal("empty token accepted")
	}
}
