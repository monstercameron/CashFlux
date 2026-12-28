// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A link in what needs a decision leads to what it is about. The button at the end settles it.
func TestAttentionHasItsLinks(t *testing.T) {
	opening := func(spent string) *design.Opening {
		text := design.Written(design.Link("", "Eating in", "/transactions?category=food"), design.Word("", " is at "), design.Figure("", spent, design.Bad), design.Word("", "."))
		return &design.Opening{Attention: []design.Attention{{ID: "food", Tone: design.Bad, Text: text, Action: widgets.Action{Label: kit.Msg("t.move")}}}}
	}
	now := rx.New(opening("$40"))
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node { return design.OpeningPart(ctx, now.Get) })
	links := s.QueryAll("#food a")
	if len(links) != 1 || links[0].Text() != "Eating in" {
		t.Fatalf("%d links in %q", len(links), s.Text())
	}
	href, _ := links[0].Attr("href")
	expect(t, href, "/transactions?category=food")
	expect(t, len(s.QueryAll("#food strong")), 0)
	now.Set(opening("$45"))
	s.WaitFor("the new amount", func() bool { return strings.Contains(s.Text(), "Eating in is at $45.") })
	expect(t, len(s.QueryAll("#food a")), 1)
}

// A button without a name says nothing to a screen reader. What nobody can settle here has none.
func TestAttentionWithoutAnActionHasNoButton(t *testing.T) {
	line := design.Attention{ID: "loan", Tone: design.Watch, Text: design.Written(design.Word("", "The loan has no due day."))}
	now := rx.New(&design.Opening{Attention: []design.Attention{line}})
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node { return design.OpeningPart(ctx, now.Get) })
	expect(t, strings.Contains(s.Text(), "The loan has no due day."), true)
	expect(t, len(s.QueryAll("#loan button")), 0)
	line.Action = widgets.Action{Label: kit.Msg("t.move")}
	now.Set(&design.Opening{Attention: []design.Attention{line}})
	s.WaitFor("the button", func() bool { return len(s.QueryAll("#loan button")) == 1 })
}

func TestOpeningPendingReservesOnlyWhileLoading(t *testing.T) {
	now := rx.New(&design.Opening{Answer: []design.Sentence{design.Written(design.Word("", "Checking…"))}, Pending: true})
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node { return design.OpeningPart(ctx, now.Get) })
	if len(s.QueryAll(`[data-pending="true"]`)) != 1 {
		t.Fatalf("expected data-pending=true while loading")
	}
	now.Set(&design.Opening{Answer: []design.Sentence{design.Written(design.Word("", "Nothing unusual."))}, Pending: false})
	s.WaitFor("pending cleared", func() bool { return len(s.QueryAll(`[data-pending="true"]`)) == 0 })
	if len(s.QueryAll(`[data-pending="false"]`)) != 1 {
		t.Fatalf("expected data-pending=false after answer arrived")
	}
}

func TestOpeningGetterEvaluatesOncePerUpdate(t *testing.T) {
	label := rx.New("First answer")
	var calls atomic.Int32
	get := func(t *rx.Track) *design.Opening {
		calls.Add(1)
		return &design.Opening{
			Answer:    []design.Sentence{design.Written(design.Word("", label.Get(t)))},
			Links:     []widgets.Action{{Label: kit.Lit("Inspect"), Href: "/transactions"}},
			Attention: []design.Attention{{ID: "a1", Tone: design.Watch, Text: design.Written(design.Word("", "Check this")), Action: widgets.Action{Label: kit.Msg("t.move")}}},
			More:      &widgets.Action{Label: kit.Lit("More"), Href: "/todo"},
		}
	}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node { return design.OpeningPart(ctx, get) })
	s.WaitFor("first answer", func() bool { return strings.Contains(s.Text(), "First answer") })
	calls.Store(0)
	label.Set("Second answer")
	s.WaitFor("second answer", func() bool { return strings.Contains(s.Text(), "Second answer") })
	if got := calls.Load(); got != 1 {
		t.Fatalf("Opening getter ran %d times for one update, want 1", got)
	}
}

// On a wide page the filters stand below the answer. A page that knows its answer has smaller text below
// the first sentence keeps room for that too, or the filters would move down when it comes.
func TestPendingOpeningKeepsRoomForItsNotes(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", true)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(observers.WithMocks(ctx, window), design.PageOpts{
			Title: kit.Msg("t.title"), Opening: rx.Const(&design.Opening{Pending: true, Notes: 2}),
		})
	})
	lead := s.QueryAll(`header [data-lead][data-pending="true"]`)
	if len(lead) != 1 {
		t.Fatalf("%d waiting answers in the head, want 1", len(lead))
	}
	if room, _ := lead[0].CSSVar("--notes"); !strings.Contains(room, "2 * var(--fw-text-lg)") {
		t.Errorf("--notes = %q keeps no room for two lines", room)
	}
}

// A page with tabs draws its answer below them, and keeps room for the smaller text there as well.
func TestPendingOpeningBelowTabsKeepsRoomForItsNotes(t *testing.T) {
	for notes, want := range map[int]string{0: "initial", 1: "1 * var(--fw-text-lg)"} {
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.OpeningPart(ctx, rx.Const(&design.Opening{Pending: true, Notes: notes}))
		})
		if room, _ := s.QueryAll(`[data-pending="true"]`)[0].CSSVar("--notes"); !strings.Contains(room, want) {
			t.Errorf("with %d lines, --notes = %q", notes, room)
		}
	}
}

// The first sentence takes three lines on a phone and has no text below it on most pages. More room than
// that would pull everything below it up when the answer comes.
func TestPendingOpeningOnAPhoneIsThreeLinesHigh(t *testing.T) {
	rules := rulesOf(t, func(ctx context.Context) h.Node {
		return design.OpeningPart(ctx, rx.Const(&design.Opening{Pending: true}))
	})
	if got := rules(`<div[^>]*data-pending="true"[^>]*>`, "@media (max-width: 30rem)"); !strings.Contains(got, "min-block-size:calc(3*1.25*") {
		t.Errorf("no room of three lines on a phone: %q", got)
	}
}
