package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kotuke/syntha/internal/core"
	"github.com/kotuke/syntha/internal/engine"
	"github.com/kotuke/syntha/internal/gguf"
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
		v.Endpoint = &openCodeEndpoint{e.Generation, e.Port, s.Active.Engine, opencode.ModelName(m), e.RequiresKey}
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
		v.Phase, v.Error = "failed", "Server failed; check Syntha"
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

func openCodeModels(engines []engine.Engine) ([]openCodeModel, map[string]core.ModelKey) {
	rows := []openCodeModel{}
	keys := make(map[string]core.ModelKey)
	for _, e := range engines {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if !e.Installer().Detect(ctx).Installed {
			cancel()
			continue
		}
		models, err := e.Models(ctx)
		cancel()
		if err != nil {
			continue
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
			// The tag can include the whole source stem when the GGUF
			// header differs from the repository name.
			variant := gguf.Tag(m.Variant, gguf.RepoBase(m.Name))
			rows = append(rows, openCodeModel{key, info.ID, info.Name, opencode.ModelName(m), variant})
		}
	}
	return rows, keys
}

func (a *app) openCodeControl(engines []engine.Engine) func(action, key string) (any, error) {
	var mu sync.Mutex
	var keys map[string]core.ModelKey
	var changing atomic.Bool
	return func(action, key string) (any, error) {
		if a.quitting.Load() {
			return nil, errors.New("Syntha is shutting down")
		}
		if action == "start" || action == "stop" {
			if !changing.CompareAndSwap(false, true) {
				return nil, errors.New("Syntha is busy")
			}
			defer changing.Store(false)
		}
		switch action {
		case "status":
			state := a.sup.ServerState()
			state.Busy = state.Busy || changing.Load()
			return openCodeState(state), nil
		case "list":
			rows, index := openCodeModels(engines)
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
			state := a.sup.ServerState()
			if state.Busy || state.Active.Model != "" || state.Phase == core.PhaseExternal {
				return nil, errors.New("Syntha is busy or another server is running")
			}
			select {
			case <-a.keyReady:
				// loadSystem closes keyReady before queuing its own Apply.
				a.applyCore()
			default:
				return nil, errors.New("Syntha is still starting")
			}
			err := a.sup.StartLocal(id, func() {
				a.update(func(st *settings.Settings) {
					st.Engine = id.Engine
					st.SetModel(id.Engine, id.Model)
				})
				if a.win != nil && !a.quitting.Load() {
					a.win.Update(func() { a.panel.SetPrefs(a.prefs()) })
				}
			})
			if err != nil {
				return nil, err
			}
		case "stop":
			active := a.sup.ServerState().Active
			if key == "" || openCodeKey(active) != key {
				return nil, errors.New("Syntha is not running this model")
			}
			if err := a.sup.StopLocal(active); err != nil {
				return nil, err
			}
		default:
			return nil, errors.New("unknown command")
		}
		return openCodeState(a.sup.ServerState()), nil
	}
}
