// SPDX-License-Identifier: MIT

package budgets

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestWhyKeyIgnoresPointerAddresses(t *testing.T) {
	makeWhy := func(prevSpent int64, goalName string, avgMinor int64) budgets.Why {
		prev := budgets.Previous{Limit: money.New(20000, "USD"), Spent: money.New(prevSpent, "USD")}
		goal := budgets.Choice{ID: "g1", Name: goalName}
		avg := money.New(avgMinor, "USD")
		return budgets.Why{
			Line: budgets.Line{
				ID:       "b1",
				Name:     "Food",
				Previous: &prev,
			},
			EarlierAverage: &avg,
			Goal:           &goal,
		}
	}
	a := makeWhy(15000, "Trip", 18000)
	b := makeWhy(15000, "Trip", 18000)
	if a.Line.Previous == b.Line.Previous || a.Goal == b.Goal || a.EarlierAverage == b.EarlierAverage {
		t.Fatal("test setup: expected distinct pointers")
	}
	if whyKey(a) != whyKey(b) {
		t.Fatalf("equal Why structs with freshly allocated pointers produced different keys")
	}
	if whyKey(a) == whyKey(makeWhy(16000, "Trip", 18000)) {
		t.Fatal("expected different key when Line.Previous changes")
	}
	if whyKey(a) == whyKey(makeWhy(15000, "Car", 18000)) {
		t.Fatal("expected different key when Goal changes")
	}
	if whyKey(a) == whyKey(makeWhy(15000, "Trip", 19000)) {
		t.Fatal("expected different key when EarlierAverage changes")
	}
	noPrev := a
	noPrev.Line.Previous = nil
	if whyKey(a) == whyKey(noPrev) {
		t.Fatal("expected different key when Line.Previous changes between nil and non-nil")
	}
}
