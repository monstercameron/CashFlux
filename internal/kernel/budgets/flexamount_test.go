// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func monthOf(m time.Month) budgets.View {
	first := date(m, 1)
	return budgets.View{From: first, To: first.AddDate(0, 1, -1)}
}

// A new amount leaves the months before it as they were, and an amount for one month leaves all others.
func TestTheEverydayAmountOfEachMonth(t *testing.T) {
	f, api := small(t, limit("food", 10000))
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, spend("feb", "food", date(2, 2), 9000))
	set := func(m time.Month, amount int64, forGood bool) kernel.Receipt {
		receipt, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Day: date(m, 9), Amount: usd(amount), ForGood: forGood})
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	check := func(what string, want ...int64) {
		t.Helper()
		for i, amount := range want {
			pool := page(t, api, monthOf(time.February+time.Month(i))).Pool
			if pool.Target != usd(amount) || pool.Monthly != usd(amount) || pool.OnlyNow != (pool.Usual != usd(amount)) {
				t.Errorf("%s: %s has %+v, want %d", what, time.February+time.Month(i), pool, amount)
			}
		}
	}
	set(time.February, 8000, true)
	check("at first", 8000, 8000, 8000, 8000)
	set(time.March, 12000, true)
	check("more from March on", 8000, 12000, 12000, 12000)
	if pool := page(t, api, monthOf(time.February)).Pool; pool.Standing != budgets.OverLimit || pool.By != usd(1000) {
		t.Errorf("February is no longer over: %+v", pool)
	}
	once := set(time.April, 20000, false)
	check("more in April only", 8000, 12000, 20000, 12000)
	if pool := page(t, api, monthOf(time.April)).Pool; !pool.OnlyNow || pool.Usual != usd(12000) {
		t.Errorf("April does not say what is usual: %+v", pool)
	}
	if set(time.April, 20000, false).Changed() {
		t.Error("the same amount again is a change")
	}
	if _, err := f.Undo(t.Context(), once); err != nil {
		t.Fatal(err)
	}
	check("after undoing April", 8000, 12000, 12000, 12000)
	set(time.April, 20000, false)
	set(time.April, 0, true)
	check("none from April on", 8000, 12000, 0, 0)
}

// Amounts of earlier months stay in the currency the household had then.
func TestAnEverydayAmountWithoutARate(t *testing.T) {
	f, api := small(t, limit("food", 10000))
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	raw, err := budgeting.FlexPlan{Before: []budgeting.FlexBefore{{Month: "2026-03", Amount: money.New(5000, "CHF")}}}.Stored()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.plan", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, budgeting.FlexPlanKey, raw)
	}}); err != nil {
		t.Fatal(err)
	}
	if pool := page(t, api, monthOf(time.February)).Pool; pool.NoRate != "CHF" || !pool.Target.IsZero() || pool.Standing != budgets.Unknown {
		t.Errorf("without a rate: %+v", pool)
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rate", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", BudgetMethodology: "flex", FXRates: currency.Quotes(map[string]float64{"CHF": 1.5})})
	}}); err != nil {
		t.Fatal(err)
	}
	if pool := page(t, api, monthOf(time.February)).Pool; pool.NoRate != "" || pool.Target != usd(7500) {
		t.Errorf("with a rate: %+v", pool)
	}
}
