package main

import (
	"quasarbridge/internal/bridge"
	"quasarbridge/internal/claim"
)

func configureClaim(engine *bridge.Engine, cfg claim.Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if cfg.Mode == "" || cfg.Mode == "off" {
		return nil
	}
	client, err := claim.NewClient(cfg)
	if err != nil {
		return err
	}
	engine.Claimer, engine.ClaimMode = client, cfg.Mode
	return nil
}
