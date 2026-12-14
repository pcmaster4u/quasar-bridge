package main

import "testing"

func TestProgressWatchdogConfig(t *testing.T) {
	cfg, err := readConfig(configFile(t, `{"mode":"observe"}`))
	if err != nil || cfg.LocalProgress.WatchdogMS != 4000 {
		t.Fatalf("defaults: %v, %d", err, cfg.LocalProgress.WatchdogMS)
	}
	cfg, err = readConfig(configFile(t, `{"mode":"observe","local_progress":{"watchdog_ms":1500}}`))
	if err != nil || cfg.LocalProgress.WatchdogMS != 1500 {
		t.Fatalf("override: %v", err)
	}
	for _, value := range []string{"0", "-1", "99", "10001", "null", "1.5", `"4000"`} {
		if _, err := readConfig(configFile(t, `{"mode":"observe","local_progress":{"watchdog_ms":`+value+`}}`)); err == nil {
			t.Errorf("accepted %s", value)
		}
	}
}
