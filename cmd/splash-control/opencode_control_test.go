package main

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kotuke/syntha/internal/core"
	"github.com/kotuke/syntha/internal/engine"
	"github.com/kotuke/syntha/internal/settings"
)

type controlEngine struct {
	engine.Engine
	id        string
	installed bool
	models    []engine.Model
	started   chan engine.Config
	running   []engine.Running
}

type controlInstaller struct {
	engine.Installer
	installed bool
}

func (i controlInstaller) Detect(context.Context) engine.Install {
	return engine.Install{Installed: i.installed}
}

func (i controlInstaller) Describe() engine.InstallInfo { return engine.InstallInfo{} }

func (e *controlEngine) Info() engine.Info {
	return engine.Info{ID: e.id, Name: "Test " + e.id, Caps: engine.Caps{MemoryLimit: true}}
}
func (e *controlEngine) Installer() engine.Installer {
	return controlInstaller{installed: e.installed}
}
func (e *controlEngine) Models(context.Context) ([]engine.Model, error) {
	return e.models, nil
}
func (e *controlEngine) FindRunning() ([]engine.Running, error) { return e.running, nil }
func (e *controlEngine) ServeCommand(cfg engine.Config) ([]string, []string) {
	e.started <- cfg
	return []string{"/bin/sleep", "30"}, nil
}
func (*controlEngine) StopPolicy() engine.StopPolicy {
	return engine.StopPolicy{Graceful: syscall.SIGTERM, Force: syscall.SIGKILL, KillWait: time.Second}
}
func (*controlEngine) Probe(context.Context, engine.Target) engine.Snapshot { return engine.Snapshot{} }

func TestForeignServer(t *testing.T) {
	foreign := exec.Command("/bin/sleep", "30")
	if err := foreign.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = foreign.Process.Kill()
		_ = foreign.Wait()
	}()
	e := &controlEngine{
		id: "splash", installed: true, models: []engine.Model{{ID: "test"}},
		running: []engine.Running{{Model: "test", PID: foreign.Process.Pid, Port: 8000}},
	}
	sup := supervisor(e, t.TempDir(), 8000)
	defer sup.Close()
	control := openCodeControl(sup, e)
	rows, err := control("list", "")
	if err != nil {
		t.Fatal(err)
	}
	key := rows.([]openCodeModel)[0].Key
	for _, action := range []string{"start", "stop"} {
		if _, err := control(action, key); err == nil {
			t.Fatalf("allowed %s on foreign server", action)
		}
	}
	status := openCodeState(sup.ServerState())
	if status.Phase != "external" || status.Endpoint != nil || status.Active != "" {
		t.Fatalf("foreign server: %+v", status)
	}
	sup.Close()
	if err := foreign.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatal(err)
	}
}

func TestOpenCodeControl(t *testing.T) {
	profileRoot(t)
	m := engine.Model{ID: "/private/cache/model.gguf", Name: "Test", Variant: "Q4"}
	e := &controlEngine{id: "splash", installed: true, models: []engine.Model{m, m, {}}, started: make(chan engine.Config, 1)}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	sup := supervisor(e, t.TempDir(), port)
	defer sup.Close()
	control := openCodeControl(sup, e)
	got, err := control("list", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := got.([]openCodeModel)
	if len(rows) != 1 || rows[0].Engine != "splash" || rows[0].Key == "" || rows[0].Name == "" || rows[0].Variant != "Q4" {
		t.Fatalf("list: %+v", rows)
	}
	data, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(data), "/private") {
		t.Fatalf("unsafe list: %s, %v", data, err)
	}
	for _, cmd := range [][2]string{{"stop", ""}, {"start", m.ID}, {"unknown", ""}} {
		if _, err := control(cmd[0], cmd[1]); err == nil {
			t.Errorf("accepted %v", cmd)
		}
	}
	if _, err := control("start", rows[0].Key); err != nil {
		t.Fatal(err)
	}
	if cfg := <-e.started; cfg.Host != "127.0.0.1" || cfg.Access != engine.AccessLocal || cfg.Model != m.ID || cfg.APIKey != "" || cfg.ModelUpdates {
		t.Fatalf("unsafe config: %+v", cfg)
	}
	status, err := control("status", "")
	if err != nil {
		t.Fatal(err)
	}
	s := status.(openCodeStatus)
	if s.Phase != "loading" || s.Active != rows[0].Key || s.Selected != s.Active || s.Error != "" {
		t.Fatalf("status: %+v", s)
	}
	if _, err := control("stop", "unknown"); err == nil {
		t.Fatal("stopped the wrong model")
	}
	if _, err := control("stop", s.Active); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, action := range []string{"list", "status", "start", "list"} {
		wg.Go(func() { _, _ = control(action, "unknown") })
	}
	wg.Wait()
}

func TestEndpointLabelDoesNotExposePaths(t *testing.T) {
	status := openCodeState(core.ServerState{
		Active:   core.ModelKey{Engine: "splash", Model: "/private/model.gguf"},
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

func profileRoot(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestControllerReadsSynthaAtEachStart(t *testing.T) {
	root := profileRoot(t)
	const repo = "NemoChonk-Nano-95B-A7B-Preview-GSQ-RCO-GGUF"
	const id = "ISTA-DASLab/" + repo + ":IQ3_XXS"
	m := engine.Model{ID: id, Name: repo, Variant: "IQ3_XXS", ContextLength: 1 << 20}
	e := &controlEngine{id: "splash", installed: true, models: []engine.Model{m}, started: make(chan engine.Config, 1)}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	sup := supervisor(e, t.TempDir(), port)
	defer sup.Close()
	control := openCodeControl(sup, e)
	got, err := control("list", "")
	if err != nil {
		t.Fatal(err)
	}
	row := got.([]openCodeModel)[0]
	key := core.ModelKey{Engine: "splash", Model: id}
	if row.Key != openCodeKey(key) || row.Name != "Mistral 5 Nano" || row.Variant != m.Variant {
		t.Fatalf("menu: %+v", row)
	}
	status := openCodeState(core.ServerState{Active: key, Phase: core.PhaseReady, Endpoint: &core.Endpoint{}})
	if status.Endpoint == nil || status.Endpoint.Name != row.Name {
		t.Fatalf("catalog: %+v", status.Endpoint)
	}
	start := func() engine.Config {
		t.Helper()
		if _, err := control("start", row.Key); err != nil {
			t.Fatal(err)
		}
		cfg := <-e.started
		if cfg.Model != id || cfg.Host != "127.0.0.1" || cfg.Port != port || cfg.Access != engine.AccessLocal ||
			cfg.APIKey != "" || len(cfg.AllowedHosts) > 0 || cfg.ModelUpdates {
			t.Fatalf("wrong launch: %+v", cfg)
		}
		if _, err := control("stop", row.Key); err != nil {
			t.Fatal(err)
		}
		until := time.Now().Add(3 * time.Second)
		for sup.ServerState().Phase != core.PhaseStopped {
			if time.Now().After(until) {
				t.Fatal("stop timed out")
			}
			time.Sleep(time.Millisecond)
		}
		return cfg
	}
	path := filepath.Join(root, "Lumilo", "settings.json")
	st := settings.Defaults("not-for-the-helper")
	st.Engine, st.Access, st.ModelUpdates = "llamacpp", engine.AccessNetwork, true
	st.SetModel("splash", "another")
	st.SetOptions("llamacpp", id, engine.ModelOptions{MemoryLimitGiB: 8})
	st.SetOptions("splash", id+"-other", engine.ModelOptions{MemoryLimitGiB: 12})
	st.SetOptions("splash", id, engine.ModelOptions{
		MemoryLimitGiB: 24, MaximizeContext: true, NoVision: true, LoRA: "/local/adapter", DraftModel: "o/draft",
	})
	save := func() {
		t.Helper()
		if err := settings.Save(path, st); err != nil {
			t.Fatal(err)
		}
	}
	save()
	if cfg := start(); cfg.MemoryLimitGiB != 24 || !cfg.MaximizeContext || cfg.ContextTokens != 1<<20 ||
		!cfg.NoVision || cfg.LoRA != "/local/adapter" || cfg.DraftModel != "o/draft" {
		t.Fatal(cfg)
	}
	if err := os.Rename(filepath.Dir(path), filepath.Join(root, "Syntha")); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(root, "Syntha", "settings.json")
	st.SetOptions("splash", id, engine.ModelOptions{})
	st.SetContext("splash", id, 65536)
	save()
	if cfg := start(); cfg.MemoryLimitGiB != 0 || cfg.MaximizeContext || cfg.ContextTokens != 65536 ||
		cfg.NoVision || cfg.LoRA != "" || cfg.DraftModel != "" {
		t.Fatal(cfg)
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := control("start", row.Key); err == nil || strings.Contains(err.Error(), root) || len(e.started) != 0 {
		t.Fatalf("unreadable settings: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if cfg := start(); cfg.ContextTokens != 0 || cfg.MemoryLimitGiB != 0 || cfg.MaximizeContext {
		t.Fatal(cfg)
	}
}
