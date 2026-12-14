package main

import (
	"errors"
	"quasarbridge/internal/assist"
	"quasarbridge/internal/bridge"
	"quasarbridge/internal/home"
)

func configureAssist(engine *bridge.Engine, cfg assist.Config, hc *home.Controller) error {
	if !cfg.Enabled {
		return nil
	}
	if hc == nil {
		return errors.New("Assist requires QUASAR_HOME_MCP_URL")
	}
	client, err := assist.New(hc.Tools, cfg)
	if err != nil {
		return err
	}
	engine.Assist = client
	return nil
}
