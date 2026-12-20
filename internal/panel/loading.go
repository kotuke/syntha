package panel

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/kotuke/syntha/internal/engine"
	"github.com/kotuke/syntha/internal/format"
)

// Stage details are for the progress indicator's accessible description.
func stageText(f *frame, s engine.LoadStage) string {
	m := f.m
	count := func() string { return strconv.Itoa(s.Done) + "/" + strconv.Itoa(s.Total) }
	switch s.Kind {
	case engine.LoadWeights:
		return m.LoadWeights(m.SecondsShort(s.Seconds))
	case engine.LoadExperts:
		return m.LoadExperts(format.GB(f.loc, int64(s.MiB)<<20))
	case engine.LoadWarmup:
		if s.Total > 0 {
			return m.LoadWarmupSteps(count())
		}
		return m.LoadWarmup()
	case engine.LoadTensors:
		return m.LoadTensors()
	case engine.LoadOffload:
		return m.LoadOffload(count())
	case engine.LoadKV:
		return m.LoadKV()
	case engine.LoadSlots:
		return m.LoadSlots(strconv.Itoa(s.Total))
	default:
		return m.LoadingText()
	}
}

func (p *Panel) loadingButton(c *ui.Context, f *frame, s *mainState) {
	t, still, start := f.pal, f.still, p.sweepAt
	stage := p.view.LoadStage
	// Only warm-up steps measure progress. GPU layer counts describe placement.
	known := stage.Kind == engine.LoadWarmup && stage.Total > 0
	done := min(max(stage.Done, 0), stage.Total)
	row := ui.Row(c).Height(32).Radius(16).Background(t.chip).PaddingX(15).Gap(7)
	row.Draw(func(pt *ui.Painter, r ui.Rect) {
		fraction, ink := float32(0.5), t.warnBtn
		if known {
			fraction = float32(done) / float32(stage.Total)
		} else if !still {
			// Sweep left to right, fading at the end before the next pass.
			phase := float32(pt.Now().Sub(start)%sweepPeriod) / float32(sweepPeriod)
			fraction = ui.EaseInOut(phase)
			ink = ink.Alpha(min(1, 5*(1-phase)))
			pt.AnimationFrame()
		}
		pt.Clip(r, r.H/2, func() {
			r.W *= fraction
			pt.Fill(r, ink, 0)
		})
	})
	row.Children(func() {
		loadingSpinner(c, f)
		progress := txt(c, s.status, 12.5).FontWeight(600).TextColor(t.text).SingleLine().Grow(1).MinWidth(0).
			Role(ui.RoleProgress).Description(stageText(f, stage))
		if known {
			progress.Range(0, float64(stage.Total), float64(done))
		}
		txt(c, s.act, 12.5).FontWeight(500).TextColor(t.muted).NoWrap().Shrink(0).Role(ui.RoleNone)
		// A button is a leaf in the accessibility tree. Keep progress
		// alongside it while the whole row remains a single click target.
		btn(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(16).Label(s.act).OnClick(p.act.Stop)
	})
}

func loadingSpinner(c *ui.Context, f *frame) {
	t, still := f.pal, f.still
	var ring ui.Path
	ui.Box(c).Size(13, 13).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
		x, y := r.X+r.W/2, r.Y+r.H/2
		ring.Reset().Circle(x, y, r.W*6/16)
		pt.StrokePath(&ring, r.W*2/16, t.warnBtn)
		turn := float32(0)
		if !still {
			turn = float32(pt.Now().UnixMilli()%1000) * 360 / 1000
			pt.AnimationFrame()
		}
		pt.Transform(ui.Rotation(turn), x, y, func() {
			pt.StrokePath(ring.Trim(0.75, 1), r.W*2/16, t.warn)
		})
	})
}
