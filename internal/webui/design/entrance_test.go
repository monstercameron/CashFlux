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

// Each tab has a line that can slide. It is drawn and not said, and the name of the tab stays its words.
func TestTheLineUnderATabIsOnlyDrawn(t *testing.T) {
	body := func(context.Context) h.Node { return h.P(h.T("inside")) }
	for variant, want := range map[widgets.TabVariant]int{widgets.TabLine: 2, widgets.TabPill: 0} {
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.Tabs(ctx, widgets.TabsOpts{Label: kit.Lit("Views"), Variant: variant, Tabs: []widgets.Tab{{ID: "a", Label: kit.Lit("A"), Body: body}, {ID: "b", Label: kit.Lit("B"), Body: body}}})
		})
		if got := len(s.QueryAll(`[role="tab"] > span[aria-hidden="true"]`)); got != want {
			t.Errorf("tabs %q have %d lines, want %d", variant, got, want)
		}
		s.Press("tab", "B")
		if on, _ := s.QueryAll(`[role="tab"]`)[1].Attr("aria-selected"); on != "true" {
			t.Errorf("tabs %q: the second is not open after a press", variant)
		}
	}
}

// The main action of a topic stands beside its answer, and at the end of the title's line without one.
func TestTheLeadOfATopic(t *testing.T) {
	says := func(o *design.Opening) rx.Getter[*design.Opening] { return rx.Const(o) }
	action := &widgets.Action{ID: "add", Label: kit.Lit("Add rate")}
	for name, c := range map[string]struct {
		get   rx.Getter[*design.Opening]
		alone string
	}{
		"no answer":         {nil, "true"},
		"an answer to come": {says(nil), "true"},
		"an answer":         {says(&design.Opening{Answer: []design.Sentence{design.Say("t.title")}}), "false"},
	} {
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node { return design.TopicLead(ctx, c.get, action, nil) })
		if got, _ := s.QueryAll("[data-alone]")[0].Attr("data-alone"); got != c.alone {
			t.Errorf("%s: the action stands alone %q, want %q", name, got, c.alone)
		}
	}
}
