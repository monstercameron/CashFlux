// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestOpeningPart(t *testing.T) {
	answer := rx.New[*design.Opening](nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title"), Body: func(ctx context.Context) h.Node { return design.OpeningPart(ctx, answer.Get) }})
	})
	if len(s.QueryAll("[data-answer]")) != 0 {
		t.Error("there is an answer before it is known")
	}
	answer.Set(&design.Opening{Answer: []design.Sentence{overspent("Food")}, Attention: []design.Attention{{ID: "food", Tone: design.Bad, Text: overspent("Food"), Action: widgets.Action{Label: kit.Msg("t.move")}}}})
	s.WaitFor("the answer", func() bool { a := s.QueryAll("[data-answer]"); return len(a) == 1 && a[0].Text() == "Food is over." })
	s.Find("button", "Move money")
}

func TestWritten(t *testing.T) {
	// {day} stands in the text of the person and is not a value of ours.
	sentence := design.Written(design.Word("", "The shop made "), design.Figure("", "$41", design.Good), design.Word("", " by {day}, 100% mine."))
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		expect(t, sentence.String(ctx), "The shop made $41 by {day}, 100% mine.")
		return h.P(sentence.Nodes(ctx))
	})
	expect(t, s.Text(), "The shop made $41 by {day}, 100% mine.")
	if strong := s.QueryAll("strong"); len(strong) != 1 || strong[0].Text() != "$41" {
		t.Error("only the figure is bold")
	}
}

// The order in the page is the order people read and tab in, on every width.
func TestBeside(t *testing.T) {
	text := func(s string) func(context.Context) h.Node {
		return func(context.Context) h.Node { return h.P(h.T(s)) }
	}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Beside(ctx, text("the list"), text("the reasons"))
	})
	if p := s.QueryAll("p"); len(p) != 2 || p[0].Text() != "the list" || p[1].Text() != "the reasons" {
		t.Errorf("got %q", s.Text())
	}
}

// Beside stacks into one column by its own width in rem, so large text at 1280 px does not squeeze
// the main column to a few dozen pixels beside the aside.
func TestBesideStacksByItsOwnWidth(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Beside(ctx, func(context.Context) h.Node { return h.P(h.T("main")) }, func(context.Context) h.Node { return h.P(h.T("aside")) })
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{"container-type:inline-size", "@container(min-width:44rem)"} {
		if !strings.Contains(css, want) {
			t.Errorf("Beside CSS missing %s", want)
		}
	}
}

func TestBesideAsideFirstOrdersByWidth(t *testing.T) {
	text := func(s string) func(context.Context) h.Node {
		return func(context.Context) h.Node { return h.P(h.T(s)) }
	}
	phone := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.BesideAsideFirst(ctx, text("the list"), text("the plan"))
	})
	if strings.Index(phone.Text(), "the plan") > strings.Index(phone.Text(), "the list") {
		t.Errorf("narrow should put aside first, got %q", phone.Text())
	}
	window := observers.NewMocks()
	window.SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", true)
	app := webuitest.New(t)
	wide := app.Open(t, "/t", "/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.BesideAsideFirst(observers.WithMocks(ctx, window), text("the list"), text("the plan"))
	}, copyText)
	if strings.Index(wide.Text(), "the list") > strings.Index(wide.Text(), "the plan") {
		t.Errorf("wide should put main first, got %q", wide.Text())
	}
}

// A page that is still loading does not know its step yet. Opening it must not move the focus.
func TestTheFirstKnownStepLeavesTheFocusAlone(t *testing.T) {
	step := rx.New("")
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title"), Step: step.Get})
	})
	step.Set("one")
	s.Flush()
	if got := focused(s); got != "" {
		t.Errorf("%q took the focus when the page opened", got)
	}
	step.Set("two")
	s.WaitFor("the focus on the title", func() bool { return focused(s) == "Budgets" })
}

func TestStepLeadsToTheAnswer(t *testing.T) {
	step := rx.New("currency")
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title"), Step: step.Get,
			Opening: func(t *rx.Track) *design.Opening {
				if step.Get(t) == "done" {
					return nil
				}
				return &design.Opening{Answer: []design.Sentence{overspent(step.Get(t))}}
			},
			Body: func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Next"), OnClick: func() { step.Set("accounts") }})
			}})
	})
	if got := focused(s); got != "" {
		t.Errorf("%q took the focus before anything happened", got)
	}
	s.Press("button", "Next")
	s.WaitFor("the focus on the answer", func() bool { return focused(s) == "accounts is over." })
	step.Set("done")
	s.WaitFor("the focus on the title", func() bool { return focused(s) == "Budgets" })
}

// The way to everything else stands in the last line of what needs a decision, and nowhere without it.
func TestTheWayToTheRestOfWhatWaits(t *testing.T) {
	more := &widgets.Action{ID: "rest", Label: kit.Msg("t.title"), Href: "/todo"}
	now := rx.New(&design.Opening{Answer: []design.Sentence{overspent("Food")}, More: more})
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node { return design.OpeningPart(ctx, now.Get) })
	if len(s.QueryAll("a")) != 0 {
		t.Error("the link stands without anything to decide")
	}
	now.Set(&design.Opening{Answer: []design.Sentence{overspent("Food")}, More: more, Attention: []design.Attention{{ID: "food", Tone: design.Bad, Text: overspent("Food"), Action: widgets.Action{Label: kit.Msg("t.move")}}}})
	s.WaitFor("the link", func() bool { return len(s.QueryAll("ul a")) == 1 })
	if lines := s.QueryAll("ul li"); len(lines) != 2 || lines[1].Text() != "Budgets" {
		t.Errorf("%d lines", len(lines))
	}
}

// A notice takes its width from its place and never from its text. So its place in the line with the main action has to
// be as wide as there is room, or nobody could read it.
func TestANoticeAtTheStartOfATopicHasRoom(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.TopicLead(ctx, func(*rx.Track) *design.Opening {
			return &design.Opening{Attention: []design.Attention{{ID: "sync", Tone: design.Bad, Text: overspent("Food")}}}
		}, nil, nil)
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	place := regexp.MustCompile(`data-actions=""[^>]*>(?:<!--[^>]*-->)*<div class="([^" ]+)"`).FindStringSubmatch(page.HTML)
	if place == nil {
		t.Fatal(page.HTML)
	}
	if !regexp.MustCompile(`\.` + place[1] + `\{[^}]*flex: ?1 1 auto`).MatchString(page.CSS) {
		t.Error("the notice has no room")
	}
}

func TestTopicLeadOmitsEmptyOpeningSpacerWhenNil(t *testing.T) {
	open := rx.New[*design.Opening](nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		action := widgets.Action{ID: "add-rate", Label: kit.Lit("Add rate"), Variant: kit.Primary}
		return design.TopicLead(ctx, open.Get, &action, nil)
	})
	lead := s.QueryAll("[data-actions]")
	if len(lead) != 1 {
		t.Fatalf("expected 1 [data-actions], got %d", len(lead))
	}
	if kids := s.QueryAll("[data-actions] div"); len(kids) != 0 {
		t.Fatalf("expected no empty opening spacer div when Opening is nil, got %d divs", len(kids))
	}
	open.Set(&design.Opening{Answer: []design.Sentence{overspent("Food")}})
	s.WaitFor("opening div appears when non-nil", func() bool {
		return len(s.QueryAll("[data-actions] [data-answer]")) == 1
	})
}
