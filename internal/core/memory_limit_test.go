package core

import (
	"fmt"
	"slices"
	"testing"

	"github.com/kotuke/syntha/internal/engine"
)

type budgetEngine struct{ *fakeEngine }

func (e budgetEngine) Info() engine.Info {
	info := e.fakeEngine.Info()
	info.Caps.MemoryLimit = true
	return info
}

func (e budgetEngine) ServeCommand(c engine.Config) ([]string, []string) {
	args, env := e.fakeEngine.ServeCommand(c)
	return append(args, "--budget", fmt.Sprint(c.MemoryLimitGiB)), env
}

func (e budgetEngine) ClassifyFailure(code int, tail []string) engine.Failure {
	if slices.Contains(tail, "smaller window") {
		return engine.Failure{Kind: engine.FailMemory, ContextLimit: 81905}
	}
	return e.fakeEngine.ClassifyFailure(code, tail)
}

func budgetHarness(t *testing.T, maximize bool) *harness {
	t.Helper()
	eng := newFakeEngine()
	eng.models[1].ContextLength = 1 << 20
	eng.models[1].MaxContext = 1010000
	return newHarnessWith(t, eng, budgetEngine{eng}, func(o *Options) {
		o.Settings.Options = map[ModelKey]engine.ModelOptions{
			{"fake", "m/b"}: {MemoryLimitGiB: 24, MaximizeContext: maximize},
			{"fake", "m/a"}: {MemoryLimitGiB: 20},
		}
		if !maximize {
			o.Settings.Contexts = map[ModelKey]int{{"fake", "m/b"}: 131072}
		}
	})
}

func TestMaximumKeepsBudget(t *testing.T) {
	h := budgetHarness(t, true)
	h.s.Start()
	h.waitPhase(PhaseLoading)
	p := h.st.last()
	if !slices.Contains(p.argv, "1010000") || !slices.Contains(p.argv, "24") {
		t.Fatal(p.argv)
	}
	p.say("smaller window")
	p.exit(1)
	h.wait("retry", func(v View) bool { return h.st.count() == 2 && v.Phase == PhaseLoading })
	p = h.st.last()
	if !slices.Contains(p.argv, "81905") || !slices.Contains(p.argv, "24") {
		t.Fatal(p.argv)
	}
	p.say("READY")
	if v := h.waitPhase(PhaseReady); v.PendingRestart {
		t.Fatal("reduced runtime window changed preferences")
	}
	st := h.s.Settings()
	key := ModelKey{"fake", "m/b"}
	if !st.Options[key].MaximizeContext || st.Contexts[key] != 0 {
		t.Fatal(st.Options, st.Contexts)
	}
	st.Options[ModelKey{"fake", "m/a"}] = engine.ModelOptions{MemoryLimitGiB: 28}
	h.s.Apply(st)
	h.s.doWait(func() {})
	if h.s.PendingRestart() {
		t.Fatal("another model needs restart")
	}
	st.Options[key] = engine.ModelOptions{MaximizeContext: true, MemoryLimitGiB: 28}
	h.s.Apply(st)
	h.wait("changed budget", func(v View) bool { return v.PendingRestart })
}

func TestMaximumRetryBounds(t *testing.T) {
	for _, tc := range []struct {
		name     string
		maximum  bool
		line     string
		attempts int
	}{
		{"fixed", false, "smaller window", 1},
		{"other failure", true, "memory", 1},
		{"at most once", true, "smaller window", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := budgetHarness(t, tc.maximum)
			h.s.Start()
			for i := 1; i <= tc.attempts; i++ {
				h.wait("start", func(v View) bool { return h.st.count() == i && v.Phase == PhaseLoading })
				p := h.st.last()
				p.say(tc.line)
				p.exit(1)
			}
			h.waitPhase(PhaseError)
			if h.st.count() != tc.attempts {
				t.Fatal(h.st.count())
			}
		})
	}
}

func TestNativeWindow(t *testing.T) {
	models := []engine.Model{
		{ID: "short", ContextLength: 262144, MaxContext: 1010000},
		{ID: "long", ContextLength: 1048576},
		{ID: "unknown", MaxContext: 1010000},
	}
	for id, want := range map[string]int{"short": 262144, "long": 1000000, "unknown": 0, "missing": 0} {
		if n := nativeWindow(models, id, 1000000); n != want {
			t.Errorf("%s: got %d, want %d", id, n, want)
		}
	}
}

func TestMaximumRejectsStalePlan(t *testing.T) {
	h := budgetHarness(t, true)
	h.s.Start()
	h.waitPhase(PhaseLoading)
	p := h.st.last()
	st := h.s.Settings()
	st.Options[ModelKey{"fake", "m/b"}] = engine.ModelOptions{MaximizeContext: true, MemoryLimitGiB: 16}
	h.s.Apply(st)
	h.wait("new budget", func(v View) bool { return v.PendingRestart })
	p.say("smaller window")
	p.exit(1)
	h.waitPhase(PhaseStopped)
	h.s.doWait(func() {})
	if h.st.count() != 1 {
		t.Fatal("retried with the old budget")
	}
}
