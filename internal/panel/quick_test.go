package panel

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/kotuke/syntha/internal/core"
	"github.com/kotuke/syntha/internal/engine"
)

const (
	quickSource = "ml-resources/Muse-Glimmer-1.5-30B-assistant"
	quickLoRA   = "AtomicChat/Qwen4-35B-A3B-Pi-LoRA"
)

func quickView(phase core.Phase) core.View {
	v := orcaFeatures(withPhase(phase))
	v.Version = "1.9.0"
	md := v.Model
	md.Name, md.Owner, md.Variant = "Muse-Glimmer-1.5-30B-Uncensored-GGUF", "AtomicChat", "Q4_K_M"
	md.ID, md.ContextLength = md.Owner+"/"+md.Name+":"+md.Variant, 1<<20
	md.Features.DraftSources = []engine.DraftSource{{ID: quickSource, Name: quickSource, ShortName: "DFlash2"}}
	md.Features.Adapters = []engine.Adapter{{ID: "/cache/snapshots/pi", Name: quickLoRA}}
	v.Model, v.Models = md, []engine.Model{md}
	if phase == core.PhaseLoading {
		v.LoadStage = engine.LoadStage{Kind: engine.LoadWarmup, Done: 9, Total: 15}
	}
	return v
}

func quickBoards() []board {
	var boards []board
	for _, state := range []string{"closed", "default", "selected"} {
		boards = append(boards, board{name: "quick-" + state, build: func(b *bench) {
			v := quickView(core.PhaseLoading)
			b.p.pref.Contexts = map[string]int{v.Model.ID: 1 << 20}
			if state == "selected" {
				b.p.pref.Options = map[string]engine.ModelOptions{v.Model.ID: {DraftModel: quickSource, LoRA: "/cache/snapshots/pi"}}
			}
			b.show(v, 6*time.Second)
			if state != "closed" {
				b.click(b.m.QuickSettings())
			}
		}, check: func(b *bench) {
			b.want(b.m.QuickSettings())
			switch state {
			case "closed":
				b.none(b.m.QuickDraft(), b.m.QuickAdapter())
			case "default":
				b.want(b.m.QuickDraft(), b.m.QuickAdapter(), b.m.DraftDefault(), b.m.DraftOff())
			case "selected":
				b.want("DFlash2", "Pi-LoRA")
			}
		}})
	}
	return boards
}

func TestQuickSettings(t *testing.T) {
	for _, lang := range languages[1:] {
		t.Run(lang, func(t *testing.T) {
			b := newBench(t, lang)
			v := quickView(core.PhaseStopped)
			b.show(v, 0)
			b.tt.Frame()
			b.tt.SetSize(Width, b.p.height)
			b.click(b.m.QuickSettings())
			b.click(b.m.QuickDraft())
			b.want(quickSource)
			b.click(quickSource)
			b.want("DFlash2")
			b.click(b.m.QuickAdapter())
			b.click(quickLoRA)
			b.want("DFlash2", "Pi-LoRA")
			if opt := b.lastPrefs().Options[v.Model.ID]; opt.DraftModel != quickSource || opt.LoRA != "/cache/snapshots/pi" {
				t.Fatalf("saved options: %+v", opt)
			}
			b.click("DFlash2")
			b.click(b.m.DraftDefault())
			if opt := b.lastPrefs().Options[v.Model.ID]; opt.DraftModel != "" || opt.LoRA != "/cache/snapshots/pi" {
				t.Fatalf("restoring the default draft changed the adapter: %+v", opt)
			}
			b.click("Pi-LoRA")
			b.click(b.m.DraftOff())
			if _, ok := b.lastPrefs().Options[v.Model.ID]; ok {
				t.Fatal("default options still stored")
			}
			b.notCalled("Restart")
		})
	}
}

func TestQuickRestart(t *testing.T) {
	for _, phase := range []core.Phase{core.PhaseLoading, core.PhaseReady, core.PhaseGenerating} {
		for _, item := range []string{"context", "maximum", "custom", "draft", "adapter"} {
			b := newBench(t, "en")
			v := quickView(phase)
			b.show(v, 0)
			selectItem := func() {
				switch item {
				case "context":
					b.click("Context Auto")
					b.click("64K")
				case "maximum":
					b.click("Context Auto")
					b.click("Maximum")
				case "custom":
					b.click("Context Auto")
					b.click("Other…")
					b.tt.Type("72")
					b.tt.Key(0, ui.KeyEnter)
					b.settle()
				case "draft":
					b.click("Model settings")
					b.click("Drafter")
					b.click(quickSource)
				case "adapter":
					b.click("Model settings")
					b.click("Adapter")
					b.click(quickLoRA)
				}
			}
			selectItem()
			if phase != core.PhaseLoading {
				b.want(b.m.RestartModel())
				if phase == core.PhaseGenerating {
					b.want(b.m.CutRequests(3))
				}
				b.click("Cancel")
				b.notCalled("SetPrefs", "Restart")
				selectItem()
				b.click(b.m.Restart())
			}
			if !slices.Equal(b.rec.calls, []string{"SetPrefs", "Restart"}) {
				t.Fatalf("phase %v %s: calls %q", phase, item, b.rec.calls)
			}
			p := b.lastPrefs()
			id := v.Model.ID
			if item == "context" && p.Contexts[id] != 64<<10 || item == "custom" && p.Contexts[id] != 72<<10 ||
				item == "maximum" && !p.Options[id].MaximizeContext ||
				item == "draft" && p.Options[id].DraftModel != quickSource || item == "adapter" && p.Options[id].LoRA != "/cache/snapshots/pi" {
				t.Fatalf("phase %v %s: context %d, options %+v", phase, item, p.Contexts[id], p.Options[id])
			}
		}
	}
}

func TestQuickDismiss(t *testing.T) {
	b := newBench(t, "en")
	v := quickView(core.PhaseReady)
	b.show(v, 0)
	b.click("Model settings")
	b.click("Drafter")
	b.tt.Key(0, ui.KeyEscape)
	b.want("Adapter")
	b.none(quickSource)
	b.tt.Key(0, ui.KeyEscape)
	b.none("Adapter")
	b.click("Context Auto")
	b.click("32K")
	b.want(b.m.RestartModel())
	b.show(sample(), 0)
	b.none(b.m.RestartModel())
	b.notCalled("SetPrefs", "Restart")
	v = quickView(core.PhaseLoading)
	v.Download = v.Model.ID
	b.show(v, 0)
	b.none("Model settings")
	b.click("Context Auto")
	b.none("32K")
}

func TestQuickContextKeyboard(t *testing.T) {
	b := newBench(t, "en")
	v := quickView(core.PhaseLoading)
	v.Model.MaxContext = 1_010_000
	v.Models[0] = v.Model
	b.show(v, 0)
	b.tt.Frame()
	b.tt.SetSize(Width, b.p.height)
	b.click("Context Auto")
	b.want("986K")
	b.none("1,024K")
	b.tt.Key(0, ui.KeyEnter)
	b.notCalled("SetPrefs", "Restart")
	b.click("Context Auto")
	b.tt.Key(0, ui.KeyEnd)
	b.tt.Key(0, ui.KeyUp)
	b.tt.Key(0, ui.KeyEnter)
	if got := b.lastPrefs().Contexts[v.Model.ID]; got != 1_010_000 {
		t.Fatalf("saved %d instead of the full window", got)
	}
	b.called("Restart")
}

func TestQuickOptionalDraft(t *testing.T) {
	b := newBench(t, "en")
	v := llamaFeatures()
	v.Phase = core.PhaseStopped
	b.show(v, 0)
	b.click("Model settings")
	b.none("Adapter")
	b.click("Drafter")
	b.click("MTP")
	if opt := b.lastPrefs().Options[v.Model.ID]; opt.Draft != "mtp" || opt.DraftModel != "" {
		t.Fatalf("llama.cpp draft: %+v", opt)
	}
	b.click("Drafter")
	b.click("Off")
	if _, ok := b.lastPrefs().Options[v.Model.ID]; ok {
		t.Fatal("optional draft not cleared")
	}
}
