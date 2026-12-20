package panel

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/kotuke/syntha/internal/core"
	"github.com/kotuke/syntha/internal/engine"
)

func TestLoadingClock(t *testing.T) {
	b := newBench(t, "ru")
	v := withPhase(core.PhaseLoading)
	v.Downloading, v.Download = true, v.Model.ID
	b.show(v, 2*time.Minute)
	b.want(b.m.PillDownloading())
	v.Downloading = false
	b.show(v, 0)
	b.want("Загрузка · 0 с")
	if n := strings.Count(strings.Join(b.tt.Texts(), "\n"), "Загрузка"); n != 1 {
		t.Fatalf("loading status shown %d times: %q", n, b.tt.Texts())
	}
	b.p.Reset()
	b.clock = b.clock.Add(61250 * time.Millisecond)
	b.tt.Advance(time.Second)
	b.want("Загрузка · 61 с")
	b.clock = b.clock.Add(time.Second)
	b.tt.Advance(time.Second)
	b.want("Загрузка · 62 с")
	b.show(withPhase(core.PhaseReady), 0)
	b.show(v, 0)
	b.want("Загрузка · 0 с")
	b.none(b.m.LoadingText())
}

func TestLoadingStages(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		b := newBench(t, "en")
		b.tt.SetPreferences(ui.Preferences{ReduceMotion: reduce})
		b.show(withPhase(core.PhaseStopped), 0)
		b.settle()
		h := b.p.height
		v := withPhase(core.PhaseLoading)
		v.LastLine = "private engine output"
		b.show(v, 24*time.Second)
		b.settle()
		b.none(v.LastLine)
		for _, step := range []struct {
			stage engine.LoadStage
			want  string
		}{
			{engine.LoadStage{Kind: engine.LoadWeights, Seconds: 2.33}, "Weights loaded in 2.3 s"},
			{engine.LoadStage{Kind: engine.LoadExperts, MiB: 12869}, "Experts in memory · 13.5 GB"},
			{engine.LoadStage{Kind: engine.LoadWarmup, Done: 9, Total: 15}, "Warming up · 9/15"},
			{engine.LoadStage{Kind: engine.LoadTensors}, "Loading model tensors…"},
			{engine.LoadStage{Kind: engine.LoadOffload, Done: 49, Total: 49}, "Layers on GPU · 49/49"},
			{engine.LoadStage{Kind: engine.LoadKV}, "Preparing the KV cache…"},
			{engine.LoadStage{Kind: engine.LoadWarmup}, "Warming up the model…"},
			{engine.LoadStage{Kind: engine.LoadSlots, Total: 4}, "Initializing slots · 4"},
		} {
			v.LoadStage = step.stage
			b.show(v, 0)
			b.want("Loading · 24 s", b.m.ActCancel())
			b.none(v.LastLine, b.m.LoadingText(), step.want)
			if got := stageText(&frame{m: b.m, loc: b.lang}, step.stage); got != step.want {
				t.Errorf("accessible description %q, want %q", got, step.want)
			}
			if b.p.height != h {
				t.Fatalf("height changed from %d to %d at %s", h, b.p.height, step.want)
			}
		}
	}
}

func TestLoadingBurst(t *testing.T) {
	b := newBench(t, "en")
	v := withPhase(core.PhaseLoading)
	b.show(v, time.Second)
	for _, kind := range []engine.LoadStageKind{engine.LoadTensors, engine.LoadKV, engine.LoadWarmup} {
		v.LoadStage = engine.LoadStage{Kind: kind}
		b.show(v, 0)
	}
	b.want("Loading · 1 s")
	b.none(b.m.LoadWarmup(), b.m.LoadKV(), b.m.LoadTensors())
	b.click("Loading · 1 s")
	b.called("Stop")
	b.show(withPhase(core.PhaseReady), 0)
	b.want("Ready")
	b.none("Loading · 1 s", b.m.ActCancel())
}

func TestLoadingButtonFill(t *testing.T) {
	const width = cardInner - 2 // card borders
	const left = (Width - width) / 2
	for _, lang := range []string{"en", "ar"} {
		b := newBench(t, lang)
		b.dark = lang == "ar"
		b.tt.SetDark(b.dark)
		v := withPhase(core.PhaseLoading)
		v.LoadStage = engine.LoadStage{Kind: engine.LoadWarmup, Done: 1, Total: 4}
		b.show(v, 0)
		cancel, ok := b.tt.Find(b.m.ActCancel())
		if !ok {
			t.Fatalf("%s: no cancel button", lang)
		}
		// Sample above and below the labels, on both sides of the fill edge.
		cy := int(cancel.Y + cancel.H/2)
		check := func(edge int) {
			t.Helper()
			img := b.tt.Image()
			for _, y := range []int{cy - 12, cy + 12} {
				for x := left + 16; x < left+width-16; x++ {
					if x >= edge-1 && x <= edge+1 {
						continue // anti-aliased edge
					}
					if lit := dist(pixel(img, x, y), b.palette().chip) > 10; lit != (x < edge) {
						t.Fatalf("%s: filled %v at (%d,%d), want edge at %d", lang, lit, x, y, edge)
					}
				}
			}
		}
		check(left + width/4)
		v.LoadStage.Done = 4
		b.show(v, 0)
		check(left + width)

		// A layer count is not a fraction. Activity continues across ticks.
		v.LoadStage = engine.LoadStage{Kind: engine.LoadOffload, Done: 49, Total: 49}
		b.show(v, 0)
		b.tt.Advance(sweepPeriod / 2)
		check(Width / 2)
	}
}

func TestLoadingKeyboardCancel(t *testing.T) {
	b := newBench(t, "en")
	b.show(withPhase(core.PhaseLoading), time.Second)
	for i := 0; i < 20 && !b.tt.Focused(b.m.ActCancel()); i++ {
		b.tt.Key(0, ui.KeyTab)
	}
	if !b.tt.Focused(b.m.ActCancel()) {
		t.Fatal("cannot tab to Cancel")
	}
	b.tt.Key(0, ui.KeyEnter)
	b.called("Stop")
}
