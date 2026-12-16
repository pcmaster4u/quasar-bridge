package main

import (
	"context"
	"quasarbridge/internal/assistant"
)

type speakerConfig struct {
	Name        string `json:"name"`
	Thermometer string `json:"thermometer_entity_id"`
}

func speakerSnapshots(ctx context.Context, cfg config, fallback *assistant.Snapshot) func(context.Context) *assistant.Snapshot {
	snapshots := make(map[string]*assistant.Snapshot, len(cfg.Speakers))
	for key, speaker := range cfg.Speakers {
		if speaker.Thermometer == "" {
			continue
		}
		c := cfg.HomeSnapshot
		c.Entities = append(append([]string(nil), c.Entities...), speaker.Thermometer)
		s := assistant.NewSnapshot(c, cfg.AssistantTools)
		snapshots[key] = s
		go s.Run(ctx)
	}
	return func(ctx context.Context) *assistant.Snapshot {
		device, remote := assistant.SnapshotSpeaker(ctx)
		if s := snapshots[device]; s != nil {
			return s
		}
		if s := snapshots[remote]; s != nil {
			return s
		}
		return fallback
	}
}
