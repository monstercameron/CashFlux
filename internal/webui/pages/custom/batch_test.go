// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package custom_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/custom"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestCustomTilesBatchesAllPlacedIDsOnce(t *testing.T) {
	var batchCalls atomic.Int32
	var seenIDs atomic.Value
	var singleCalls atomic.Int32

	cmds := page.Commands{
		CustomTile: func(_ context.Context, id string) design.Tile {
			singleCalls.Add(1)
			return design.Tile{Title: kit.Lit("Single " + id)}
		},
		CustomTiles: func(_ context.Context, ids rx.Getter[[]string]) func(context.Context, string) design.Tile {
			batchCalls.Add(1)
			seenIDs.Store(strings.Join(ids(rx.Untracked()), ","))
			return func(_ context.Context, id string) design.Tile {
				return design.Tile{Title: kit.Lit("Batched " + id)}
			}
		},
	}

	s := webuitest.New(t).Open(t, "/p/{slug}", "/p/side-hustle", page.New(page.Example(), cmds), page.Copy)
	s.WaitFor("the batched tile", has(s, "Batched note"))

	if got := singleCalls.Load(); got != 0 {
		t.Fatalf("CustomTile called %d times when CustomTiles was provided, want 0", got)
	}
	if got := batchCalls.Load(); got == 0 {
		t.Fatal("CustomTiles was not called")
	}
	if got, _ := seenIDs.Load().(string); got != "kept,share,orders,business,months,note" {
		t.Fatalf("CustomTiles ids = %q, want %q", got, "kept,share,orders,business,months,note")
	}
}

// A tile is called by its name while its figures are still being read, and keeps room for them.
func TestWaitingTilesHaveTheirNames(t *testing.T) {
	waiting := rx.New(true)
	cmds := page.Commands{CustomTiles: func(context.Context, rx.Getter[[]string]) func(context.Context, string) design.Tile {
		return func(context.Context, string) design.Tile {
			return design.Tile{Title: kit.Lit("Untitled tile"), Waiting: waiting.Get, Body: func(context.Context) h.Node { return h.P(h.T("figures")) }}
		}
	}}
	s := webuitest.New(t).Open(t, "/p/{slug}", "/p/side-hustle", page.New(page.Example(), cmds), page.Copy)
	s.WaitFor("the board", func() bool { return len(s.QueryAll("[data-tile]")) == 6 })
	if strings.Contains(s.Text(), "Untitled tile") {
		t.Errorf("a waiting tile is called untitled: %s", s.Text())
	}
	for _, body := range s.QueryAll("[data-short]") {
		if room, _ := body.CSSVar("--waiting-room"); room != "2lh" && room != "15lh" {
			t.Errorf("a waiting tile keeps %q", room)
		}
	}
}
