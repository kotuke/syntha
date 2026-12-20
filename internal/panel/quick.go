package panel

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/kotuke/syntha/internal/core"
	"github.com/kotuke/syntha/internal/engine"
)

// Restarting a server that's fetching a model would cancel that download.
// A foreign server's context is informational only.
func (p *Panel) canChooseModelSettings() bool {
	v := p.view
	if v.Model.ID == "" || len(v.Models) == 0 || p.engineBusy() || v.Download != "" || v.Downloading {
		return false
	}
	return modelCanOpen(v) || v.Phase == core.PhaseLoading
}

// Wait for confirmation before writing anything: Cancel must leave both
// the live configuration and the saved choice untouched.
func (p *Panel) changeModelSetting(apply func()) {
	if p.view.Phase.Served() {
		p.modelChange = apply
		p.openDialog(dlgModelChange)
		return
	}
	apply()
	if p.view.Phase == core.PhaseLoading {
		p.quickOpen = false
		p.act.Restart()
	}
}

func (p *Panel) quickSettings(c *ui.Context, f *frame) {
	if !p.canChooseModelSettings() {
		return
	}
	md, t, m := p.view.Model, f.pal, f.m
	opt := p.pref.Options[md.ID]
	source := len(md.Features.DraftSources) > 0 || opt.DraftModel != ""
	draft := len(md.Features.Drafts) > 0 && !md.Features.Drafts[0].Always
	adapter := len(md.Features.Adapters) > 0 || opt.LoRA != ""
	if !source && !draft && !adapter {
		p.quickOpen = false
		return
	}
	b := btn(c).Key("quick-settings").Size(22, 22).Radius(11).Background(t.chip).TextColor(t.soft).
		Role(ui.RolePopUpButton).Label(m.QuickSettings()).Tooltip(m.QuickSettings()).Expanded(p.quickOpen).
		OnClick(func() {
			p.modelsOpen, p.enginesOpen = false, false
			p.quickOpen = !p.quickOpen
		})
	if b.Hovered() || b.FocusVisible() || p.quickOpen {
		b.Border(1, t.border)
	}
	b.Children(func() { ico(c, "adjustments-horizontal", 2, 15) })
	ui.PopoverBase(c, b, &p.quickOpen, func(pop ui.Element) {
		anchor := b.Bounds()
		x := anchor.X + anchor.W/2
		// Leave room for the shadow near the panel edge. The tip stays
		// centered on the sliders as the context label changes width.
		pop.AttachTo(b, ui.AnchorBottom, ui.AnchorTop).Margin(7, 0, 0, 0).MarginEnd(14)
		pop.Width(228).Padding(8).Radius(12).Background(t.pop).Border(1, t.popBorder).
			TextColor(t.text).FontFeatures("tnum").Shadow(0, 6, 18, 0, t.popShadow).
			DrawOver(func(pt *ui.Painter, r ui.Rect) {
				// MyGo flips the menu above the chip in a short window.
				y, dy := r.Y, float32(-6)
				if r.Y < anchor.Y {
					y, dy = r.Y+r.H, 6
				}
				var tip ui.Path
				tip.MoveTo(x-7, y-dy/4).LineTo(x, y+dy).LineTo(x+7, y-dy/4).Close()
				pt.FillPath(&tip, t.pop)
				pt.StrokePolyline([][2]float32{{x - 6, y}, {x, y + dy}, {x + 6, y}}, 1, t.popBorder)
			})
		switch {
		case source:
			p.quickRow(c, f, "draft-model", m.QuickDraft(), f.sourceChoices(md, opt))
		case draft:
			p.quickRow(c, f, "draft", m.QuickDraft(), f.draftChoices(md, opt))
		}
		if adapter {
			p.quickRow(c, f, "lora", m.QuickAdapter(), f.adapterChoices(md, opt))
		}
	})
}

func (p *Panel) quickRow(c *ui.Context, f *frame, key, label string, list modelChoices) {
	model, t := p.view.Model.ID, f.pal
	sel := list.selected
	full := list.name(sel)
	short := list.short
	if short == "" {
		short = shortChoice(full)
	}
	d := ui.SelectBase(c.Key([4]any{key, p.set.epoch, p.view.EngineID, model}), &sel)
	b := d.Trigger.Height(32).PaddingX(8).Radius(8).Gap(6).Cursor(ui.CursorPointer).
		Label(label).Value(full).Tooltip(full).TextColor(t.text)
	if b.Hovered() || b.FocusVisible() {
		b.Background(t.rowHover)
	}
	b.Children(func() {
		txt(c, label, 12.5).NoWrap().Shrink(0)
		txt(c, short, 12).FontWeight(500).TextColor(t.soft).Grow(1).MinWidth(0).SingleLine().TextAlign(ui.End)
		ico(c, "chevron-down", 2.4, 11).TextColor(t.muted).Shrink(0)
	})
	choiceList(c, f, d, list.selected, list.ids, list.name, 240, true)
	if sel != list.selected {
		set := list.set
		p.changeModelSetting(func() {
			p.setOptions(model, func(o *engine.ModelOptions) { set(o, sel) })
		})
	}
}

// Keep the identifying suffix in the compact row. The menu and tooltip
// always give the full repository name, including any snapshot revision.
func shortChoice(name string) string {
	_, repo, ok := strings.Cut(name, "/")
	if !ok {
		return name
	}
	base, rev, _ := strings.Cut(repo, " @")
	if before, ok := strings.CutSuffix(base, "-LoRA"); ok {
		base = before[strings.LastIndexByte(before, '-')+1:] + "-LoRA"
	}
	if rev != "" {
		base += " @" + rev
	}
	return base
}
