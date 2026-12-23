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
