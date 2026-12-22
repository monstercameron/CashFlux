// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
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
