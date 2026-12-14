package main

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"quasarbridge/internal/bridge"
	"quasarbridge/internal/journal"
)

// configurationControl holds the configuration active in this process. Routing,
// the conversation log and diagnostics network access are reloaded from the
// file on SIGHUP; every other setting needs a restart.
type configurationControl struct {
	mu               sync.Mutex
	path             string
	active           config
	engine           *bridge.Engine
	logs             *journal.Writer
	applyDiagnostics func(bool) error
}

// Reload applies the saved routing, conversation log and diagnostics network
// access together, or leaves all three unchanged.
func (c *configurationControl) Reload(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	next, err := readConfig(c.path)
	if err != nil {
		return err
	}
	if err := applyReload(next, c.active, c.engine, c.logs); err != nil {
		return err
	}
	if c.applyDiagnostics != nil && next.Diagnostics.NetworkAccess != c.active.Diagnostics.NetworkAccess {
		if err := c.applyDiagnostics(next.Diagnostics.NetworkAccess); err != nil {
			return errors.Join(err, applyReload(c.active, next, c.engine, c.logs))
		}
	}
	c.active = next
	return nil
}

func (c *configurationControl) diagnosticsNetworkAccess() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active.Diagnostics.NetworkAccess
}

// panelWritable lists the only settings the web panel may write.
var panelWritable = []string{"llm_model"}

// setLocked writes the given settings to the configuration file after a backup.
// expected, when set, must equal the file content read by the caller.
func (c *configurationControl) setLocked(ctx context.Context, changes map[string]jsontext.Value, expected []byte) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return nil, errors.New("no configuration changes")
	}
	info, err := os.Lstat(c.path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("configuration must be a regular file, not a symlink")
	}
	raw, err := os.ReadFile(c.path)
	if err != nil {
		return nil, errors.New("cannot read configuration file")
	}
	if expected != nil && !bytes.Equal(expected, raw) {
		return nil, errors.New("configuration changed externally; read it again before retrying")
	}
	if len(raw) > 1<<20 {
		return nil, errors.New("configuration exceeds editing size limit")
	}
	if _, err := parseConfig(raw, false); err != nil {
		return nil, err
	}
	var doc map[string]jsontext.Value
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return nil, errors.New("configuration must be an object")
	}
	for path, value := range changes {
		allowed := false
		for _, p := range panelWritable {
			allowed = allowed || p == path
		}
		if !allowed {
			return nil, errors.New("unknown or unavailable configuration path")
		}
		if !value.IsValid() || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, errors.New("invalid value for " + path)
		}
		if err := setConfigValue(doc, path, value); err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(doc, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return nil, errors.New("cannot encode configuration")
	}
	if _, err := parseConfig(data, false); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Notice edits made outside this process while the candidate was validated.
	current, err := os.ReadFile(c.path)
	if err != nil || !bytes.Equal(raw, current) {
		return nil, errors.New("configuration changed externally; read it again before retrying")
	}
	if err := writeConfiguration(c.path+".voice-backup", raw, 0600); err != nil {
		return nil, errors.New("cannot save configuration backup")
	}
	if err := writeConfiguration(c.path, append(data, '\n'), info.Mode().Perm()&0600); err != nil {
		return nil, errors.New("cannot replace configuration file; previous configuration remains intact")
	}
	return nil, nil
}

func setConfigValue(doc map[string]jsontext.Value, path string, value jsontext.Value) error {
	head, tail, nested := strings.Cut(path, ".")
	if !nested {
		doc[head] = value
		return nil
	}
	child := map[string]jsontext.Value{}
	if raw, ok := doc[head]; ok && json.Unmarshal(raw, &child) != nil {
		return errors.New("configuration section is not an object")
	}
	if child == nil {
		child = map[string]jsontext.Value{}
	}
	if err := setConfigValue(child, tail, value); err != nil {
		return err
	}
	raw, err := json.Marshal(child, json.Deterministic(true))
	doc[head] = raw
	return err
}

func writeConfiguration(path string, data []byte, mode os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".quasar-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err = file.Chmod(mode); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(file.Name(), path)
}
