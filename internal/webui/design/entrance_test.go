// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// What is open from the start is there at once, also when the part of the page around it was swapped.
func TestWhatIsOpenIsThereAtOnce(t *testing.T) {
	body := func(context.Context) h.Node { return h.P(h.T("What is inside")) }
	for name, view := range map[string]func(context.Context) h.Node{
		"tabs": func(ctx context.Context) h.Node {
			return design.Tabs(ctx, widgets.TabsOpts{Label: kit.Lit("Views"), Tabs: []widgets.Tab{{ID: "a", Label: kit.Lit("A"), Body: body}, {ID: "b", Label: kit.Lit("B"), Body: body}}})
		},
		"stepper": func(ctx context.Context) h.Node {
			return design.Stepper(ctx, widgets.StepperOpts{Label: kit.Lit("Steps"), Steps: []widgets.Step{{Title: kit.Lit("One"), Body: body}, {Title: kit.Lit("Two"), Body: body}}})
		},
		"accordion": func(ctx context.Context) h.Node {
			return design.Accordion(ctx, widgets.AccordionOpts{Open: []int{0}, Sections: []widgets.Section{{Title: kit.Lit("One"), Body: body}, {Title: kit.Lit("Two"), Body: body}}})
		},
		"panel": func(ctx context.Context) h.Node {
			return design.EditablePanel(ctx, widgets.EditablePanelOpts{Title: kit.Lit("Name"), Summary: body, Editor: body})
		},
		"banner": func(ctx context.Context) h.Node {
			return design.Banner(ctx, widgets.BannerOpts{Text: kit.Lit("What is inside")})
		},
	} {
		t.Run(name, func(t *testing.T) {
			key := rx.New("1")
			s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
				return h.Key(key.Get, func(ctx context.Context, now string) h.Node { return h.Section(h.Data("part", now), view(ctx)) })
			})
			key.Set("2")
			s.WaitFor("the other part", func() bool { return len(s.QueryAll(`[data-part="2"]`)) == 1 })
			if part := s.QueryAll(`[data-part="2"]`)[0]; !strings.Contains(part.Text(), "What is inside") {
				t.Errorf("shows %q", part.Text())
			}
			for _, each := range s.QueryAll(`[data-part="2"] [style]`) {
				if style, _ := each.Attr("style"); strings.Contains(strings.ReplaceAll(style, " ", ""), "opacity:0") {
					t.Errorf("starts unseen: %q", style)
				}
			}
		})
	}
}

// The rules for tabs on a phone hold on to what the widget draws, and a page still hears of a choice.
func TestTabsSayWhatWasChosen(t *testing.T) {
	var chosen []string
	body := func(context.Context) h.Node { return h.P(h.T("What is inside")) }
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Tabs(ctx, widgets.TabsOpts{Label: kit.Lit("Views"), OnChange: func(id string) { chosen = append(chosen, id) },
			Tabs: []widgets.Tab{{ID: "a", Label: kit.Lit("A"), Body: body}, {ID: "b", Label: kit.Lit("B"), Body: body}}})
	})
	const tabs = `[role="tablist"][data-variant="line"] > [role="tab"]`
	s.WaitFor("two tabs", func() bool { return len(s.QueryAll(tabs)) == 2 })
	s.QueryAll(tabs)[1].Click()
	s.WaitFor("the second tab", func() bool { return len(s.QueryAll(tabs+`[aria-selected="true"]`)) == 1 && len(chosen) == 1 })
	if chosen[0] != "b" {
		t.Errorf("chose %v", chosen)
	}
}
