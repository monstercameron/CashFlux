// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func (n nothing) Tiles(context.Context, studio.TilesQuery) (studio.TileList, error) {
	return studio.TileList{CanEdit: true}, nil
}

func (w watched) Tiles(ctx context.Context, q studio.TilesQuery) (studio.TileList, error) {
	out, err := w.API.Tiles(ctx, q)
	out.CanEdit = false
	return out, err
}

// asList changes to the second way to look at the tiles.
func asList(s *webuitest.Screen) {
	s.Press("button", "List")
	s.WaitFor("the list", func() bool { return len(s.QueryAll("[data-row]")) > 0 })
}

func TestWall(t *testing.T) {
	s := open(t, page.Example(), "/studio")
	s.WaitFor("the boards", func() bool { return has(s, "On Home")() && has(s, "Not shown")() })
	for id, want := range map[string]string{
		"eating-out": "$41.20 for 9 more days", "trip-money": "CHF has no exchange rate.", "where": "Rent is the largest part",
		"large": "16 more are not shown", "broken": "It uses a figure that is gone.", "gone": "What it was about has been deleted.",
		"nothing": "Nothing to show yet.", "orders": "Orders 38", "worth": "from January 2025 to December 2026",
	} {
		s.WaitFor(want+" on "+id, func() bool {
			tile := s.QueryAll(`[data-tile="` + id + `"]`)
			return len(tile) == 1 && strings.Contains(tile[0].Text(), want)
		})
	}
	if strings.Contains(tileOf(t, s, "large").Text(), "Greenfield Market") {
		t.Error("a small picture of a list shows all of it")
	}
	if len(s.QueryAll(`[data-tile="trip-money"] a[href="/studio?edit=trip-money"]`)) != 1 {
		t.Error("the tile does not lead to its form")
	}
	// The whole tile leads to the numbers, so nothing in the picture has to be pressed.
	if strings.Contains(tileOf(t, s, "worth").Text(), "Show the numbers") {
		t.Error("the small picture of a line has a fold of its own")
	}
	// What the household has made comes first, and finished tiles to start from follow.
	s.WaitFor("the finished tiles", has(s, "Start from a finished tile"))
	if text := s.Text(); strings.Index(text, "Start from a finished tile") < strings.Index(text, "On Home") {
		t.Error("the finished tiles stand above the wall")
	}
}

// Tiles are found by name and by kind, and whoever closes one is back at what was found.
func TestFindTiles(t *testing.T) {
	s := open(t, page.Example(), "/studio?q=money")
	s.WaitFor("what was found", func() bool {
		return len(s.QueryAll(`[data-tile="trip-money"]`)) == 1 && len(s.QueryAll("[data-tile]")) == 1
	})
	s = open(t, page.Example(), "/studio?kind=note")
	s.WaitFor("only notes", func() bool {
		return len(s.QueryAll("[data-tile]")) > 0 && len(s.QueryAll(`[data-tile="trip-money"]`)) == 0
	})
	s = open(t, page.Example(), "/studio?q=zzz")
	s.WaitFor("that there is none", has(s, "No tile matches this."))
	if said := s.QueryAll(`p[role="status"]`); len(said) != 1 {
		t.Errorf("a screen reader is told %d times that nothing matches, want once", len(said))
	}
}

// wide has a table of many columns and a list of thousands of transactions.
type wide struct{ studio.API }

func (w wide) Tile(ctx context.Context, id string, view studio.View) (studio.Shown, error) {
	out, err := w.API.Tile(ctx, id, view)
	switch id {
	case "orders":
		out.File.Columns = []string{"Month", "Revenue", "Supplies", "Software", "Net"}
		out.File.Numbers = []bool{false, true, true, true, true}
		out.File.Cells, out.File.Count = nil, 6
		for _, month := range []string{"June", "July", "August", "September"} {
			out.File.Cells = append(out.File.Cells, []string{month, "1", "2", "3", "4"})
		}
	case "large":
		out.More = 3330
	}
	return out, err
}

func (w wide) ShowTiles(ctx context.Context, ids []string, view studio.View) (map[string]studio.Shown, error) {
	return showTilesVia(ctx, w, ids, view)
}

// What a small picture leaves out is counted where everybody sees it.
func TestWallCountsWhatItLeavesOut(t *testing.T) {
	s := open(t, wide{page.Example()}, "/studio")
	s.WaitFor("the wide table", func() bool {
		tile := s.QueryAll(`[data-tile="orders"]`)
		return len(tile) == 1 && strings.Contains(tile[0].Text(), "4 more are not shown.") && !strings.Contains(tile[0].Text(), "August")
	})
	s.WaitFor("a long list", func() bool {
		tile := s.QueryAll(`[data-tile="large"]`)
		return len(tile) == 1 && strings.Contains(tile[0].Text(), "3,33")
	})
}

func TestWallViewOnly(t *testing.T) {
	s := open(t, watched{page.Example()}, "/studio")
	s.WaitFor("a tile", func() bool { return len(s.QueryAll(`[data-tile="trip-money"]`)) == 1 })
	if len(s.QueryAll(`[data-tile] [aria-haspopup="menu"]`)) > 0 {
		t.Error("somebody who may only look can delete a tile")
	}
}
