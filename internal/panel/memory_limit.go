package panel

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/kotuke/syntha/internal/engine"
)

// Never offer all the Mac's memory to the GPU. When RAM is unknown,
// still guard against a typo before passing a size on to the engine.
func (p *Panel) maxMemoryGiB() int {
	if p.memory <= 0 {
		return 1024
	}
	return int(p.memory>>30) - 1
}

func (p *Panel) memoryLimitRow(c *ui.Context, f *frame) {
	v, m := p.view, f.m
	model := v.Model.ID
	cur := p.pref.Options[model].MemoryLimitGiB
	limit := p.maxMemoryGiB()
	opts := []int{0}
	for _, n := range []int{8, 12, 16, 20, 24, 28, 32, 48} {
		if n <= limit {
			opts = append(opts, n)
		}
	}
	if cur > 0 && cur <= limit && !slices.Contains(opts, cur) {
		opts = append(opts, cur)
		slices.Sort(opts)
	}
	name := func(n int) string {
		switch n {
		case 0:
			return m.CtxAuto()
		case sizeOtherOpt:
			return m.CtxOther()
		}
		return m.SizeGiB(n)
	}
	input := &p.set.limitInput
	sel := cur
	if input.open {
		sel = sizeOtherOpt
	}
	dropdown(c, f, [4]any{"memory-limit", p.set.epoch, v.EngineID, model}, m.MemoryLimit(), &sel, append(opts, sizeOtherOpt), name, 200)
	if sel == sizeOtherOpt {
		if !input.edit(c, f, "memory-other", m.MemoryLimitLabel(), m.MemoryLimitBad(limit)) {
			return
		}
		n, err := strconv.Atoi(strings.TrimSpace(input.text))
		if err != nil || n < 1 || n > limit {
			input.bad = true
			return
		}
		sel = n
	}
	*input = sizeInput{}
	if sel != cur {
		p.setOptions(model, func(o *engine.ModelOptions) { o.MemoryLimitGiB = sel })
	}
}

// sizeInput is the field under Other… for both context and GPU memory.
// Escape discards the edit. Only Enter hands it to the caller for validation.
type sizeInput struct {
	open, bad bool
	text      string
}

func (s *sizeInput) edit(c *ui.Context, f *frame, key, label, message string) (submitted bool) {
	s.open = true
	t := f.pal
	rowSep(c, f)
	ui.Row(c).Gap(8).MinHeight(rowHeight).Children(func() {
		txt(c, label, 12.5).Grow(1).MinWidth(0)
		border := t.portBorder
		if s.bad {
			border = t.err
		}
		in := ui.TextInputBase(c.Key(key), &s.text).Width(72).Height(24).Radius(7).Border(1, border).
			Background(t.field).TextColor(t.text).FontSize(12.5).PaddingX(8).TextAlign(ui.End).
			Label(label).AutoFocus()
		if s.bad {
			in.Error(message)
		}
		if in.Changed() {
			s.bad = false
		}
		if in.Shortcut(0, ui.KeyEscape) {
			*s = sizeInput{}
			return
		}
		submitted = in.Submitted()
	})
	if s.bad {
		note(c, f, message).TextColor(t.err).Role(ui.RoleStatus)
	}
	return submitted
}
