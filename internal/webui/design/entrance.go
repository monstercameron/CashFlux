// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The widgets here fade in what is open from the start. When the part around them is swapped, that can
// start before they are in the page and then never ends, so that the open tab, step or answer takes up
// its room and nobody sees it (monstercameron/GoWebFrameWerks#238). Pages use these functions, which
// leave out the fade, and not those of the package widgets. They go when that is repaired. Notice does
// the same for a message.

var (
	// The parts below the tabs keep the distance that the parts of a page have.
	tabsStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("gap: var(--fw-space-lg)")) }}
	// A tab has a line of its own under it. The one of the widget cannot move.
	slidingTab = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; --w-on-line: transparent"), css.AttrSel(`[aria-selected="true"]`, css.Decls("--tab-mark: 1")))
	}}
	tabMark = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline: 0; inset-block-end: calc(-1 * var(--fw-border-width-accent)); border-block-end: var(--fw-border-width-accent) solid " + areaInk + "; transform-origin: 0 50%; opacity: var(--tab-mark, 0); pointer-events: none"))
	}}
)

// slideMark lets the line under the open tab slide there from the tab that was open before.
func slideMark(ctx context.Context, open *rx.Signal[string], places, marks map[string]*h.ElRef) {
	m, ok := rx.Use(ctx, motionsKey)
	if !ok {
		return
	}
	last := open.Peek()
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := open.Get(t)
		from, to := places[last], places[now]
		last = now
		if from == nil || to == nil || from == to || !m.moves(to) {
			return
		}
		before, after := from.BoundingRect(), to.BoundingRect()
		newMover(ctx, marks[now]).play(movement{time: changeTime, ease: easeOut, frames: []graphics.Keyframe{
			{"translate": px(before.Left-after.Left) + " 0", "scale": strconv.FormatFloat(before.Width/after.Width, 'f', 3, 64) + " 1"}, {"translate": "0 0", "scale": "1 1"},
		}}, nil)
	})
}

// Tabs is widgets.Tabs without its fade, with a line that slides to the tab that is opened. A tab that is
// chosen while the edge of the window cuts it off comes into sight. theme.go does that for the one that is
// open from the start.
func Tabs(ctx context.Context, o widgets.TabsOpts) h.Node {
	atOnce(&o.Common)
	tabs, chosen := make([]widgets.Tab, len(o.Tabs)), o.OnChange
	places, marks := make(map[string]*h.ElRef, len(o.Tabs)), make(map[string]*h.ElRef, len(o.Tabs))
	slides := o.Variant == widgets.TabLine && !o.Vertical
	o.Tabs = slices.Clone(o.Tabs)
	tabSigns(ctx, o.Tabs)
	for i, tab := range o.Tabs {
		places[tab.ID] = &h.ElRef{}
		tab.Attrs = append(slices.Clone(tab.Attrs), h.Ref(places[tab.ID]))
		if slides {
			marks[tab.ID] = &h.ElRef{}
			tab.Attrs = append(tab.Attrs, slidingTab.Sheet(), h.Span(tabMark.Sheet(), h.Ref(marks[tab.ID]), h.Aria("hidden", "true")))
		}
		tabs[i] = tab
	}
	o.Tabs = tabs
	o.OnChange = func(id string) {
		places[id].ScrollIntoView(h.ScrollOpts{Block: "nearest", Inline: "nearest"})
		if chosen != nil {
			chosen(id)
		}
	}
	if o.Value == nil {
		o.Value = rx.New("")
	}
	o.Attrs = append([]h.Item{tabsStyle.Sheet()}, o.Attrs...)
	node := widgets.Tabs(ctx, o)
	if slides {
		slideMark(ctx, o.Value, places, marks)
	}
	return node
}

// Stepper is widgets.Stepper without its fade. See tickRules for the room below the line that names the step.
func Stepper(ctx context.Context, o widgets.StepperOpts) h.Node {
	atOnce(&o.Common)
	return widgets.Stepper(ctx, o)
}

// Accordion is widgets.Accordion without its movement.
func Accordion(ctx context.Context, o widgets.AccordionOpts) h.Node {
	atOnce(&o.Common)
	return widgets.Accordion(ctx, o)
}

// Banner is widgets.Banner without its fade.
func Banner(ctx context.Context, o widgets.BannerOpts) h.Node {
	atOnce(&o.Common)
	return widgets.Banner(ctx, o)
}

// EditablePanel is widgets.EditablePanel without its fade.
func EditablePanel(ctx context.Context, o widgets.EditablePanelOpts) h.Node {
	atOnce(&o.Common)
	return widgets.EditablePanel(ctx, o)
}

func atOnce(c *kit.Common) {
	if c.Motion.Preset == kit.MotionDefault {
		c.Motion.Preset = kit.MotionNone
	}
}
