// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type wallOpenerFake struct {
	studio.API
}

func (w wallOpenerFake) OpenWall(ctx context.Context, q studio.TilesQuery) (studio.WallOpen, error) {
	p, err := w.API.Page(ctx)
	if err != nil {
		return studio.WallOpen{}, err
	}
	tiles, err := w.API.Tiles(ctx, q)
	if err != nil {
		return studio.WallOpen{}, err
	}
	return studio.WallOpen{Page: p, Tiles: tiles}, nil
}

func (w wallOpenerFake) OpenWallStart(ctx context.Context, q studio.TilesQuery) (studio.WallStart, error) {
	all, err := w.OpenWall(ctx, q)
	return studio.WallStart{Page: all.Page, Tiles: all.Tiles, Complete: true}, err
}

func TestStudioFiltersDrawerButtonHasLocalizedTileCount(t *testing.T) {
	s := open(t, page.Example(), "/studio?open=filters")
	s.WaitFor("filters drawer done button", func() bool {
		for _, b := range s.QueryAll("button") {
			if strings.Contains(b.Text(), "Show 13 tiles") {
				return true
			}
		}
		return false
	})
}

func TestStudioWallToListKeepsSwitcherMountedWithWallOpener(t *testing.T) {
	s := open(t, wallOpenerFake{API: page.Example()}, "/studio")
	s.WaitFor("the wall", has(s, "On Home"))
	listBtn := s.Find("button", "List")
	s.User.Click(listBtn)
	s.WaitFor("list rows", has(s, "A figure"))
	if !listBtn.Exists() {
		t.Fatal("switching Wall -> List unmounted the List switcher button and dropped focus")
	}
}

// oneAmount shows the budgets of a household with one amount for all everyday spending.
type oneAmount struct{ studio.API }

func (o oneAmount) Tile(context.Context, string, studio.View) (studio.Shown, error) {
	spent, limit := money.New(300_00, "USD"), money.New(400_00, "USD")
	return studio.Shown{ID: "house", Title: "Plans", Kind: studio.Records, Link: studio.Link{Of: studio.Budgets},
		Rows: []studio.Row{{ID: budgeting.EverydayID, Amount: &spent, Of: &limit, Used: 75}}}, nil
}

// The everyday amount has no name of its own, so the page gives it one in the language of the person.
func TestTheEverydayAmountHasAName(t *testing.T) {
	s := webuitest.New(t).Open(t, "/", "/", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Board(ctx, design.BoardOpts{Label: kit.Lit("Tiles"), Tile: page.Tile(oneAmount{page.Example()}, nil),
			Tiles: rx.Const([]design.Placed{{ID: "house", Size: design.TileHalf}})})
	}, page.Copy)
	s.WaitFor("the amount", has(s, "Everyday spending", "75% of $400"))
	if href, _ := s.Find("link", "Everyday spending").Attr("href"); href != "/budgets?open=everyday" {
		t.Errorf("it leads to %q", href)
	}
}
