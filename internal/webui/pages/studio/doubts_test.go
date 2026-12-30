// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
)

// unsure has a list of an earlier version: its order no longer exists, and its condition cannot be read.
type unsure struct{ studio.API }

var unsureOf = []studio.Doubt{{About: studio.DoubtOrder, Was: "-percent"}, {About: studio.DoubtCondition}}

func (u unsure) Page(ctx context.Context) (studio.Page, error) {
	out, err := u.API.Page(ctx)
	mark(out.Tiles)
	return out, err
}

func (u unsure) Tiles(ctx context.Context, q studio.TilesQuery) (studio.TileList, error) {
	out, err := u.API.Tiles(ctx, q)
	for _, board := range out.Boards {
		mark(board.Tiles)
	}
	return out, err
}

func (u unsure) Tile(ctx context.Context, id string, view studio.View) (studio.Shown, error) {
	out, err := u.API.Tile(ctx, id, view)
	if id == "large" {
		out.Doubts = unsureOf
	}
	return out, err
}

func (u unsure) ShowTiles(ctx context.Context, ids []string, view studio.View) (map[string]studio.Shown, error) {
	return showTilesVia(ctx, u, ids, view)
}

func mark(tiles []studio.TileRow) {
	for i := range tiles {
		if tiles[i].ID == "large" {
			tiles[i].Doubts = unsureOf
		}
	}
}

// A tile that shows something else than it did in an earlier version says so on the wall and in the
// list, and only that one does.
func TestDoubtsAreSaid(t *testing.T) {
	const said = "This tile is from an earlier version"
	s := open(t, unsure{page.Example()}, "/studio")
	s.WaitFor("the note on the wall", func() bool {
		tile := s.QueryAll(`[data-tile="large"]`)
		return len(tile) == 1 && strings.Contains(tile[0].Text(), said)
	})
	if got := strings.Count(s.Text(), said); got != 1 {
		t.Errorf("%d tiles say it", got)
	}
	asList(s)
	s.WaitFor("the note in the list", has(s, "From an earlier version, check it"))
}

// The form says what the tile asked for and what it shows instead. Saving it as it is settles that.
func TestSavingSettlesDoubts(t *testing.T) {
	made := keeping{unsure{page.Example()}, make(chan studio.Draft, 1)}
	s := open(t, made, "/studio?edit=large")
	s.WaitFor("the order", has(s, "It was ordered by “percent”, from the greatest."))
	s.WaitFor("the condition", has(s, "One of its conditions cannot be read"))
	s.WaitFor("what to do", has(s, "or save the tile as it is"))
	s.Press("button", "Save tile")
	s.WaitFor("the wall", has(s, "You have made 13 tiles."))
	if draft := <-made.saved; draft.ID != "large" {
		t.Errorf("saved %+v", draft)
	}
	s = open(t, unsure{page.Example()}, "/studio?edit=month")
	s.WaitFor("the form", func() bool { return hasButton(s, "Save tile") })
	if has(s, "cannot be read")() {
		t.Error("a tile that is certain has a note")
	}
}

// lookedAt is Studio for somebody who may only look.
type lookedAt struct{ studio.API }

func (l lookedAt) Page(ctx context.Context) (studio.Page, error) {
	out, err := l.API.Page(ctx)
	out.CanEdit = false
	return out, err
}

func (l lookedAt) ShowTiles(ctx context.Context, ids []string, view studio.View) (map[string]studio.Shown, error) {
	return showTilesVia(ctx, l, ids, view)
}

// Only somebody who may change the settings can add the rate that a tile waits for.
func TestAViewerIsNotSentToAddARate(t *testing.T) {
	for name, on := range map[string]struct {
		area    studio.API
		offered bool
	}{"owner": {page.Example(), true}, "viewer": {lookedAt{page.Example()}, false}} {
		s := open(t, on.area, "/studio")
		s.WaitFor("what is missing", has(s, "needs an exchange rate"))
		if got := len(s.QueryAll(`a[href="/settings?view=currencies"]`)) > 0; got != on.offered {
			t.Errorf("%s: a link to the rates: %t, want %t", name, got, on.offered)
		}
	}
}

// twinned shows a tile about one of two goals with one name, and about one of two budgets of which nobody knows when it was
// added.
type twinned struct{ studio.API }

func (u twinned) Preview(ctx context.Context, draft studio.Draft, view studio.View) (studio.Shown, error) {
	out, err := u.API.Preview(ctx, draft, view)
	out.Twins = []studio.Twin{{Name: "Trip", Made: time.Date(2020, 3, 4, 0, 0, 0, 0, time.UTC)}, {Name: "Food"}}
	return out, err
}

// A tile about one of two records with one name says which one.
func TestATileSaysWhichOfTwoItIsAbout(t *testing.T) {
	const said = "There is more than one “Trip”. This tile is about the one that was added "
	s := open(t, twinned{page.Example()}, "/studio?edit=large")
	s.WaitFor("the note in the form", has(s, said))
	text := s.Text()
	_, after, _ := strings.Cut(text, said)
	if !strings.Contains(after[:min(len(after), 40)], "2020") || !strings.Contains(text, "There is more than one “Food”. This tile is about only one of them.") {
		t.Errorf("the page says %q", text)
	}
}
