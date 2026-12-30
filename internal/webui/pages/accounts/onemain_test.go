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

// One suggestion to move money is the main thing in the drawer. Of several none is.
func TestSeveralMovesHaveNoMainButton(t *testing.T) {
	cash := savings()
	cash.ID, cash.Name = "cash", "Cash box"
	looks := map[int]string{}
	for _, count := range []int{1, 2} {
		app, api := household(t, checking(), savings(), cash)
		for _, from := range []string{"checking", "savings"}[:count] {
			kerneltest.Seed(t, app.Fixture, kernel.SweepRules, domain.SweepRule{ID: from, SourceAccountID: from, DestAccountID: "cash", KeepMinor: 1_000_00, Cadence: domain.SweepMonthly, Enabled: true})
		}
		s := open(t, app, api, "/accounts?open=spare")
		s.WaitFor("the suggestions", func() bool { return len(s.QueryAll(`[role="dialog"] [data-control="action-move"]`)) == count })
		looks[count], _ = s.QueryAll(`[role="dialog"] [data-control="action-move"]`)[0].Attr("class")
	}
	if looks[1] == looks[2] {
		t.Error("with two suggestions both have the look of the main button")
	}
}
