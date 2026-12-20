package panel

import (
	"testing"
	"time"

	"github.com/kotuke/syntha/internal/core"
	"github.com/kotuke/syntha/internal/format"
)

func (b *bench) hoverEngine() {
	b.t.Helper()
	title, ok := b.tt.Find(headerTitle)
	if !ok {
		b.t.Fatalf("no engine in %q", b.tt.Texts())
	}
	b.tt.Move(title.X+title.W/2, title.Y+title.H/2)
	b.tt.Advance(time.Second)
}

// The engine and buttons stay in one row. Long status details, including
// a foreign server's uptime, remain available on hover in every locale.
func TestCompactHeader(t *testing.T) {
	for _, lang := range languages[1:] {
		t.Run(lang, func(t *testing.T) {
			d := 12*24*time.Hour + 23*time.Hour
			short := format.ShortDuration(lang, d)
			m := format.Messages(lang)
			for _, tc := range []struct {
				phase core.Phase
				tip   string
			}{
				{core.PhaseStopped, m.SubStopped()},
				{core.PhaseLoading, m.LoadingModel()},
				{core.PhaseReady, m.SubReady(short)},
				{core.PhaseGenerating, m.SubGenerating(short)},
				{core.PhaseReleased, m.SubReleased(short)},
				{core.PhaseRestoring, m.SubReady(short)},
				{core.PhaseError, m.SubError(short)},
				{core.PhaseExternal, m.SubExternalShort(short)},
				{core.PhaseStopping, m.SubStopping()},
			} {
				b := newBench(t, lang)
				b.show(withPhase(tc.phase), d)
				b.none(tc.tip)
				title, ok := b.tt.Find(headerTitle)
				quit, found := b.tt.Find(m.Quit())
				if !ok || !found || quit.X < 0 || quit.X+quit.W > Width ||
					title.Y+title.H/2 != quit.Y+quit.H/2 || title.H > 28 {
					t.Errorf("phase %v: engine %+v and quit %+v must share a row", tc.phase, title, quit)
				}
				b.hoverEngine()
				b.want(tc.tip)
			}
		})
	}
}
