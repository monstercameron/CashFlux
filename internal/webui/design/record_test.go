// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestRecord(t *testing.T) {
	left, bills := rx.New("$38"), rx.New(false)
	copy := i18n.Catalog{Messages: map[string]string{"part.left": "{amount} left.", "part.late": "One bill is late."}}
	s := webuitest.New(t).Open(t, "/part", "/part?month=2026-02", func(ctx context.Context, rc *router.Context) h.Node {
		body := func(text string) func(context.Context) h.Node {
			return func(context.Context) h.Node { return h.P(h.T(text)) }
		}
		return h.Div(h.P(h.ID("address"), h.Text(func(t *rx.Track) string { return rc.Location(t).RawQuery })), design.Record(ctx, design.RecordOpts{
			Answer: func(t *rx.Track) []design.Sentence {
				return []design.Sentence{design.Say("part.left", design.Figure("amount", left.Get(t), design.Plain))}
			},
			Attention: func(t *rx.Track) []design.Attention {
				if !bills.Get(t) {
					return nil
				}
				return []design.Attention{{ID: "late", Tone: design.Bad, Text: design.Say("part.late"), Action: widgets.Action{ID: "pay", Label: kit.Lit("Pay it"), Href: "?open=pay"}}}
			},
			Main:    &widgets.Action{ID: "edit", Label: kit.Lit("Edit"), Href: "?open=edit"},
			Actions: []widgets.Action{{ID: "all", Label: kit.Lit("All transactions"), Href: "/transactions"}},
			Sections: []design.Section{
				{Title: kit.Lit("Note"), Body: body("Blue folder")},
				{Title: kit.Lit("Still to pay"), When: bills.Get, Body: body("Rent")},
			},
		}))
	}, copy)
	s.WaitFor("the answer", func() bool { return strings.Contains(s.Text(), "$38 left.") })
	if strings.Contains(s.Text(), "Still to pay") {
		t.Error("a heading stands over nothing")
	}

	left.Set("$12")
	bills.Set(true)
	s.WaitFor("the new facts", func() bool {
		text := s.Text()
		return strings.Contains(text, "$12 left.") && strings.Contains(text, "Rent") && strings.Contains(text, "One bill is late.")
	})
	s.Press("button", "Pay it")
	s.WaitFor("the address of the bill", func() bool { return address(s) == "month=2026-02&open=pay" })
	s.Press("button", "Edit")
	s.WaitFor("the address of the form", func() bool { return address(s) == "month=2026-02&open=edit" })
	for _, button := range s.QueryAll("button") {
		if strings.TrimSpace(button.Text()) == "Close" {
			t.Error("the record still offers a Close button at the end")
		}
	}
}

// A form begins in its first field. A record with a form at its end begins where it is read.
func TestDrawerStartsInTheFieldOfAFormOnly(t *testing.T) {
	name := func(context.Context) h.Node { return h.Input(h.ID("name"), h.Aria("label", "Name")) }
	for what, c := range map[string]struct {
		body  func(context.Context) h.Node
		start string // empty for the top of what is read
	}{
		"a form": {name, "name"},
		"a form that starts with a choice": {func(ctx context.Context) h.Node {
			return h.Fragment(kit.RadioGroup(ctx, kit.RadioGroupOpts{Common: kit.Common{ID: "which"}, Legend: kit.Lit("Which"), Value: rx.New("year"),
				Options: []kit.Option{{Value: "month", Label: kit.Lit("This month")}, {Value: "year", Label: kit.Lit("This year")}}}), name(ctx))
		}, "which-1"},
		"a record": {func(ctx context.Context) h.Node {
			return design.Record(ctx, design.RecordOpts{Sections: []design.Section{{Title: kit.Lit("Give it to a goal"), Body: name}}})
		}, ""},
	} {
		t.Run(what, func(t *testing.T) {
			s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
				return design.Drawer(ctx, design.DrawerOpts{
					Key: rx.Const("one"), Close: func() {}, Title: func(string) kit.Text { return kit.Lit("November") },
					Body: func(ctx context.Context, _ string, _ func()) h.Node { return c.body(ctx) },
				})
			})
			s.WaitFor("the focus", func() bool { return s.FocusedID() != "" })
			s.Flush()
			if got := s.FocusedID(); got != c.start && (c.start != "" || got == "name") {
				t.Errorf("the focus is on %q, want %q", got, c.start)
			}
		})
	}
}

func TestRecordAttentionWithoutActionRendersNoButton(t *testing.T) {
	copy := i18n.Catalog{Messages: map[string]string{"part.note": "Viewer note."}}
	s := webuitest.New(t).Open(t, "/part", "/part", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Record(ctx, design.RecordOpts{
			Attention: rx.Const([]design.Attention{{ID: "att", Tone: design.Bad, Text: design.Say("part.note")}}),
		})
	}, copy)
	s.WaitFor("attention text", func() bool { return strings.Contains(s.Text(), "Viewer note.") })
	if btns := s.QueryAll("#att button"); len(btns) != 0 {
		t.Fatalf("expected 0 buttons in attention without action label, got %d", len(btns))
	}
}

func TestRecordSingleMoreEntryRendersAsButton(t *testing.T) {
	clicked := false
	s := webuitest.New(t).Open(t, "/part", "/part", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Record(ctx, design.RecordOpts{
			More: []widgets.MenuEntry{{ID: "ask", Label: kit.Lit("Ask the assistant"), OnSelect: func() { clicked = true }}},
		})
	}, i18n.Catalog{})
	s.WaitFor("single action button", func() bool { return strings.Contains(s.Text(), "Ask the assistant") })
	if menus := s.QueryAll(`[aria-haspopup="menu"]`); len(menus) != 0 {
		t.Fatalf("expected no More menu trigger for single entry, got %d", len(menus))
	}
	s.Press("button", "Ask the assistant")
	if !clicked {
		t.Fatal("single promoted More button did not fire OnSelect")
	}
}
