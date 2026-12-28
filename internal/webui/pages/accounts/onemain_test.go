// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// A drawer has one main button at most. "Edit" was one on every line of these lists, louder than "Add bank" below.
func TestEditIsAQuietButtonInAList(t *testing.T) {
	app, api := household(t, checking(), savings())
	kerneltest.Seed(t, app.Fixture, kernel.Institutions, domain.Institution{ID: "north", Name: "Northern Bank"}, domain.Institution{ID: "south", Name: "Southern Bank"})
	kerneltest.Seed(t, app.Fixture, kernel.AccountGroups, domain.AccountGroup{ID: "family", Name: "Family", AccountIDs: []string{"savings"}})
	for address, name := range map[string]string{"/accounts?open=banks": "Southern Bank", "/accounts?open=groups": "Family"} {
		s := open(t, app, api, address)
		s.WaitFor("the list", has(s, name, "Edit"))
		if len(s.QueryAll(`[role="dialog"] [data-row] [data-bare="false"]`)) != 0 || len(s.QueryAll(`[role="dialog"] [data-row] [data-bare="true"]`)) == 0 {
			t.Errorf("%s: Edit has a frame or a filling of its own", address)
		}
	}
}
