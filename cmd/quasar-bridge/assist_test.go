package main

import (
	"context"
	"encoding/json/jsontext"
	"quasarbridge/internal/assist"
	"quasarbridge/internal/bridge"
	"quasarbridge/internal/home"
	"testing"
)

type assistCaller struct{}

func (assistCaller) Call(context.Context, string, map[string]any) (jsontext.Value, error) {
	return nil, nil
}

func TestAssistConfigAndWiring(t *testing.T) {
	cfg, err := parseConfig([]byte(`{"assist":{"enabled":true,"timeout_ms":800,"agent_id":"homeassistant","language":"ru"},"routing":{"rules":[{"name":"questions","route":"assist","match":{"regex":"^Есть ли"}}]}}`), false)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Assist.Enabled || cfg.Assist.TimeoutMS != 800 {
		t.Fatal(cfg.Assist)
	}
	e := &bridge.Engine{}
	if err := configureAssist(e, assist.Config{}, nil); err != nil || e.Assist != nil {
		t.Fatal("disabled Assist changed engine")
	}
	if err := configureAssist(e, cfg.Assist, nil); err == nil {
		t.Fatal("enabled Assist accepted without HA")
	}
	if err := configureAssist(e, cfg.Assist, &home.Controller{Tools: assistCaller{}}); err != nil || e.Assist == nil {
		t.Fatal("Assist wiring failed", err)
	}
	for _, body := range []string{`{"assist":{"timeout_ms":-1}}`, `{"assist":{"language":" "}}`, `{"assist":{"extra":true}}`} {
		if _, err := parseConfig([]byte(body), false); err == nil {
			t.Fatal("accepted invalid Assist config")
		}
	}
	defaults, err := parseConfig([]byte(`{}`), false)
	if err != nil || defaults.Assist.Enabled {
		t.Fatal("empty config enables Assist", err)
	}
}
