// SPDX-License-Identifier: MIT

package goalplan

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAheadIsWhatGoalsStillHaveToFind(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	today := time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	goal := func(id string, target, monthly int64) domain.Goal {
		return domain.Goal{ID: id, TargetAmount: usd(target), CurrentAmount: usd(0), MonthlyContribution: usd(monthly)}
	}
	paused := goal("paused", 250, 100)
	paused.PausedUntil = time.Date(2026, time.May, 20, 0, 0, 0, 0, time.UTC)
	later := goal("later", 250, 100)
	later.PausedUntil = time.Date(2030, time.May, 20, 0, 0, 0, 0, time.UTC)
	done, away, unknown := goal("done", 100, 100), goal("away", 100, 100), goal("unknown", 100, 100)
	done.CurrentAmount, away.Archived, unknown.CurrentAmount = usd(100), true, money.New(5, "PLN")
	all, err := All([]domain.Goal{goal("plain", 250, 100), paused, later, done, away, unknown, goal("first", 1000, 300), goal("second", 1000, 450), goal("waits", 1000, 600)}, rates, today)
	if err != nil {
		t.Fatal(err)
	}
	// The last three pay off one debt of 1000 that a bill of 200 pays too; the last of them is paused for two months.
	for i := range all {
		if g := &all[i]; g.ID == "first" || g.ID == "second" || g.ID == "waits" {
			g.DebtID, g.Bills, g.Due, g.DebtBalance = "loan", usd(200), usd(200), usd(1000)
			switch g.ID { // Needs is what the bill and the goals before it leave of the part, as safespend works it out.
			case "first":
				g.Needs = usd(100)
			case "second":
				g.Needs, g.OthersDue = usd(150), usd(100)
			case "waits":
				g.Paused, g.Wait, g.Needs = true, 2, usd(0)
			}
		}
	}
	got, err := Ahead(all, rates, today, 5)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]int64{
		"plain": {100, 100, 50, 0, 0}, "paused": {0, 0, 100, 100, 50}, "later": {0, 0, 0, 0, 0},
		// With the bill the second one has 450 a month and needs only 100 in the third, which the bill brings. The
		// first one has 300, and does not know of the goals after it, as on Goals.
		"first": {100, 100, 100, 0, 0}, "second": {150, 150, 0, 0, 0}, "waits": {0, 0, 0, 0, 0},
	}
	for id, months := range want {
		if !slices.Equal(got[id], months) {
			t.Errorf("%s asks for %v, want %v", id, got[id], months)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %v", got)
	}
	if none, err := Ahead(all, rates, today, 0); err != nil || len(none["plain"])+len(none["paused"]) != 0 {
		t.Errorf("no months: %v, %v", none, err)
	}
}
