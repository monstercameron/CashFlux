// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func open(t *testing.T, area studio.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/studio", address, page.Page(page.Areas{Made: area, Pages: &somePages{}}), page.Copy)
}

// has reports whether the page shows all of these texts.
func has(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		shown := s.Text()
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(shown, text) })
	}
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
		s.WaitFor("the words "+want, has(s, want)) // the tiles come first, their values a moment later
	}
	if s.Title() != "Studio" {
		t.Errorf("title %q", s.Title())
	}
}

// tileOf returns the tile of a board with this id.
func tileOf(t *testing.T, s *webuitest.Screen, id string) *testkit.TestEl {
	t.Helper()
	found := s.QueryAll(`[data-tile="` + id + `"]`)
	if len(found) != 1 {
		t.Fatalf("%d tiles are called %s", len(found), id)
	}
	return found[0]
}

// The second way to look at the tiles is a list. A row whose trouble stands above the list only leads there.
func TestList(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	build := page.Page(page.Areas{Made: page.Example()})
	s := webuitest.New(t).Open(t, "/studio", "/studio", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.WaitFor("the answer", has(s, "You have made 13 tiles."))
	asList(s)
	s.WaitFor("what the tiles show", has(s, "$1,840.50 without CHF")) // the rows come first, their values a moment later
	if len(s.QueryAll("[data-tile]")) > 0 {
		t.Error("the list has the wall below it")
	}
	if !strings.Contains(s.Text(), "$1,840.50 without CHF") {
		t.Error("a sum that is not complete looks like one that is")
	}
	for _, id := range []string{"trip-money", "gone", "broken"} {
		if len(s.QueryAll(`a[href="/studio#need-`+id+`"]`)) != 1 || len(s.QueryAll("#need-"+id)) != 1 {
			t.Errorf("the row of %s does not lead to what is wrong", id)
		}
	}
	if strings.Contains(s.Text(), "It uses a figure that is gone.") {
		t.Error("the list repeats what stands above it")
	}
}

// many has more tiles that do not work than fit above the list.
type many struct{ studio.API }

func (m many) Page(ctx context.Context) (studio.Page, error) {
	out, err := m.API.Page(ctx)
	slices.Reverse(out.Troubles)
	out.Troubles = append([]studio.Trouble{{Kind: studio.GoneFigure, ID: "a", Title: "A", Figure: true}, {Kind: studio.GoneFigure, ID: "b", Title: "B", Figure: true}}, out.Troubles...)
	return out, err
}

func TestMoreTroubleThanFits(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	build := page.Page(page.Areas{Made: many{page.Example()}})
	s := webuitest.New(t).Open(t, "/studio", "/studio", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.WaitFor("the answer", has(s, "You have made 13 tiles."))
	asList(s)
	s.WaitFor("what is wrong with the tiles", has(s, "What it was about has been deleted.")) // as above
	marks := slices.DeleteFunc(s.QueryAll("a[href]"), func(link *testkit.TestEl) bool {
		href, _ := link.Attr("href")
		return !strings.HasPrefix(href, "/studio#need-")
	})
	if len(marks) != 1 {
		t.Errorf("%d rows lead to the lines above the list", len(marks))
	}
	if !strings.Contains(s.Text(), "What it was about has been deleted.") {
		t.Error("a tile that does not work says nowhere why")
	}
}

// showTilesVia calls a wrapper's Tile method for each requested id.
func showTilesVia(ctx context.Context, api studio.API, ids []string, view studio.View) (map[string]studio.Shown, error) {
	out := make(map[string]studio.Shown, len(ids))
	for _, id := range ids {
		one, err := api.Tile(ctx, id, view)
		if err != nil {
			continue
		}
		out[id] = one
	}
	return out, nil
}

// halfBroken cannot read one of the tiles.
type halfBroken struct{ studio.API }

func (b halfBroken) Tile(ctx context.Context, id string, view studio.View) (studio.Shown, error) {
	if id == "house" {
		return studio.Shown{}, errors.New("no such table")
	}
	return b.API.Tile(ctx, id, view)
}

// Other pages put these tiles on their boards.
func TestTileOnABoard(t *testing.T) {
	draw := page.Tile(halfBroken{page.Example()}, nil)
	s := webuitest.New(t).Open(t, "/", "/", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Board(ctx, design.BoardOpts{Label: kit.Lit("Tiles"), Tile: draw, Tiles: rx.Const([]design.Placed{
			{ID: "house", Size: design.TileHalf}, {ID: "trip-money", Size: design.TileSmall}, {ID: "broken", Size: design.TileSmall},
		})})
	}, page.Copy)
	s.WaitFor("a figure", func() bool {
		return strings.Contains(tileOf(t, s, "trip-money").Text(), "$1,840.50 spent so far, without CHF")
	})
	s.WaitFor("what is wrong", func() bool { return strings.Contains(tileOf(t, s, "broken").Text(), "Change in Studio") })
	s.WaitFor("a way to try again", func() bool { return strings.Contains(tileOf(t, s, "house").Text(), "Try again") })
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
	s.WaitFor("what will be here", has(s, "Your tiles will stand here"))
	s.WaitFor("a finished tile with a figure of theirs", has(s, "a day until the end of the month"))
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

// late has a tile that somebody else changes just before it is saved for the first time.
type late struct {
	studio.API
	changed bool
}

func (l *late) EditTile(ctx context.Context, edit studio.Edit) (kernel.Receipt, error) {
	if !l.changed {
		l.changed = true
		theirs := edit
		theirs.Title, theirs.Text = "Packing list for five", "Sun cream"
		if receipt, err := l.API.EditTile(ctx, theirs); err != nil {
			return receipt, err
		}
	}
	return l.API.EditTile(ctx, edit)
}

func TestConflict(t *testing.T) {
	s := open(t, &late{API: page.Example()}, "/studio?edit=note")
	s.Fill("Title", "What to pack")
	s.Press("button", "Save tile")
	s.WaitFor("both versions", has(s, "Packing list for five"))
	if typed := s.Field("Title").Value(); typed != "What to pack" {
		t.Error("what was typed is lost")
	}
	s.Press("button", "Use mine")
	s.WaitFor("the list with it", func() bool { return has(s, "You have made 13 tiles.")() && has(s, "What to pack")() })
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
	s.WaitFor("the unknown name", has(s, "There is no figure called “rent”."))
	s.Fill("Formula", "income - days_left")
	s.WaitFor("the mix", has(s, "An amount and a number can't be added or compared."))
	s.Fill("Formula", "income - spending")
	s.WaitFor("the result", has(s, "Now it is $1,627.62."))
	s.Fill("Formula", "trip_money")
	s.WaitFor("a sum that is not complete", has(s, "Now it is $1,840.50 without CHF."))
	s.Fill("Formula", "income - spending")
	s.WaitFor("the result again", has(s, "Now it is $1,627.62."))
	s.Press("button", "Save figure")
	s.WaitFor("the figure", has(s, "Left over"))
}

func TestTilesShowWhatIsWrong(t *testing.T) {
	for id, want := range map[string]string{
		"gone": "What it was about has been deleted.", "broken": "It uses a figure that is gone.", "nothing": "Nothing to show yet.",
		"trip-money": "spent so far, without CHF", "house": "40% of $120,000", "orders": "Orders 38", "large": "14 more are not shown", "where": "Rent is the largest part",
		"months": "was the highest", "worth": "Up $209,255 from January 2025 to December 2026.", "month": "26.1%",
	} {
		s := open(t, page.Example(), "/studio?edit="+id)
		s.WaitFor(want+" on "+id, has(s, want))
	}
}

type readOnlyStudio struct{ studio.API }

func (r readOnlyStudio) Page(ctx context.Context) (studio.Page, error) {
	out, err := r.API.Page(ctx)
	out.CanEdit = false
	return out, err
}

func (r readOnlyStudio) Tiles(ctx context.Context, q studio.TilesQuery) (studio.TileList, error) {
	out, err := r.API.Tiles(ctx, q)
	out.CanEdit = false
	return out, err
}

func (r readOnlyStudio) Figure(ctx context.Context, name string) (studio.FigureDetails, error) {
	out, err := r.API.Figure(ctx, name)
	out.CanEdit = false
	return out, err
}

func TestViewerBlockedFromDirectDrawerURLs(t *testing.T) {
	viewer := readOnlyStudio{API: page.Example()}
	for _, addr := range []string{"/studio?open=new", "/studio?view=pages&open=new", "/studio?view=figures&open=new"} {
		t.Run(addr, func(t *testing.T) {
			s := open(t, viewer, addr)
			s.WaitFor("view-only message", has(s, "You can look at this page, but not change it."))
			for _, label := range []string{"Save page", "Save figure", "Save tile"} {
				if hasButton(s, label) {
					t.Errorf("viewer on %s sees button %q", addr, label)
				}
			}
		})
	}
}

func TestAlwaysSelectedDropdownsOmitChooseOne(t *testing.T) {
	s := open(t, page.Example(), "/studio?edit=large")
	s.WaitFor("form loaded", has(s, "Save tile"))
	for _, sel := range s.QueryAll("select") {
		if strings.Contains(sel.Text(), "Choose one") {
			id, _ := sel.Attr("id")
			t.Errorf("select %q renders redundant Choose one placeholder", id)
		}
	}
}

func TestWallListSwitchKeepsControlMountedAndUnknownViewClamps(t *testing.T) {
	s := open(t, page.Example(), "/studio")
	s.WaitFor("the answer", has(s, "You have made 13 tiles."))
	listBtn := s.Find("button", "List")
	s.User.Click(listBtn)
	s.WaitFor("list values", has(s, "$1,840.50 without CHF"))
	if !listBtn.Exists() {
		t.Fatal("switching Wall -> List detached the switcher button")
	}
	wallBtn := s.Find("button", "Wall")
	s.User.Click(wallBtn)
	if !wallBtn.Exists() {
		t.Fatal("switching List -> Wall detached the switcher button")
	}
	// Unknown view clamps to tiles instead of showing raw web.studio.answer.can.nope.
	s = open(t, page.Example(), "/studio?view=nope")
	s.WaitFor("tiles answer", has(s, "You have made 13 tiles."))
	if strings.Contains(s.Text(), "web.studio.answer.can.nope") {
		t.Fatal("unknown view rendered raw copy key web.studio.answer.can.nope")
	}
	// Multiple broken attention items get distinct DOM IDs.
	seen := map[string]bool{}
	for _, btn := range s.QueryAll(`[id^="fix-edit-"]`) {
		id, _ := btn.Attr("id")
		if seen[id] {
			t.Errorf("duplicate fix-edit DOM id %q", id)
		}
		seen[id] = true
	}
	if len(seen) < 2 {
		t.Errorf("expected multiple distinct fix-edit-* attention buttons, got %v", seen)
	}
}

// TestOpeningInsideActiveTabPanel pins R7-13-1 and R7-13-2: Studio places its tabs via PageOpts.Tabs
// so switching tabs keeps the tab strip still.
func TestOpeningInsideActiveTabPanel(t *testing.T) {
	s := open(t, page.Example(), "/studio")
	s.WaitFor("tiles answer", has(s, "You have made 13 tiles."))
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)) != 1 || len(s.QueryAll("header[data-opening-head]")) != 0 {
		t.Fatal("expected studio opening answer inside active tabpanel")
	}
}
