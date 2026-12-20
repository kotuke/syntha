package core

import (
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kotuke/syntha/internal/engine"
)

func TestCatalogTracksRunningServer(t *testing.T) {
	e := newFakeEngine()
	e.models[1].Name = "Running"
	h := newHarness(t, e)
	h.waitPhase(PhaseStopped)
	port := freeTestPort(t)
	h.s.StartOn(port)
	h.waitPhase(PhaseLoading)
	if h.s.ServerState().Endpoint != nil {
		t.Fatal("published before readiness")
	}
	h.snap(func(s *engine.Snapshot) { *s = engine.Snapshot{Reachable: true, Ready: true, Authorized: true} })
	h.step(time.Second)
	h.waitPhase(PhaseReady)
	end := h.s.ServerState().Endpoint
	if end == nil || end.Port != port || end.Name != "Running" || !end.RequiresKey {
		t.Fatalf("expected actual server, got %+v", end)
	}
	h.snap(func(s *engine.Snapshot) { s.Released = true })
	h.step(time.Second)
	h.waitPhase(PhaseReleased)
	if got := h.s.ServerState().Endpoint; got == nil || *got != *end {
		t.Fatal("idle weight release should keep the server available")
	}
	h.s.Stop()
	h.waitPhase(PhaseStopped)
	if h.s.ServerState().Endpoint != nil {
		t.Fatal("published after stop")
	}
}

func TestStartLocalSwitchUsesTargetSettings(t *testing.T) {
	first, next := newFakeEngine(), newFakeEngine()
	next.id = "second"
	key := ModelKey{"second", "m/a"}
	h := newHarnessWith(t, first, first, func(o *Options) {
		o.Settings.Contexts = map[ModelKey]int{key: 8192}
		o.Settings.Options = map[ModelKey]engine.ModelOptions{
			key: {DraftModel: "draft", LoRA: "adapter", NoVision: true},
		}
	}, next)
	var selected bool
	if err := h.s.StartLocal(key, func() { selected = true }); err != nil {
		t.Fatal(err)
	}
	state := h.s.ServerState()
	if !selected || state.Selected != key || state.Active != key || state.Phase != PhaseLoading {
		t.Fatalf("selection: %v, state: %+v", selected, state)
	}
	proc := h.st.last()
	if !slices.Equal(proc.argv[5:], []string{"--ctx", "8192", "--draft-model", "draft", "--lora", "adapter"}) {
		t.Fatalf("argv: %v", proc.argv)
	}
	if err := h.s.StopLocal(ModelKey{"fake", "m/a"}); err == nil || len(proc.sent()) > 0 {
		t.Fatal("stopped a model of another engine")
	}
	if err := h.s.StopLocal(key); err != nil {
		t.Fatal(err)
	}
	h.waitPhase(PhaseStopped)
	if !slices.Equal(proc.sent(), []syscall.Signal{syscall.SIGINT}) || h.s.ServerState().Active.Model != "" {
		t.Fatal("expected one graceful stop")
	}
}

func TestLocalControlRejectsUnavailableAndExternal(t *testing.T) {
	first, next := newFakeEngine(), newFakeEngine()
	next.id = "second"
	h := newHarness(t, first, next)
	before := h.s.ServerState()
	key := ModelKey{"second", "m/a"}
	reject := func() {
		t.Helper()
		if err := h.s.StartLocal(key, func() { t.Error("changed selection") }); err == nil {
			t.Fatal("accepted unavailable model")
		}
		if h.s.ServerState() != before {
			t.Fatal("changed state on rejection")
		}
	}
	next.set(func(e *fakeEngine) { e.models = []engine.Model{{ID: "m/b"}} })
	reject()
	next.set(func(e *fakeEngine) {
		e.models = []engine.Model{{ID: key.Model}}
		e.inst.Installed = false
	})
	reject()
	next.set(func(e *fakeEngine) {
		e.inst.Installed = true
		e.running = []engine.Running{{PID: 42, Model: key.Model, Port: h.port}}
	})
	reject()
	first.set(func(e *fakeEngine) { e.running = []engine.Running{{PID: 43, Port: h.port, Model: "m/b"}} })
	h.s.Recheck()
	h.waitPhase(PhaseExternal)
	if h.s.ServerState().Active.Model != "" || h.s.ServerState().Endpoint != nil || h.s.StopLocal(before.Selected) == nil {
		t.Fatal("claimed an external server")
	}
}

func TestLocalConcurrentStartsNeverRestart(t *testing.T) {
	h := newHarness(t, newFakeEngine())
	keys := []ModelKey{{"fake", "m/a"}, {"fake", "m/b"}}
	var wg sync.WaitGroup
	results := make(chan ModelKey, len(keys))
	for _, key := range keys {
		wg.Go(func() {
			if h.s.StartLocal(key, nil) == nil {
				results <- key
			}
		})
	}
	wg.Wait()
	if len(results) != 1 || h.s.ServerState().Active != <-results || len(h.st.last().sent()) != 0 {
		t.Fatal("concurrent starts must launch a single model")
	}
}

func TestLocalControlPreservesPanelRestart(t *testing.T) {
	h := newHarness(t, newFakeEngine())
	h.st.exitOn = nil
	proc := h.startReady()
	defer proc.exit(0)
	h.s.SelectModel("m/a")
	h.waitPhase(PhaseStopping)
	state := h.s.ServerState()
	if state.Active.Model != "m/b" || state.Selected.Model != "m/a" || state.Endpoint != nil {
		t.Fatalf("state: %+v", state)
	}
	if h.s.StopLocal(state.Active) == nil || h.s.StartLocal(state.Selected, nil) == nil {
		t.Fatal("interfered with panel restart")
	}
	h.s.Stop()
	h.s.doWait(func() {})
}
