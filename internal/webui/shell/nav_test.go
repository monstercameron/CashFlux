// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// A page without an entry of its own belongs to one that is in the menu and has the look for it.
func TestAPageWithoutAnEntryBelongsToOne(t *testing.T) {
	for path, parent := range parents {
		found := false
		for _, group := range groups {
			for _, entry := range group.items {
				if entry.path == path {
					t.Errorf("%s has an entry of its own", path)
				}
				found = found || entry.id == parent
			}
		}
		if !found || !slices.Contains(design.MenuParents, parent) {
			t.Errorf("%s belongs to %q, which cannot be marked", path, parent)
		}
	}
}

// A page says by its sign and the ink of its area where in the menu it stands, so each entry has both.
func TestEveryEntryHasASignInTheInkOfItsGroup(t *testing.T) {
	for _, group := range groups {
		for _, item := range group.items {
			if got := design.AreaOf(item.path); string(got) != group.id {
				t.Errorf("%s stands under %q and has the ink of %q", item.path, group.id, got)
			}
		}
	}
	for path := range parents {
		if design.AreaOf(path) == "" {
			t.Errorf("%s has no sign", path)
		}
	}
	if design.AreaOf("/p/side-hustle") != design.AreaOwn {
		t.Error("a page somebody made has no sign")
	}
}
