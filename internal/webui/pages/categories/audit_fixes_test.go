// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	categoriespage "github.com/monstercameron/CashFlux/internal/webui/pages/categories"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestTwinAlertHasEntityAriaLabel(t *testing.T) {
	f := examples()
	f.page = func(p *categories.Page) {
		p.Twins = []categories.Twin{{ID: "a", IntoID: "b", Name: "Coffee"}}
	}
	s := webuitest.New(t).Open(t, "/categories", "/categories", categoriespage.Page(f), categoriespage.Copy)
	s.WaitFor("twin merge button", func() bool {
		return len(s.QueryAll(`[aria-label="Merge them: Coffee"]`)) == 1
	})
}

func TestUnusedRequiresChoice(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories?open=unused")
	s.WaitFor("what nothing uses", has(s, "No transaction, budget, rule or anything else uses these.", "Pets"))
	for _, box := range s.QueryAll(`input[type="checkbox"]`) {
		if box.Checked() {
			t.Fatal("an unused category started ticked")
		}
	}
	press(s, "Delete")
	s.WaitFor("problem at the list", func() bool {
		return len(s.QueryAll(`[role="dialog"]`)) == 1 && len(s.QueryAll(`[aria-invalid="true"], [role="alert"]`)) > 0
	})
	if got := told(f, &f.removed); len(got) != 0 {
		t.Fatalf("RemoveUnused called with nothing ticked: %v", got)
	}
}
