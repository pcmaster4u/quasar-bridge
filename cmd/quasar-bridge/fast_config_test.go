package main

import (
	"encoding/json/v2"
	"reflect"
	"testing"
)

func TestFastConfigDefaultsAndValidation(t *testing.T) {
	cfg, err := parseConfig([]byte(`{}`), false)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HomeSnapshot.Enabled || cfg.HomeSnapshot.IntervalSeconds != 30 || cfg.HomeSnapshot.MaxChars != 4000 || cfg.AssistantTools.QuestionMaxRounds != 2 || cfg.AssistantTools.MaxRounds != 3 {
		t.Fatal("wrong fast defaults")
	}
	rawDefaults, _ := json.Marshal(cfg)
	roundtrip, err := parseConfig(rawDefaults, false)
	if err != nil || !reflect.DeepEqual(cfg, roundtrip) {
		t.Fatalf("defaults changed after persistence: %v", err)
	}
	for _, raw := range []string{
		`{"assistant_tools":{"question_max_rounds":0}}`,
		`{"home_snapshot":{"interval_seconds":0}}`,
		`{"home_snapshot":{"max_chars":999999}}`,
		`{"home_snapshot":{"enabled":true,"entities":["sensor.water"]}}`,
	} {
		if _, err := parseConfig([]byte(raw), false); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	raw := `{"assistant_tools":{"enabled":true,"mcp_servers":[{"name":"ha-mcp","url":"https://ha.example/mcp","allowed_tools":["ha_eval_template"]}]},"home_snapshot":{"enabled":true,"entities":["sensor.water"],"areas":["Спальня"]}}`
	if _, err := parseConfig([]byte(raw), false); err != nil {
		t.Fatal(err)
	}
}
