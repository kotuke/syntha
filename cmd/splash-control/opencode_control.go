package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kotuke/syntha/internal/appdata"
	"github.com/kotuke/syntha/internal/core"
	"github.com/kotuke/syntha/internal/engine"
	"github.com/kotuke/syntha/internal/opencode"
	"github.com/kotuke/syntha/internal/settings"
)

type openCodeStatus struct {
	Phase    string            `json:"phase"`
	Active   string            `json:"active"`
	Selected string            `json:"selected"`
	Error    string            `json:"error"`
	Warmup   *float64          `json:"warmup,omitempty"`
	Endpoint *openCodeEndpoint `json:"endpoint,omitempty"`
}

type openCodeEndpoint struct {
	Generation  int    `json:"generation"`
	Port        int    `json:"port"`
	Engine      string `json:"engine"`
	Name        string `json:"name"`
	RequiresKey bool   `json:"requiresKey"`
}

type openCodeModel struct {
	Key        string `json:"key"`
	Engine     string `json:"engine"`
	EngineName string `json:"engineName"`
	Name       string `json:"name"`
	Variant    string `json:"variant"`
}

// Some engines use absolute paths as IDs. Keys stay stable across lists,
// without sending those paths to the plugin.
func openCodeKey(k core.ModelKey) string {
	if k.Model == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(k.Engine + "\x00" + k.Model))
	return hex.EncodeToString(sum[:])
}

func openCodeState(s core.ServerState) openCodeStatus {
	v := openCodeStatus{Active: openCodeKey(s.Active), Selected: openCodeKey(s.Selected)}
	if e := s.Endpoint; e != nil && v.Active != "" {
		m := engine.Model{ID: s.Active.Model, Name: e.Name, Variant: e.Variant}
		if m.Name != "" {
			m.Name = filepath.Base(m.Name)
		}
		name, _ := opencode.ModelLabel(m)
		v.Endpoint = &openCodeEndpoint{e.Generation, e.Port, s.Active.Engine, name, e.RequiresKey}
	}
	switch s.Phase {
	case core.PhaseStopped, core.PhaseNotInstalled, core.PhaseNoInstaller:
		v.Phase = "stopped"
	case core.PhaseLoading, core.PhaseRestoring:
		v.Phase = "loading"
	case core.PhaseReady:
		v.Phase = "ready"
	case core.PhaseGenerating:
		v.Phase = "generating"
	case core.PhaseReleased:
		v.Phase = "unloaded"
	case core.PhaseStopping:
		v.Phase = "stopping"
	case core.PhaseExternal:
		v.Phase = "external"
	case core.PhaseUnresponsive:
		v.Phase, v.Error = "failed", "Server is not responding"
	case core.PhaseInstallFailed, core.PhaseError:
		// Never expose engine output: it may contain paths or secrets.
		v.Phase, v.Error = "failed", "Splash server failed"
		switch s.Failure {
		case engine.FailMemory:
			v.Error = "Not enough memory"
		case engine.FailModel:
			v.Error = "Model files unavailable"
		case engine.FailPortBusy, engine.FailAlreadyServing:
			v.Error = "Server port is busy"
		case engine.FailNoKey:
			v.Error = "Network access requires an API key"
		}
	default:
		v.Phase = "busy"
	}
	if s.Busy {
		v.Phase, v.Error = "busy", ""
	}
	// Only warm-up counts are a fraction of work. GPU layer counts
	// describe placement; zero completed steps differs from no estimate.
	if stage := s.LoadStage; v.Phase == "loading" && stage.Kind == engine.LoadWarmup && stage.Total > 0 {
		fraction := float64(min(max(stage.Done, 0), stage.Total)) / float64(stage.Total)
		v.Warmup = &fraction
	}
	return v
}

func openCodeModels(e engine.Engine) ([]openCodeModel, map[string]core.ModelKey) {
	rows := []openCodeModel{}
	keys := make(map[string]core.ModelKey)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if !e.Installer().Detect(ctx).Installed {
		return rows, keys
	}
	models, err := e.Models(ctx)
	if err != nil {
		return rows, keys
	}
	info := e.Info()
	for _, m := range models {
		id := core.ModelKey{Engine: info.ID, Model: m.ID}
		key := openCodeKey(id)
		if _, seen := keys[key]; seen || key == "" {
			continue
		}
		keys[key] = id
		if strings.Contains(m.Name, "/") {
			m.Name = filepath.Base(m.Name)
		}
		if strings.Contains(m.Variant, "/") {
			m.Variant = filepath.Base(m.Variant)
		}
		name, variant := opencode.ModelLabel(m)
		rows = append(rows, openCodeModel{key, info.ID, info.Name, name, variant})
	}
	return rows, keys
}

// Read on each start, not when a client attaches: the shared helper may
// outlive many changes in Syntha. A missing profile means engine defaults.
// Never migrate it or inherit the panel's network or update settings.
func applyModelPreferences(sup *core.Supervisor, id core.ModelKey) error {
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	path := filepath.Join(appdata.Dir(root, "Syntha"), "settings.json")
	prefs, err := settings.Load(path, settings.Defaults(""))
	if err != nil {
		return err
	}
	st := sup.Settings()
	st.Contexts = map[core.ModelKey]int{id: prefs.Context(id.Engine, id.Model)}
	st.Options = map[core.ModelKey]engine.ModelOptions{id: prefs.ModelOptions(id.Engine, id.Model)}
	// Apply and StartLocal use the same FIFO worker. Replacing both maps
	// also clears a limit or fixed context reset to Auto since last time.
	sup.Apply(st)
	return nil
}

func openCodeControl(sup *core.Supervisor, e engine.Engine) opencode.Control {
	var mu sync.Mutex
	var keys map[string]core.ModelKey
	var changing atomic.Bool
	return func(action, key string) (any, error) {
		if action == "start" || action == "stop" {
			if !changing.CompareAndSwap(false, true) {
				return nil, errors.New("Splash is busy")
			}
			defer changing.Store(false)
		}
		switch action {
		case "status":
			state := sup.ServerState()
			state.Busy = state.Busy || changing.Load()
			return openCodeState(state), nil
		case "list":
			rows, index := openCodeModels(e)
			mu.Lock()
			keys = index
			mu.Unlock()
			return rows, nil
		case "start":
			mu.Lock()
			id, ok := keys[key]
			mu.Unlock()
			if !ok {
				return nil, errors.New("unknown model; refresh the model list")
			}
			state := sup.ServerState()
			if state.Busy || state.Active.Model != "" || state.Phase == core.PhaseExternal {
				return nil, errors.New("Splash is busy or another server is running")
			}
			if err := applyModelPreferences(sup, id); err != nil {
				// Don't silently launch without a budget or send file details to a client.
				return nil, errors.New("Could not read Syntha model settings")
			}
			if err := sup.StartLocal(id, nil); err != nil {
				if state := openCodeState(sup.ServerState()); state.Error != "" {
					return nil, errors.New(state.Error)
				}
				return nil, errors.New("Could not start Splash; refresh the model list")
			}
		case "stop":
			active := sup.ServerState().Active
			if key == "" || openCodeKey(active) != key {
				return nil, errors.New("Splash is not running this model")
			}
			if err := sup.StopLocal(active); err != nil {
				return nil, errors.New("Splash is busy")
			}
		default:
			return nil, errors.New("unknown command")
		}
		return openCodeState(sup.ServerState()), nil
	}
}
