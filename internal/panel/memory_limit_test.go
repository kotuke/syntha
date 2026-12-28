package panel

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/kotuke/syntha/internal/core"
	"github.com/kotuke/syntha/internal/engine"
)

func TestModelMemoryLimit(t *testing.T) {
	for _, lang := range languages[1:] {
		t.Run(lang, func(t *testing.T) {
			b := newBench(t, lang)
			m := b.m
			v := quickView(core.PhaseStopped)
			id := v.Model.ID
			want := engine.ModelOptions{NoVision: true, DraftModel: quickSource, LoRA: "/cache/snapshots/pi"}
			b.p.pref.Options = map[string]engine.ModelOptions{id: want}
			b.p.pref.Contexts = map[string]int{id: 64 << 10}
			b.show(v, 0)
			b.click(m.Settings())
			b.clickEnd(m.MemoryLimit())
			b.want(m.SizeGiB(20), m.SizeGiB(24), m.SizeGiB(28), m.CtxOther())
			b.none(m.SizeGiB(48))
			b.click(m.SizeGiB(24))
			b.want(m.MemoryLimitNote())
			b.none(m.CtxMaximumTip(), m.SizeGiB(28))
			b.clickEnd(m.Context())
			b.click(m.CtxMaximum())
			b.tt.Frame()
			b.want(m.CtxMaximumTip(), m.SizeGiB(24))
			want.MemoryLimitGiB, want.MaximizeContext = 24, true
			pr := b.lastPrefs()
			if _, fixed := pr.Contexts[id]; fixed || pr.Options[id] != want || len(b.rec.prefs) != 2 {
				t.Fatalf("context %v, options %+v, calls %v", pr.Contexts, pr.Options, b.rec.calls)
			}
			b.click(m.Back())
			b.click(m.Context() + " " + m.CtxMaximum())
			b.want(m.CtxAuto(), "32K")
			b.tt.Key(0, ui.KeyEscape)
			b.none("32K")
			v.Phase, v.Snapshot.ContextTokens = core.PhaseReady, 128<<10
			b.show(v, 0)
			b.click(m.Context() + " 128K")
			b.wantRows(m.CtxMaximum(), m.CtxAuto(), "32K")
			b.tt.Key(0, ui.KeyEnter) // Maximum is still checked, not the live 128K.
			b.none(m.RestartModel())
			if len(b.rec.prefs) != 2 {
				t.Fatalf("reselecting Maximum: %v", b.rec.calls)
			}
			b.notCalled("Restart")
		})
	}
}

func TestCustomMemoryLimit(t *testing.T) {
	b := newBench(t, "en")
	v := twoModels(quickView(core.PhaseStopped), 0)
	b.show(v, 0)
	b.click("Settings")
	other := func() {
		b.clickEnd(b.m.MemoryLimit())
		b.click("Other…")
		b.want("Limit in GiB")
	}
	enter := func(value string) {
		b.tt.Type(value)
		b.tt.Key(0, ui.KeyEnter)
		b.tt.Frame()
	}
	for _, bad := range []string{"0", "-1", "24.5", "48", "99999999999999999999"} {
		other()
		enter(bad)
		b.want(b.m.MemoryLimitBad(47))
		b.tt.Key(0, ui.KeyEscape)
		b.none("Limit in GiB")
	}
	b.notCalled("SetPrefs")
	other()
	enter("47")
	b.want("47 GiB")
	b.clickEnd(b.m.MemoryLimit())
	b.selectLeads("32 GiB", 7, 8)
	b.tt.Key(0, ui.KeyEnd)
	b.tt.Key(0, ui.KeyEnter)
	b.tt.Type("25")
	v.Model = secondModel
	b.show(v, 0)
	b.none("Limit in GiB", "47 GiB", b.m.MemoryLimitNote())
	b.p.SetMemory(0)
	other()
	enter("1025")
	b.want(b.m.MemoryLimitBad(1024))
	b.tt.Key(0, ui.KeyEscape)
	other()
	enter("1024")
	pr := b.lastPrefs()
	if len(b.rec.prefs) != 2 || pr.Options[v.Models[0].ID].MemoryLimitGiB != 47 || pr.Options[secondModel.ID].MemoryLimitGiB != 1024 {
		t.Fatalf("per-model limits: %+v, calls %v", pr.Options, b.rec.calls)
	}
}

func TestClearMemoryAndContextChoices(t *testing.T) {
	b := newBench(t, "en")
	v := orcaFeatures(withPhase(core.PhaseStopped))
	id := v.Model.ID
	b.p.pref.Options = map[string]engine.ModelOptions{id: {MaximizeContext: true, MemoryLimitGiB: 20}}
	b.show(v, 0)
	b.click("Settings")
	b.clickEnd(b.m.MemoryLimit())
	b.click("Auto")
	b.want(b.m.MemoryLimitNote())
	b.clickEnd(b.m.Context())
	b.tt.Key(0, ui.KeyHome)
	b.tt.Key(0, ui.KeyEnter)
	b.tt.Frame()
	b.none(b.m.MemoryLimitNote())
	b.want("Needs about 28.8 GB of memory")
	if _, ok := b.lastPrefs().Options[id]; ok {
		t.Fatal("default options still stored")
	}
	b.click("Back")
	for _, target := range []string{"32K", "Other…"} {
		b.click("Context Auto")
		b.click("Maximum")
		b.click("Context Maximum")
		b.click(target)
		if target == "Other…" {
			b.tt.Type("32")
			b.tt.Key(0, ui.KeyEnter)
			b.settle()
		}
		if pr := b.lastPrefs(); pr.Contexts[id] != 32<<10 || pr.Options[id].MaximizeContext {
			t.Fatalf("%s: context %d, options %+v", target, pr.Contexts[id], pr.Options[id])
		}
		b.click("Context 32K")
		b.click("Auto")
	}
	b.notCalled("Restart")
}

func TestMemoryLimitUnavailable(t *testing.T) {
	b := newBench(t, "en")
	v := llamaFeatures()
	v.Phase = core.PhaseStopped
	b.show(v, 0)
	b.click("Context Auto")
	b.none("Maximum")
	b.tt.Key(0, ui.KeyEscape)
	b.click("Settings")
	b.clickEnd(b.m.Context())
	b.want("32K")
	b.none("Maximum", b.m.MemoryLimit(), b.m.MemoryLimitNote())
}
