// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"testing"

	kernelstudio "github.com/monstercameron/CashFlux/internal/kernel/studio"
)

type askedTile struct {
	kernelstudio.API
	view kernelstudio.View
}

func (a *askedTile) Tile(_ context.Context, _ string, view kernelstudio.View) (kernelstudio.Shown, error) {
	a.view = view
	return kernelstudio.Shown{}, nil
}

// The member chosen on Home counts in the tiles from Studio.
func TestTilesOnHomeAreOfTheMember(t *testing.T) {
	area := &askedTile{}
	for _, member := range []string{"", "ana"} {
		if _, err := (ofMember{area, member}).Tile(t.Context(), "us:worth", kernelstudio.View{}); err != nil || area.view.MemberID != member {
			t.Errorf("asked for %q, not %q (%v)", area.view.MemberID, member, err)
		}
	}
}
