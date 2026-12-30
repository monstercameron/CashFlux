// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The drawer's "Set to your usual" and the edit form must agree on the usual amount (dropping the highest of 3+ periods),
// while EarlierAverage keeps the plain average.
func TestWhyUsualMatchesFormUsual(t *testing.T) {
	f, api := small(t, limit("travel", 5000))
	f.Clock.Set(time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC))
	months := []struct {
		month time.Month
		spent int64
	}{
		{time.January, 10000},
		{time.February, 10000},
		{time.March, 10000},
		{time.April, 10000},
		{time.May, 10000},
		{time.June, 70000},
	}
	for i, m := range months {
		kerneltest.Seed(t, f, kernel.Transactions, spend("t"+string(rune('a'+i)), "travel", date(m.month, 10), m.spent))
	}
	day := date(time.July, 15)
	why, err := api.Why(t.Context(), "travel", day)
	if err != nil {
		t.Fatal(err)
	}
	d := why.Form.Draft
	formUsual, err := api.Usual(t.Context(), budgets.UsualAsk{
		CategoryIDs: d.CategoryIDs, Tags: d.Tags, Period: d.Period, Currency: d.Amount.Currency, OwnerID: d.OwnerID, Day: day,
	})
	if err != nil {
		t.Fatal(err)
	}
	if why.EarlierAverage == nil || *why.EarlierAverage != usd(20000) {
		t.Fatalf("EarlierAverage = %v, want $200.00", why.EarlierAverage)
	}
	if why.Usual == nil || formUsual == nil || *why.Usual != *formUsual || *why.Usual != usd(10000) {
		t.Errorf("Why.Usual = %v, form Usual = %v, want both $100.00", why.Usual, formUsual)
	}
	if !why.OfferUsual {
		t.Errorf("OfferUsual = false, want true when Usual ($100) exceeds Base ($50) and earlier periods went over")
	}
}
