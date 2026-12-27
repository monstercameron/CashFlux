// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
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
