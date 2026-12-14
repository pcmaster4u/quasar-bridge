package main

import (
	"slices"
	"testing"
)

func TestStripPrefixConfigDefaultsAndOverrides(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		want         []string
	}{
		{"omitted", `{}`, []string{"спроси у нейросети", "спроси нейросеть", "спроси у своей модели", "спроси свою модель", "спроси модель"}},
		{"disabled", `{"llm_strip_prefixes":[]}`, nil},
		{"custom", `{"llm_strip_prefixes":["ответь сам"]}`, []string{"ответь сам"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := readConfig(configFile(t, tc.config))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(cfg.LLMStripPrefixes, tc.want) {
				t.Fatalf("prefixes=%q, want %q", cfg.LLMStripPrefixes, tc.want)
			}
		})
	}
}
