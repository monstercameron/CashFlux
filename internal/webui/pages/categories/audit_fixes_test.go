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
