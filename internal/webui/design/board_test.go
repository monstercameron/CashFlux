// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func samePlaces(_, _ []design.Placed) bool { return false }

// Every line of a board is full, whatever the tiles are.
func TestBoardHasNoHoles(t *testing.T) {
	small, half, full := design.TileSmall, design.TileHalf, design.TileFull
	for _, c := range []struct {
		sizes     []design.TileSize
		two, four string
	}{
		{[]design.TileSize{half, half}, "1+1 2+1", "1+2 3+2"},
		{[]design.TileSize{half}, "1+2", "1+4"},
		{[]design.TileSize{half, full, half, half}, "1+2 1+2 1+1 2+1", "1+4 1+4 1+2 3+2"},
		{[]design.TileSize{small, half, half}, "1+1 2+1 1+2", "1+1 2+3 1+4"},
		{[]design.TileSize{small, small, small}, "1+1 2+1 1+2", "1+1 2+1 3+2"},
		{[]design.TileSize{small, full}, "1+2 1+2", "1+4 1+4"},
		{[]design.TileSize{"unknown", half}, "1+2 1+2", "1+4 1+4"},
	} {
		placed := make([]design.Placed, len(c.sizes))
		for i, size := range c.sizes {
			placed[i] = design.Placed{ID: string(rune('a' + i)), Size: size}
		}
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.Board(ctx, design.BoardOpts{Tiles: rx.Const(placed), Tile: func(_ context.Context, id string) design.Tile { return design.Tile{Title: kit.Lit(id)} }})
		})
		var two, four []string
		for _, item := range s.QueryAll("[data-tile]") {
			a, _ := item.CSSVar("--of-2")
			b, _ := item.CSSVar("--of-4")
			short := strings.NewReplacer(" / span ", "+") // the column it starts in and how many it takes
			two, four = append(two, short.Replace(a)), append(four, short.Replace(b))
		}
		if strings.Join(two, " ") != c.two || strings.Join(four, " ") != c.four {
			t.Errorf("%v: got %v and %v, want %s and %s", c.sizes, two, four, c.two, c.four)
		}
	}
}

func TestTileKeepsItsStateWhenItMoves(t *testing.T) {
	a, b := design.Placed{ID: "a", Size: design.TileHalf}, design.Placed{ID: "b", Size: design.TileHalf}
	tiles := rx.NewEqual([]design.Placed{a, b}, samePlaces)
	drawn := map[string]int{}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Board(ctx, design.BoardOpts{Label: kit.Lit("Tiles"), Tiles: tiles.Get, Tile: func(_ context.Context, id string) design.Tile {
			drawn[id]++
			return design.Tile{Title: kit.Lit("Tile " + id), Body: func(context.Context) h.Node { drawn[id]++; return h.Button(h.ID("in-"+id), h.T("body "+id)) }}
		}})
	})
	s.Press("button", "body b")
	a.Size = design.TileFull
	tiles.Set([]design.Placed{b, a})
	s.Flush()
	if text := s.Text(); !strings.HasPrefix(text, "Tile bbody bTile abody a") {
		t.Errorf("the order is %q", text)
	}
	if s.FocusedID() != "in-b" {
		t.Errorf("the focus is on %q", s.FocusedID())
	}
	if drawn["a"] != 2 || drawn["b"] != 2 {
		t.Errorf("tiles were drawn again: %v", drawn)
	}
}

func TestTileFailsAlone(t *testing.T) {
	failure := rx.NewEqual[error](errors.New("disk"), func(a, b error) bool { return a == b })
	broken := true
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Board(ctx, design.BoardOpts{
			Tiles: rx.Const([]design.Placed{{ID: "fails", Size: design.TileHalf}, {ID: "panics", Size: design.TileHalf}, {ID: "works", Size: design.TileHalf}}),
			Tile: func(_ context.Context, id string) design.Tile {
				o := design.Tile{Title: kit.Lit("Tile " + id), Body: func(context.Context) h.Node { return h.T("body of " + id) }}
				switch id {
				case "fails":
					o.Failed, o.Retry = failure.Get, func() { failure.Set(nil) }
				case "panics":
					if broken {
						panic("a mistake in this tile")
					}
				}
				return o
			},
		})
	})
	if text := s.Text(); strings.Count(text, "This tile could not be worked out") != 2 || !strings.Contains(text, "body of works") {
		t.Fatalf("got %q", text)
	}
	broken = false
	for _, retry := range s.QueryAll("button") {
		s.User.Click(retry)
	}
	s.Flush()
	if text := s.Text(); strings.Contains(text, "could not") || !strings.Contains(text, "body of fails") || !strings.Contains(text, "body of panics") {
		t.Errorf("trying again changes nothing: %q", text)
	}
}

func TestTileSaysAndEmpty(t *testing.T) {
	says := rx.New[*design.Sentence](nil)
	empty := rx.New[*widgets.EmptyOpts](nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Board(ctx, design.BoardOpts{Tiles: rx.Const([]design.Placed{{ID: "a"}}), Tile: func(context.Context, string) design.Tile {
			return design.Tile{Title: kit.Lit("Budgets"), Link: &widgets.Action{Label: kit.Lit("All budgets"), Href: "/budgets"}, Says: says.Get, Empty: empty.Get,
				Body: func(context.Context) h.Node { return h.T("rows") }}
		}})
	})
	s.Find("link", "All budgets")
	sentence := overspent("Food")
	says.Set(&sentence)
	s.Flush()
	if !strings.Contains(s.Text(), "Food is over.rows") {
		t.Errorf("got %q", s.Text())
	}
	empty.Set(&widgets.EmptyOpts{Title: kit.Lit("No budgets yet")})
	s.Flush()
	if text := s.Text(); !strings.Contains(text, "No budgets yet") || strings.Contains(text, "rows") {
		t.Errorf("got %q", text)
	}
}

// A press anywhere on a tile that opens goes there, except on what does something itself. Its menu says
// whose it is.
func TestATileOpensAndHasAMenu(t *testing.T) {
	removed, pressed := false, false
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		opened := h.P(h.ID("opened"), h.Text(rx.At(router.From(ctx).Query, "open")))
		return h.Fragment(opened, design.Board(ctx, design.BoardOpts{Tiles: rx.Const([]design.Placed{{ID: "a", Size: design.TileSmall}}), Tile: func(context.Context, string) design.Tile {
			return design.Tile{
				Title: kit.Lit("Savings rate"), Open: "?open=a", Menu: []widgets.MenuEntry{{ID: "remove", Label: kit.Lit("Remove"), OnSelect: func() { removed = true }}},
				Body: func(ctx context.Context) h.Node {
					return h.Div(h.P(h.ID("rate"), h.T("12 percent")), kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Try again"), OnClick: func() { pressed = true }}))
				},
			}
		}}))
	})
	opened := func() string { return s.QueryAll("#opened")[0].Text() }
	if href, _ := s.Find("link", "Savings rate").Attr("href"); !strings.HasSuffix(href, "?open=a") {
		t.Errorf("the tile leads to %q", href)
	}
	s.Press("button", "More for Savings rate")
	s.Press("menuitem", "Remove")
	s.Press("button", "Try again")
	if !removed || !pressed || opened() != "" {
		t.Errorf("removed %t, pressed %t, opened %q", removed, pressed, opened())
	}
	s.User.Click(s.QueryAll("#rate")[0])
	if opened() != "a" {
		t.Error("a press on the body does not open the tile")
	}
}

// Under the title of a board the titles of its tiles are one level lower, and a body that waits for the
// window is drawn when it comes near.
func TestABoardWithATitle(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Board(ctx, design.BoardOpts{
			Title: kit.Lit("On Side hustle"), Count: rx.Const(1), Near: true, Short: true,
			Tiles: rx.Const([]design.Placed{{ID: "a", Size: design.TileHalf, Lines: 4}}),
			Tile: func(context.Context, string) design.Tile {
				return design.Tile{Title: kit.Lit("Savings rate"), Body: func(context.Context) h.Node { return h.P(h.T("12 percent")) }}
			},
		})
	})
	for tag, want := range map[string]string{"h2": "On Side hustle 1", "h3": "Savings rate"} {
		if found := s.QueryAll(tag); len(found) != 1 || found[0].Text() != want {
			t.Errorf("%s is %v, want %q", tag, found, want)
		}
	}
	id, _ := s.QueryAll("h2")[0].Attr("id")
	if named, _ := s.QueryAll("ul")[0].Attr("aria-labelledby"); id == "" || named != id {
		t.Errorf("the list is named by %q, and the title is %q", named, id)
	}
	if body := s.QueryAll("[data-short=true]"); len(body) != 1 || body[0].Text() != "12 percent" {
		t.Errorf("the body is %v", body)
	}
}

func TestEmptyBoard(t *testing.T) {
	added := false
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Board(ctx, design.BoardOpts{Tiles: rx.Const([]design.Placed(nil)), OnAdd: func() { added = true }})
	})
	s.Press("button", "Add tiles")
	if !added || !strings.Contains(s.Text(), "There are no tiles on this page") {
		t.Errorf("added %v, says %q", added, s.Text())
	}
}

func TestBoardRoomReservesWideAndNarrowSpaceWithoutAriaBusy(t *testing.T) {
	s := draw(t, webuitest.New(t), func(context.Context) h.Node {
		return design.BoardRoom(96, 154)
	})
	room := s.QueryAll(`[data-board-room]`)
	if len(room) != 1 {
		t.Fatalf("got %d board rooms, want 1", len(room))
	}
	if got, _ := room[0].CSSVar("--room"); got != "96lh" {
		t.Errorf("--room = %q, want 96lh", got)
	}
	if got, _ := room[0].CSSVar("--room-narrow"); got != "154lh" {
		t.Errorf("--room-narrow = %q, want 154lh", got)
	}
	if got, _ := room[0].Attr("aria-hidden"); got != "true" {
		t.Errorf("aria-hidden = %q, want true", got)
	}
	if got, ok := room[0].Attr("aria-busy"); ok || got != "" {
		t.Errorf("board room must not set aria-busy, got %q", got)
	}
}

// While a tile reads its data its body is as high as it will about be, so that the tiles below it stay.
func TestAWaitingTileKeepsItsRoom(t *testing.T) {
	waiting := rx.New(true)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Board(ctx, design.BoardOpts{
			Label: kit.Lit("Tiles"), Tiles: rx.Const([]design.Placed{{ID: "a", Size: design.TileHalf, Lines: 15}}),
			Tile: func(context.Context, string) design.Tile {
				return design.Tile{Title: kit.Lit("Orders"), Waiting: waiting.Get, Body: func(context.Context) h.Node { return h.P(h.T("12")) }}
			},
		})
	})
	room := func() string { got, _ := s.QueryAll("[data-short]")[0].CSSVar("--waiting-room"); return got }
	if got := room(); got != "15lh" {
		t.Errorf("a waiting tile keeps %q, want 15lh", got)
	}
	waiting.Set(false)
	s.WaitFor("the room given back", func() bool { return room() == "0px" })
}
