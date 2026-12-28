// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

var copyText = i18n.Catalog{Messages: map[string]string{
	"t.left": "You can spend {amount} until {day}.", "t.title": "Budgets", "t.over": "{name} is over.", "t.move": "Move money",
}}

func draw(t *testing.T, app *webuitest.App, view func(context.Context) h.Node) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/t", "/t", func(ctx context.Context, _ *router.Context) h.Node { return view(ctx) }, copyText)
}

func text(node func(context.Context) h.Node) func(t *testing.T) string {
	return func(t *testing.T) string { return draw(t, webuitest.New(t), node).Text() }
}

// query is a kernel query whose answer a test changes. Pages load on goroutines of their own.
type query[T any] struct {
	mu     sync.Mutex
	answer T
	err    error
}

func (q *query[T]) set(answer T, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.answer, q.err = answer, err
}

func (q *query[T]) run(context.Context) (T, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.answer, q.err
}

func TestAmounts(t *testing.T) {
	for m, want := range map[money.Money]string{
		money.New(120450, "USD"): "$1,204.50", money.New(120400, "USD"): "$1,204", money.New(-1250, "USD"): "\u2212\u2060$12.50",
		money.New(5000, "JPY"): "¥5,000", money.New(0, "USD"): "$0",
	} {
		if got := design.AmountText(m); got != want {
			t.Errorf("%v: got %q, want %q", m, got, want)
		}
	}
	got := text(func(ctx context.Context) h.Node {
		return h.Div(
			design.Amount(ctx, design.AmountOpts{Value: money.New(1000, "USD"), Signed: true}), h.T("|"),
			design.Amount(ctx, design.AmountOpts{Value: money.New(-1000, "USD"), Signed: true}), h.T("|"),
			design.Total(ctx, kernel.Total{Amount: money.New(500, "USD"), Missing: []string{"CHF", "JPY"}}, design.AmountOpts{}))
	})(t)
	if want := "+$10.00|\u2212$10.00|$5.00 without CHF and JPY, because there is no exchange rate"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if full := design.FullAmount(money.New(-43200, "USD")); full != "\u2212\u2060$432.00" {
		t.Errorf("FullAmount(-43200 USD) = %q, want word joiner after minus", full)
	}
}

func TestSentence(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return h.P(design.Say("t.left", design.Figure("amount", "$412", design.Good), design.Word("day", "Friday")).Nodes(ctx))
	})
	if s.Text() != "You can spend $412 until Friday." {
		t.Errorf("got %q", s.Text())
	}
	if strong := s.QueryAll("strong"); len(strong) != 1 || strong[0].Text() != "$412" {
		t.Error("only the figure is bold")
	}
}

// With large letters on a phone a day or a name breaks between its words. An amount stays whole.
func TestOnlyWordsInASentenceBreak(t *testing.T) {
	for text, breaks := range map[string]string{"Mar 22, 2027": "true", "Rewards Credit Card": "true", "$1,412.50": "false", "CHF 1 412": "false", "Food": "false"} {
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return h.P(design.Say("t.over", design.Figure("name", text, design.Plain)).Nodes(ctx))
		})
		if got := s.QueryAll(`strong[data-words="` + breaks + `"]`); len(got) != 1 || got[0].Text() != text {
			t.Errorf("%s: want data-words %s", text, breaks)
		}
	}
}

// A link stands inside its sentence, and the sentence as plain text has its word.
func TestSentenceWithALink(t *testing.T) {
	sentence := design.Say("t.over", design.Link("name", "Food", "/budgets?open=food"))
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return h.Div(h.P(sentence.Nodes(ctx)), h.P(h.T(sentence.String(ctx))))
	})
	if s.Text() != "Food is over.Food is over." {
		t.Errorf("got %q", s.Text())
	}
	if links := s.QueryAll("a"); len(links) != 1 || links[0].Text() != "Food" {
		t.Fatalf("%d links", len(links))
	} else if href, _ := links[0].Attr("href"); href != "/budgets?open=food" {
		t.Errorf("it leads to %q", href)
	}
}

func TestPageOpening(t *testing.T) {
	moved := false
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: kit.Msg("t.title"), Opening: rx.Const(&design.Opening{
			Answer: []design.Sentence{design.Say("t.over", design.Word("name", "Food")), design.Say("t.over", design.Word("name", "Rent"))},
			Attention: []design.Attention{{ID: "food", Tone: design.Bad, Text: design.Say("t.over", design.Word("name", "Food")),
				Action: widgets.Action{ID: "move", Label: kit.Msg("t.move"), OnClick: func() { moved = true }}}},
		})})
	})
	if got := s.QueryAll("[data-answer]")[0].Text(); got != "Food is over. Rent is over." {
		t.Errorf("got %q", got)
	}
	s.Press("button", "Move money")
	if !moved || s.Title() != "Budgets" || len(s.QueryAll("h1")) != 1 {
		t.Errorf("moved %v, title %q", moved, s.Title())
	}
}

// Loading again must not redraw what is on screen: a half-filled form would be lost.
func TestLoadKeepsWhatIsThere(t *testing.T) {
	app := webuitest.New(t)
	var source query[string]
	source.set("first", nil)
	drawn := 0
	var data *design.Data[string]
	s := draw(t, app, func(ctx context.Context) h.Node {
		data = design.Read(ctx, source.run)
		return design.Load(ctx, design.LoadOpts[string]{Data: data, View: func(_ context.Context, v rx.Getter[string]) h.Node {
			drawn++
			return h.P(h.Text(v))
		}})
	})
	says := func(want string) func() bool {
		return func() bool { p := s.QueryAll("p"); return len(p) > 0 && p[0].Text() == want }
	}
	s.WaitFor("the data", says("first"))
	source.set("second", nil)
	data.Reload()
	s.WaitFor("the new data", says("second"))
	source.set("", kernel.ErrBusy)
	data.Reload()
	s.WaitFor("the failure", func() bool { return len(s.QueryAll(`[role="alert"]`)) == 1 })
	source.set("third", nil)
	s.Press("button", "Try again")
	s.WaitFor("the data after trying again", func() bool { return says("third")() && len(s.QueryAll(`[role="alert"]`)) == 0 })
	if drawn != 1 {
		t.Errorf("drawn %d times, want once", drawn)
	}
}

func TestLoadFailsAndRecovers(t *testing.T) {
	var source query[int]
	source.set(0, errors.New("disk"))
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Load(ctx, design.LoadOpts[int]{
			Data:  design.Read(ctx, source.run),
			Empty: func(n int) bool { return n == 0 }, EmptyView: &widgets.EmptyOpts{Title: kit.Lit("Nothing here yet")},
			View: func(context.Context, rx.Getter[int]) h.Node { return h.T("full") },
		})
	})
	s.Find("button", "Try again")
	source.set(0, nil)
	s.Press("button", "Try again")
	s.WaitFor("the empty view", func() bool { return len(s.QueryAll("h3")) == 1 })
}

func TestDay(t *testing.T) {
	today := time.Date(2026, time.April, 8, 0, 0, 0, 0, time.UTC)
	var got []string
	draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		for _, day := range []time.Time{today, today.AddDate(0, 0, 1), today.AddDate(0, 0, -1), today.AddDate(0, 0, 4), today.AddDate(0, 0, -30), today.AddDate(1, 0, 0)} {
			got = append(got, design.Day(ctx, day, today))
		}
		return h.Div()
	})
	want := []string{"today", "tomorrow", "yesterday", "Sunday", "Mar\u00a09", "Apr\u00a08,\u00a02027"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %q, want %q", got[i], want[i])
		}
	}
}

// R6-L6: dates in Day and DayAlone use non-breaking spaces in English and Spanish so they do not
// split across lines.
func TestDayNonBreakingInSpanish(t *testing.T) {
	prev := design.Language()
	design.SetLanguage("es")
	t.Cleanup(func() { design.SetLanguage(prev) })
	today := time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC)
	var said, alone []string
	draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		for _, day := range []time.Time{
			time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC),
			time.Date(2027, time.May, 1, 0, 0, 0, 0, time.UTC),
		} {
			said = append(said, design.Day(ctx, day, today))
			alone = append(alone, design.DayAlone(ctx, day, today))
		}
		return h.Div()
	})
	wantSaid := []string{"el\u00a01\u00a0may", "el\u00a01\u00a0may\u00a02027"}
	wantAlone := []string{"1\u00a0may", "1\u00a0may\u00a02027"}
	for i := range wantSaid {
		if said[i] != wantSaid[i] {
			t.Errorf("Day[%d] = %q, want %q", i, said[i], wantSaid[i])
		}
		if alone[i] != wantAlone[i] {
			t.Errorf("DayAlone[%d] = %q, want %q", i, alone[i], wantAlone[i])
		}
	}
}

func TestADayAfterAVerb(t *testing.T) {
	today := time.Date(2026, time.March, 4, 0, 0, 0, 0, time.UTC) // a Wednesday
	for days, want := range map[int]string{-2: "on Mar 2", -1: "yesterday", 0: "today", 1: "tomorrow", 2: "on Friday"} {
		got := text(func(ctx context.Context) h.Node { return h.T(design.OnDay(ctx, today.AddDate(0, 0, days), today)) })(t)
		if got != want {
			t.Errorf("%d days ahead: got %q, want %q", days, got, want)
		}
	}
}
