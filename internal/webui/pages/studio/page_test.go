// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func open(t *testing.T, area studio.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/studio", address, page.Page(area), page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func invalid(s *webuitest.Screen) func() bool {
	return func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 }
}

// hasButton looks for a button that may not be there.
func hasButton(s *webuitest.Screen, name string) bool {
	return slices.ContainsFunc(s.QueryAll("button"), func(b *testkit.TestEl) bool { return strings.TrimSpace(b.Text()) == name })
}

// fillLine fills a field of the first figure of a tile. Its id has dots in it.
func fillLine(s *webuitest.Screen, part, text string) {
	var field *testkit.TestEl
	s.WaitFor("the field "+part, func() bool {
		for _, input := range s.QueryAll("input") {
			if id, _ := input.Attr("id"); strings.HasSuffix(id, "lines.0."+part) {
				field = input
			}
		}
		return field != nil
	})
	s.User.Clear(field)
	s.User.Type(field, text)
}

func TestAnswerAndTiles(t *testing.T) {
	s := open(t, page.Example(), "/studio")
	s.WaitFor("the answer", has(s, "You have made 13 tiles."))
	s.WaitFor("a tile and its places", has(s, "On Home"))
	for _, want := range []string{"needs an exchange rate for CHF", "is about something that was deleted", "uses a figure that is gone", "Not shown", "$41.20"} {
		if !strings.Contains(s.Text(), want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if s.Title() != "Studio" {
		t.Errorf("title %q", s.Title())
	}
}

// nothing has no tiles and no figures of its own.
type nothing struct {
	studio.API
	canEdit bool
}

func (n nothing) Page(context.Context) (studio.Page, error) {
	return studio.Page{CanEdit: n.canEdit}, nil
}

func TestEmpty(t *testing.T) {
	s := open(t, nothing{page.Example(), true}, "/studio")
	s.WaitFor("the invitation", has(s, "Show what matters to you"))
	s.Press("button", "Add tile")
	s.WaitFor("what to start with", has(s, "Ready to use"))
}

// watched may look at everything and change nothing.
type watched struct{ studio.API }

func (w watched) Page(ctx context.Context) (studio.Page, error) {
	out, err := w.API.Page(ctx)
	out.CanEdit = false
	return out, err
}

func (w watched) Form(ctx context.Context, seed studio.Seed) (studio.Form, error) {
	out, err := w.API.Form(ctx, seed)
	out.CanEdit = false
	return out, err
}

func TestViewOnly(t *testing.T) {
	s := open(t, watched{page.Example()}, "/studio")
	s.WaitFor("the answer", has(s, "You have made 13 tiles."))
	if hasButton(s, "Add tile") {
		t.Error("somebody who may only look can add a tile")
	}
	s = open(t, watched{page.Example()}, "/studio?edit=eating-out")
	s.WaitFor("the tile", has(s, "for 9 more days"))
	if hasButton(s, "Save tile") {
		t.Error("somebody who may only look has the form of a tile")
	}
}

func TestAddTile(t *testing.T) {
	s := open(t, page.Example(), "/studio?edit=new&from=figure&figure=income")
	s.Fill("Title", "")
	s.Press("button", "Save tile")
	s.WaitFor("the missing title", invalid(s))
	s.Fill("Title", "Pay")
	s.WaitFor("the preview", has(s, "$6,240"))
	s.Press("button", "Save tile")
	s.WaitFor("the tile", has(s, "You have made 14 tiles."))
}

func TestPreviewFollows(t *testing.T) {
	s := open(t, page.Example(), "/studio?edit=eating-out")
	s.WaitFor("the figure", has(s, "for 9 more days"))
	fillLine(s, "below", "left for {{days_left}} days")
	s.WaitFor("the new line", has(s, "left for 9 days"))
	s.Press("button", "Save tile") // leaving without it asks first
	s.WaitFor("the list", has(s, "You have made 13 tiles."))
}

func TestRemoveTile(t *testing.T) {
	s := open(t, page.Example(), "/studio?edit=nothing")
	s.Press("button", "Delete tile")
	s.WaitFor("the list without it", has(s, "You have made 12 tiles."))
}

func TestGone(t *testing.T) {
	for _, address := range []string{"/studio?edit=nobody", "/studio?view=figures&open=nobody"} {
		s := open(t, page.Example(), address)
		s.WaitFor("a way on from "+address, has(s, "This no longer exists"))
	}
}

// late has a tile that somebody else saved in the meantime.
type late struct{ studio.API }

func (late) EditTile(context.Context, studio.Edit) (kernel.Receipt, error) {
	return kernel.Receipt{}, kernel.ErrConflict
}

func TestConflict(t *testing.T) {
	s := open(t, late{page.Example()}, "/studio?edit=note")
	s.Fill("Title", "What to pack")
	s.Press("button", "Save tile")
	s.WaitFor("the reason", has(s, "Someone changed this while you were editing."))
	if typed := s.Field("Title").Value(); typed != "What to pack" {
		t.Error("what was typed is lost")
	}
}

func TestFigures(t *testing.T) {
	s := open(t, page.Example(), "/studio?view=figures")
	s.WaitFor("the household's own", has(s, "Eating out, each day"))
	s = open(t, page.Example(), "/studio?view=figures&q=groceries")
	s.WaitFor("only what was asked for", has(s, "Left in Groceries"))
	if strings.Contains(s.Text(), "Eating out, each day") {
		t.Error("the search leaves a figure that was not asked for")
	}
}

func TestFigure(t *testing.T) {
	s := open(t, page.Example(), "/studio?view=figures&open=eating_out_daily")
	s.WaitFor("how it is worked out", has(s, "Days left in the month"))
	s = open(t, page.Example(), "/studio?view=figures&open=trip_money")
	s.WaitFor("what is missing", has(s, "Without CHF"))
	s.WaitFor("the tile that uses it", has(s, "Trip money"))
}

func TestAddFigure(t *testing.T) {
	s := open(t, page.Example(), "/studio?view=figures&open=new")
	s.Fill("Name", "Left over")
	s.Fill("Formula", "income - rent")
	s.WaitFor("the unknown name", has(s, "No figure is called rent."))
	s.Fill("Formula", "income - days_left")
	s.WaitFor("the mix", has(s, "An amount and a number cannot be added or compared."))
	s.Fill("Formula", "income - spending")
	s.WaitFor("the result", has(s, "Now it is $1,627.62."))
	s.Press("button", "Save figure")
	s.WaitFor("the figure", has(s, "Left over"))
}

func TestTilesShowWhatIsWrong(t *testing.T) {
	for id, want := range map[string]string{
		"gone": "What it was about has been deleted.", "broken": "It uses a figure that is gone.", "nothing": "Nothing to show yet.",
		"trip-money": "Without CHF", "house": "40% of $120,000", "orders": "Orders 38", "large": "14 more are not shown", "where": "Rent is the largest part",
		"months": "was the highest", "worth": "Up $214,500", "month": "26.1%",
	} {
		s := open(t, page.Example(), "/studio?edit="+id)
		s.WaitFor(want+" on "+id, has(s, want))
	}
}
