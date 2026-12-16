package main

import (
	"quasarbridge/internal/assistant"
	"testing"
)

func TestServerRoleConfiguration(t *testing.T) {
	t.Setenv("QUASAR_SERVER_TOKEN", "")
	if _, err := parseConfig([]byte(`{"role":"server"}`), false); err == nil {
		t.Fatal("server without token accepted")
	}
	t.Setenv("QUASAR_SERVER_TOKEN", "fixture")
	if _, err := parseConfig([]byte(`{"role":"server"}`), false); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"role":"bad"}`, `{"server_token":"secret"}`, `{"relay_upstreams":["https://bad"]}`, `{"speakers":{"ip":{"thermometer_entity_id":"bad"}}}`} {
		if _, err := parseConfig([]byte(raw), false); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	t.Setenv("QUASAR_ROLE", "relay")
	t.Setenv("QUASAR_RELAY_UPSTREAMS", " ws://nas/uni.ws, wss://backup/uni.ws ")
	c, err := parseConfig([]byte(`{}`), false)
	if err != nil || c.Role != "relay" || len(c.RelayUpstreams) != 2 {
		t.Fatalf("env: %v", err)
	}
}

func TestSpeakerSnapshotSelection(t *testing.T) {
	cfg := config{HomeSnapshot: assistant.DefaultSnapshotConfig(), AssistantTools: assistant.DefaultConfig(), Speakers: map[string]speakerConfig{"192.0.2.1": {Thermometer: "sensor.office"}, "device-id": {Thermometer: "sensor.bedroom"}}}
	fallback := assistant.NewSnapshot(cfg.HomeSnapshot, cfg.AssistantTools)
	selectSnapshot := speakerSnapshots(t.Context(), cfg, fallback)
	remote := assistant.WithSnapshotRemote(t.Context(), "192.0.2.1")
	office := selectSnapshot(remote)
	bedroom := selectSnapshot(assistant.WithSnapshotDevice(remote, "device-id"))
	if office == fallback || bedroom == office || bedroom == fallback || selectSnapshot(t.Context()) != fallback {
		t.Fatal("snapshot selection")
	}
	if selectSnapshot(assistant.WithSnapshotDevice(remote, "unknown")) != office {
		t.Fatal("unknown device must use remote IP")
	}
	if len(cfg.HomeSnapshot.Entities) != 0 {
		t.Fatal("shared configuration mutated")
	}
}
