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
		"goal-studentloan": 50172,  // the 18,800.00 owed when March began at 5.5% APR, in 41 months, exact LeastDebt
		"goal-car":         72288,  // 26,840.00 at 7.4% APR in 42 months, exact LeastDebt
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
	// What the bills of the two loans bring each month, 620.00 and 320.00, is not asked for again (#780).
	bills := map[string]int64{"goal-studentloan": 32000, "goal-car": 62000}
	asked, sum, own := map[string]int64{}, int64(0), int64(0)
	for _, group := range page.Groups {
		for _, row := range group.Rows {
			if row.Monthly == nil || row.Standing == goals.Paused {
				continue
			}
			asked[row.ID] = row.Monthly.Amount
			sum += row.Monthly.Amount
			own += row.Monthly.Amount - bills[row.ID]
			if (row.Bills != nil) != (bills[row.ID] > 0) || row.Bills != nil && row.Bills.Amount != bills[row.ID] {
				t.Errorf("Goals: bills bring %v to %s, want %d", row.Bills, row.ID, bills[row.ID])
			}
			if want, ok := byHand[row.ID]; !ok || row.Monthly.Amount != want {
				t.Errorf("Goals: %s asks for %v, and by hand it is %d", row.ID, row.Monthly, want)
			}
		}
	}
	if own != 364644 {
		t.Errorf("Goals: %d has to be found each month, want 3,646.44", own)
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
	if purchase.Pace == nil || purchase.Pace.Goals == nil || purchase.Pace.Goals.Amount != own {
		t.Errorf("Planning: the usual month is %+v, and the goals ask for %d", purchase.Pace, own)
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

// TestTheLoansOfTheExample holds the two goals for loans against a sum by hand. The car loan has 26,220.00
// left after the 620.00 of March at 7.4% APR, and the student loan 18,480.00 after 320.00 at 5.5% APR.
// When a month leaves nothing for them, the bills alone end the first in May 2030 (50 months after March)
// and the second in November 2031 (68 months after March) (#780).
func TestTheLoansOfTheExample(t *testing.T) {
	page, err := goals.New(theExample(t).Kernel).Page(t.Context(), goals.View{})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, group := range page.Groups {
		for _, row := range group.Rows {
			want, ok := map[string]struct {
				lacks int64
				alone time.Time
			}{
				"goal-car":         {10288, time.Date(2030, time.May, 1, 0, 0, 0, 0, time.UTC)},
				"goal-studentloan": {18172, time.Date(2031, time.November, 1, 0, 0, 0, 0, time.UTC)},
			}[row.ID]
			if !ok {
				continue
			}
			seen++
			if row.Reading.Kind != goals.ReadsLacks || row.Reading.Amount.Amount != want.lacks {
				t.Errorf("%s: %+v, want %d short a month", row.ID, row.Reading, want.lacks)
			}
			if row.Finish.IsZero() || row.Finish.After(want.alone) {
				t.Errorf("%s is paid off in %s, and the bills alone do it in %s", row.ID, row.Finish, want.alone)
			}
		}
	}
	if seen != 2 {
		t.Errorf("%d of the two loans are on Goals", seen)
	}
}
