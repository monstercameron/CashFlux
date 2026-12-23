// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The widgets here fade in what is open from the start. When the part around them is swapped, that can
// start before they are in the page and then never ends, so that the open tab, step or answer takes up
// its room and nobody sees it (monstercameron/GoWebFrameWerks#238). Pages use these functions, which
// leave out the fade, and not those of the package widgets. They go when that is repaired. Notice does
// the same for a message.

// Tabs is widgets.Tabs without its fade. A tab that is chosen while the edge of the window cuts it off
// comes into sight. theme.go does that for the one that is open from the start.
func Tabs(ctx context.Context, o widgets.TabsOpts) h.Node {
	atOnce(&o.Common)
	tabs, chosen := make([]widgets.Tab, len(o.Tabs)), o.OnChange
	places := make(map[string]*h.ElRef, len(o.Tabs))
	for i, tab := range o.Tabs {
		places[tab.ID] = &h.ElRef{}
		tab.Attrs = append(slices.Clone(tab.Attrs), h.Ref(places[tab.ID]))
		tabs[i] = tab
	}
	o.Tabs = tabs
	o.OnChange = func(id string) {
		places[id].ScrollIntoView(h.ScrollOpts{Block: "nearest", Inline: "nearest"})
		if chosen != nil {
			chosen(id)
		}
	}
	return widgets.Tabs(ctx, o)
}

// Stepper is widgets.Stepper without its fade.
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
