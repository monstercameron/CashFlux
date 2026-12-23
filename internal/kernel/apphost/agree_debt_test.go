// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// In the example household two goals pay off a loan each. Home, Goals, Allocate and Debt payoff say the
// same is owed, and a split has one place for the loan and its goal (#734). When the example was not linked,
// Allocate offered Marcus's car loan and the goal to pay it off beside each other.
func TestALoanAndItsGoalAreOneOnEveryPage(t *testing.T) {
	_, host := emptyHost(t)
	if _, err := host.Setup.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The tile shows every goal here, not only the first few.
	home, err := host.Dashboard.Page(t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileGoals: dashboard.Options{Rows: 10}.Settings()}})
	if err != nil {
		t.Fatal(err)
	}
	page, err := host.Goals.Page(t.Context(), goals.View{})
	if err != nil {
		t.Fatal(err)
	}
	amount := money.New(1_000_000_00, "USD")
	plan, err := host.Allocation.Plan(t.Context(), allocation.Ask{Amount: &amount})
	if err != nil {
		t.Fatal(err)
	}
	for goalID, loanID := range map[string]string{"goal-car": "acct-carloan-marcus", "goal-studentloan": "acct-studentloan"} {
		detail, err := host.Debt.Detail(t.Context(), loanID, debt.View{})
		if err != nil || detail.Owed == nil {
			t.Fatalf("%s: %+v, %v", loanID, detail, err)
		}
		owed := *detail.Owed
		var row *goals.Row
		for _, group := range page.Groups {
			for i := range group.Rows {
				if group.Rows[i].ID == goalID {
					row = &group.Rows[i]
				}
			}
		}
		if row == nil || row.Pays == nil || row.Pays.Owed != owed || row.Asks != nil {
			t.Fatalf("%s: Debt payoff has %v owed, Goals %+v", goalID, owed, row)
		}
		if left, err := row.Target.Sub(*row.Have); err != nil || left != owed {
			t.Errorf("%s: %v is left to pay off, and %v is owed", goalID, left, owed)
		}
		if at := slices.IndexFunc(home.Tiles.Goals.Rows, func(g dashboard.GoalRow) bool { return g.ID == goalID }); at < 0 || home.Tiles.Goals.Rows[at].Saved != *row.Have {
			t.Errorf("%s: Home says %+v, Goals %v", goalID, home.Tiles.Goals.Rows, row.Have)
		}
		if slices.ContainsFunc(plan.Places, func(p allocation.Place) bool { return p.RecordID == goalID }) {
			t.Errorf("%s is a place beside its loan", goalID)
		}
		i := slices.IndexFunc(plan.Places, func(p allocation.Place) bool { return p.RecordID == loanID })
		if i < 0 {
			t.Fatalf("%s is no place", loanID)
		}
		if place := plan.Places[i]; *place.Lacks != owed || place.Gets.Amount > owed.Amount || len(place.Goals) != 1 || place.Goals[0].ID != goalID {
			t.Errorf("%s: %v is owed, and Allocate has %+v", loanID, owed, place)
		}
	}
}
