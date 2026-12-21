package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/kotuke/syntha/internal/core"
	"github.com/kotuke/syntha/internal/engine"
)

type controlEngine struct {
	engine.Engine
	id        string
	installed bool
	models    []engine.Model
}

type controlInstaller struct {
	engine.Installer
	installed bool
}

func (i controlInstaller) Detect(context.Context) engine.Install {
	return engine.Install{Installed: i.installed}
}

func (i controlInstaller) Describe() engine.InstallInfo { return engine.InstallInfo{} }

func (e *controlEngine) Info() engine.Info { return engine.Info{ID: e.id, Name: "Test " + e.id} }
func (e *controlEngine) Installer() engine.Installer {
	return controlInstaller{installed: e.installed}
}
func (e *controlEngine) Models(context.Context) ([]engine.Model, error) {
	return e.models, nil
}
func (e *controlEngine) FindRunning() ([]engine.Running, error) { return nil, nil }

func TestOpenCodeControl(t *testing.T) {
	m := engine.Model{ID: "/private/cache/model.gguf", Name: "Test", Variant: "Q4"}
	first := &controlEngine{id: "first", installed: true, models: []engine.Model{m, m, {}}}
	second := &controlEngine{id: "second", installed: true, models: []engine.Model{m}}
	missing := &controlEngine{id: "missing", models: []engine.Model{m}}
	engines := []engine.Engine{first, second, missing}
	a := &app{keyReady: make(chan struct{})}
	a.st.Engine, a.st.Access = first.id, engine.AccessNetwork
	a.sup = core.New(core.Options{Engine: first, Engines: engines})
	defer a.sup.Close()
	control := a.openCodeControl(engines)
	got, err := control("list", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := got.([]openCodeModel)
	if len(rows) != 2 || rows[0].Engine != "first" || rows[1].Engine != "second" ||
		rows[0].Key == rows[1].Key || rows[1].Name == "" || rows[1].Variant != "Q4" {
		t.Fatalf("list: %+v", rows)
	}
	data, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(data), "/private") {
		t.Fatalf("unsafe list: %s, %v", data, err)
	}
	for _, cmd := range [][2]string{{"stop", ""}, {"start", m.ID}, {"start", rows[1].Key}, {"unknown", ""}} {
		if _, err := control(cmd[0], cmd[1]); err == nil {
			t.Errorf("accepted %v", cmd)
		}
	}
	// Network access without a key must fail preflight before ServeCommand.
	close(a.keyReady)
	if _, err := control("start", rows[1].Key); err == nil {
		t.Fatal("allowed unauthenticated network start")
	}
	a.saves.Wait()
	status, err := control("status", "")
	if err != nil {
		t.Fatal(err)
	}
	s := status.(openCodeStatus)
	if s.Phase != "failed" || s.Active != "" || s.Selected != rows[1].Key || s.Error == "" ||
		a.st.Engine != second.id || a.st.Model(second.id) != m.ID {
		t.Fatalf("status: %+v", s)
	}
	var wg sync.WaitGroup
	for _, action := range []string{"list", "status", "start", "list"} {
		wg.Go(func() { _, _ = control(action, "unknown") })
	}
	wg.Wait()
}

func TestEndpointLabelDoesNotExposePaths(t *testing.T) {
	status := openCodeState(core.ServerState{
		Active:   core.ModelKey{Engine: "llamacpp", Model: "/private/model.gguf"},
		Phase:    core.PhaseReady,
		Endpoint: &core.Endpoint{Generation: 2, Port: 8123, Name: "/private/Qwen4-35B-A3B-GGUF", RequiresKey: true},
	})
	data, err := json.Marshal(status)
	if err != nil || strings.Contains(string(data), "/private") || status.Endpoint == nil ||
		status.Endpoint.Name != "Qwen 4 35B-A3B" || !status.Endpoint.RequiresKey || status.Endpoint.Port != 8123 {
		t.Fatalf("unexpected catalog status: %s, %v", data, err)
	}
}

func TestOpenCodeWarmup(t *testing.T) {
	s := core.ServerState{Phase: core.PhaseLoading}
	for done, want := range map[int]float64{-1: 0, 0: 0, 3: 0.375, 9: 1} {
		s.LoadStage = engine.LoadStage{Kind: engine.LoadWarmup, Done: done, Total: 8}
		if got := openCodeState(s).Warmup; got == nil || *got != want {
			t.Errorf("warm-up %d/8: got %v, want %v", done, got, want)
		}
	}
	for _, state := range []core.ServerState{
		{Phase: core.PhaseLoading, LoadStage: engine.LoadStage{Kind: engine.LoadWarmup}},
		{Phase: core.PhaseLoading, LoadStage: engine.LoadStage{Kind: engine.LoadOffload, Done: 3, Total: 8}},
		{Phase: core.PhaseReady, LoadStage: s.LoadStage},
		{Phase: core.PhaseLoading, Busy: true, LoadStage: s.LoadStage},
	} {
		data, err := json.Marshal(openCodeState(state))
		if err != nil || strings.Contains(string(data), "warmup") {
			t.Fatalf("unexpected warm-up: %s, %v", data, err)
		}
	}
}

func TestOpenCodePhases(t *testing.T) {
	for phase, want := range map[core.Phase]string{
		core.PhaseStopped: "stopped", core.PhaseLoading: "loading", core.PhaseReady: "ready",
		core.PhaseGenerating: "generating", core.PhaseReleased: "unloaded", core.PhaseRestoring: "loading",
		core.PhaseError: "failed", core.PhaseExternal: "external", core.PhaseUnresponsive: "failed",
		core.PhaseStopping: "stopping", core.PhaseInstalling: "busy", core.PhaseInstallFailed: "failed",
		core.PhaseNoInstaller: "stopped", core.PhaseNotInstalled: "stopped",
	} {
		if got := openCodeState(core.ServerState{Phase: phase}); got.Phase != want {
			t.Errorf("phase %v: %s, want %s", phase, got.Phase, want)
		}
	}
}
