// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
)

// harmed has a tile whose record cannot be read. It has no kind, and its form is not found.
type harmed struct {
	studio.API
	removed chan string
}

var harm = studio.TileRow{ID: "harmed", Title: "Old savings", Trouble: &studio.Trouble{
	Kind: studio.Damaged, ID: "harmed", Title: "Old savings", Problem: &kernel.Problem{Code: studio.ProblemDamaged},
}}

func (d harmed) Page(ctx context.Context) (studio.Page, error) {
	out, err := d.API.Page(ctx)
	out.Tiles, out.Troubles = append(out.Tiles, harm), append([]studio.Trouble{*harm.Trouble}, out.Troubles...)
	return out, err
}

func (d harmed) Tiles(ctx context.Context, q studio.TilesQuery) (studio.TileList, error) {
	out, err := d.API.Tiles(ctx, q)
	last := &out.Boards[len(out.Boards)-1]
	last.Tiles = append(last.Tiles, harm)
	return out, err
}

func (d harmed) Tile(ctx context.Context, id string, view studio.View) (studio.Shown, error) {
	if id == harm.ID {
		return studio.Shown{ID: id, Title: harm.Title, Trouble: harm.Trouble}, nil
	}
	return d.API.Tile(ctx, id, view)
}

func (d harmed) RemoveTile(_ context.Context, id string) (kernel.Receipt, error) {
	d.removed <- id
	return kernel.Receipt{}, nil
}

func (d harmed) ShowTiles(ctx context.Context, ids []string, view studio.View) (map[string]studio.Shown, error) {
	return showTilesVia(ctx, d, ids, view)
}

// A tile that cannot be read says so, leads nowhere, and can be deleted.
func TestDamagedTile(t *testing.T) {
	made := harmed{page.Example(), make(chan string, 1)}
	s := open(t, made, "/studio")
	s.WaitFor("what is wrong", has(s, "Old savings cannot be read. The way it was saved is damaged"))
	s.WaitFor("the tile", func() bool {
		tile := s.QueryAll(`[data-tile="harmed"]`)
		return len(tile) == 1 && strings.Contains(tile[0].Text(), "You can only delete it.")
	})
	if len(s.QueryAll(`a[href="/studio?edit=harmed"]`)) > 0 {
		t.Error("a tile without a form leads to one")
	}
	asList(s)
	if strings.Contains(s.Text(), "web.studio.kind") {
		t.Error("the list shows the key of a kind")
	}
	s.Press("button", "Delete Old savings")
	if got := <-made.removed; got != "harmed" {
		t.Errorf("deleted %q", got)
	}
}

// Whoever may only look is not asked to delete it.
func TestDamagedTileViewOnly(t *testing.T) {
	s := open(t, watched{harmed{page.Example(), make(chan string, 1)}}, "/studio")
	s.WaitFor("the tile", func() bool { return len(s.QueryAll(`[data-tile="harmed"]`)) == 1 })
	if has(s, "Old savings cannot be read.")() || hasButton(s, "Delete") {
		t.Error("somebody who may only look is asked to delete a tile")
	}
}
