// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
)

// TestAllPagesAskTheSameForTheGoals holds what every goal of the example asks for in March 2026
// against a sum by hand, and Goals, Allocate, Planning and Home against each other.
//
// The months are this one and every later one that begins before the goal's day. Only the house names
// a growth, 5% a year: without it, it would ask for 72,500.00 / 35 = 2,071.43. docs/adr/0002-money.md
// has the sum.
func TestAllPagesAskTheSameForTheGoals(t *testing.T) {
	e := theExample(t)
	byHand := map[string]int64{
		"goal-baby":        76000,  // 3,800.00 in 5 months
		"goal-emergency":   70000,  // 7,700.00 in 11 months
		"goal-house":       190184, // 7,500.00 now and this much in each of 35 months make 80,000.04, a cent less 79,999.68
		"goal-studentloan": 45854,  // the 18,800.00 owed when March began, in 41 months, rounded up
		"goal-car":         63905,  // 26,840.00 in 42 months, rounded up
	}
	// What was owed when March began, and what was paid since, from the entries of the loans.
	paid, march := int64(0), time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	for id, owed := range map[string]int64{"acct-studentloan": 1880000, "acct-carloan-marcus": 2684000} {
		i := slices.IndexFunc(e.Accounts, func(a domain.Account) bool { return a.ID == id })
		began, now := -e.balance(e.Accounts[i], march, nil), -e.balance(e.Accounts[i], e.tomorrow, nil)
		if began != owed {
			t.Errorf("%s: %d was owed when March began, want %d", id, began, owed)
		}
		paid += began - now
	}
	if paid != 32000+62000 {
		t.Errorf("%d was paid on the loans in March, want 320.00 and 620.00", paid)
	}
	page, err := goals.New(e.Kernel).Page(t.Context(), goals.View{})
	if err != nil {
		t.Fatal(err)
	}
	asked, sum := map[string]int64{}, int64(0)
	for _, group := range page.Groups {
		for _, row := range group.Rows {
			if row.Monthly == nil || row.Standing == goals.Paused {
				continue
			}
			asked[row.ID] = row.Monthly.Amount
			sum += row.Monthly.Amount
			if want, ok := byHand[row.ID]; !ok || row.Monthly.Amount != want {
				t.Errorf("Goals: %s asks for %v, and by hand it is %d", row.ID, row.Monthly, want)
			}
		}
	}
	if len(asked) != len(byHand) {
		t.Errorf("Goals: %d goals ask for money, want %d: %v", len(asked), len(byHand), asked)
	}

	plan, err := allocation.New(e.Kernel).Plan(t.Context(), allocation.Ask{})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, place := range plan.Places {
		if want, ok := asked[place.RecordID]; ok && place.Kind == allocation.Goal {
			seen++
			if place.Monthly == nil || place.Monthly.Amount != want {
				t.Errorf("Allocate: %s asks for %v, and Goals says %d", place.RecordID, place.Monthly, want)
			}
		}
	}
	if seen == 0 {
		t.Error("Allocate has none of the goals")
	}

	purchase, err := planning.New(e.Kernel).Purchase(t.Context(), planning.PurchaseTry{})
	if err != nil {
		t.Fatal(err)
	}
	if purchase.Pace == nil || purchase.Pace.Goals == nil || purchase.Pace.Goals.Amount != sum {
		t.Errorf("Planning: the usual month is %+v, and the goals ask for %d", purchase.Pace, sum)
	}

	// Nothing was set aside in March yet, so Home still takes off all of it but what was paid on the loans.
	home, err := dashboard.New(e.Kernel).Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	if home.Spendable.Goals.Amount.Amount != sum-paid {
		t.Errorf("Home takes off %v for goals, and they still ask for %d", home.Spendable.Goals, sum-paid)
	}
	// The house would ask for 2,071.43 without growth, the others for the same.
	if flat := home.Spendable.GoalsFlat; flat == nil || flat.Amount != sum-paid-190184+207143 {
		t.Errorf("Home says %v without growth", flat)
	}
}
