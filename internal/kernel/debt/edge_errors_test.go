// SPDX-License-Identifier: MIT

package debt

import (
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func testBooks() *books {
	today := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)
	return &books{
		Debts: &kernelread.Debts{
			Today: today,
			Rates: settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})}.RatesIn("USD"),
		},
		base: "USD",
	}
}

func TestDebtOverflowAndDefensiveBranches(t *testing.T) {
	b := testBooks()
	huge := int64(math.MaxInt64)
	half := int64(math.MaxInt64 / 2)

	// books.go: minimums overflow.
	if _, err := minimums([]payoff.Debt{{MinPayment: huge}, {MinPayment: 1}}); err == nil {
		t.Error("minimums overflow succeeded")
	}

	// detail.go: years Paid overflow and Interest overflow.
	clk := clock{first: b.Today, day: 15}
	if _, err := years([]payoff.DebtMonth{{Paid: huge}, {Paid: 1}}, clk, "USD"); err == nil {
		t.Error("years paid overflow succeeded")
	}
	if _, err := years([]payoff.DebtMonth{{Interest: huge}, {Interest: 1}}, clk, "USD"); err == nil {
		t.Error("years interest overflow succeeded")
	}

	// page.go: next returns zero month when no row has Paid > 0.
	d0 := kernelread.PlannedDebt{Account: domain.Account{ID: "d0", Name: "D0", Currency: "USD"}, Outside: kernelread.InPlan}
	if _, m := b.next(d0, shown{rows: map[string][]payoff.DebtMonth{"d0": {{Paid: 0}}}}); m != 0 {
		t.Errorf("next with zero paid = month %d, want 0", m)
	}

	// page.go: row rejects NaN APR.
	nan := math.NaN()
	badAPR := kernelread.PlannedDebt{Account: domain.Account{ID: "bad", Name: "Bad", Currency: "USD", InterestRateAPR: &nan}}
	if _, err := b.row(badAPR, shown{}); err == nil {
		t.Error("row with NaN APR succeeded")
	}
	if _, err := b.group([]kernelread.PlannedDebt{badAPR}, shown{}); err == nil {
		t.Error("group with NaN APR succeeded")
	}

	// page.go: total overflow on two MaxInt64 debts.
	bigDebt := kernelread.PlannedDebt{
		Account: domain.Account{ID: "big", Name: "Big", Currency: "USD"},
		Known:   true,
		Terms:   repay.Terms{Owed: huge},
	}
	if _, err := b.group([]kernelread.PlannedDebt{bigDebt, bigDebt}, shown{}); err == nil {
		t.Error("group total overflow succeeded")
	}

	// page.go: stop overflow in repay.Compare against alone and against handed.
	b.alone = ending{ends: true, Outcome: repay.Outcome{Last: b.Today, Interest: huge}}
	if _, err := b.stop(0, payoff.Avalanche, ending{ends: true, Outcome: repay.Outcome{Last: b.Today, Interest: -huge}}, b.alone); err == nil {
		t.Error("stop alone compare overflow succeeded")
	}
	b.alone = ending{ends: true, Outcome: repay.Outcome{Last: b.Today, Interest: 100}}
	handed := ending{ends: true, Outcome: repay.Outcome{Last: b.Today, Interest: huge}}
	if _, err := b.stop(0, payoff.Avalanche, ending{ends: true, Outcome: repay.Outcome{Last: b.Today, Interest: -huge}}, handed); err == nil {
		t.Error("stop handed compare overflow succeeded")
	}

	// page.go: plan overflow in minimums, monthly, and interest sum.
	b.planned = []kernelread.PlannedDebt{
		{Account: domain.Account{ID: "p1", Currency: "USD"}, InBase: payoff.Debt{ID: "p1", MinPayment: huge}},
		{Account: domain.Account{ID: "p2", Currency: "USD"}, InBase: payoff.Debt{ID: "p2", MinPayment: 1}},
	}
	if _, err := b.plan(shown{}); err == nil {
		t.Error("plan minimums overflow succeeded")
	}
	if _, err := b.answer(shown{}); err == nil {
		t.Error("answer minimums overflow succeeded")
	}
	b.payoffDebts = nil
	b.planned = []kernelread.PlannedDebt{
		{Account: domain.Account{ID: "p1", Currency: "USD"}, InBase: payoff.Debt{ID: "p1", MinPayment: huge}},
	}
	if _, err := b.plan(shown{extra: 1}); err == nil {
		t.Error("plan monthly overflow succeeded")
	}
	if _, err := b.plan(shown{extra: 0, base: map[string][]payoff.DebtMonth{
		"a": {{Interest: huge}},
		"b": {{Interest: 1}},
	}}); err == nil {
		t.Error("plan interest overflow succeeded")
	}

	// road.go: ahead overflow when two debts have Left summing past MaxInt64.
	b.payoffDebts, b.payoffClocks = nil, nil
	b.planned = []kernelread.PlannedDebt{
		{Account: domain.Account{ID: "a", Currency: "USD"}, Terms: repay.Terms{First: b.Today, Day: 1}},
		{Account: domain.Account{ID: "b", Currency: "USD"}, Terms: repay.Terms{First: b.Today, Day: 1}},
	}
	overEnd := ending{
		ends: true,
		plan: payoff.Plan{
			Months: 1,
			Debts: []payoff.DebtOutcome{
				{ID: "a", Month: 1, Rows: []payoff.DebtMonth{{Left: huge}}},
				{ID: "b", Month: 1, Rows: []payoff.DebtMonth{{Left: 1}}},
			},
		},
	}
	if _, err := b.ahead(overEnd); err == nil {
		t.Error("ahead overflow succeeded")
	}
	// road.go: road sum overflow.
	if _, err := b.road(0, payoff.Avalanche, overEnd); err == nil {
		t.Error("road sum overflow succeeded")
	}

	// books.go: own foreign-currency interest/add/convert errors.
	eur := kernelread.PlannedDebt{
		Account: domain.Account{ID: "e", Currency: "EUR"},
		Terms:   repay.Terms{Owed: huge, APR: 12},
	}
	if _, err := b.own(eur, []payoff.DebtMonth{{Paid: 100}}); err == nil {
		t.Error("own interest/add overflow succeeded")
	}
	eurMissing := kernelread.PlannedDebt{
		Account: domain.Account{ID: "chf", Currency: "CHF"},
		Terms:   repay.Terms{Owed: 100, APR: 0},
	}
	if _, err := b.own(eurMissing, []payoff.DebtMonth{{Paid: 100}}); err == nil {
		t.Error("own missing currency rate succeeded")
	}

	// worksheets.go: compare overflow branches (cost, diff, way(MinInt64)).
	var out Combined
	if err := out.compare(ending{ends: true}, ending{ends: true, Outcome: repay.Outcome{Interest: huge}}, 1); err == nil {
		t.Error("compare cost overflow succeeded")
	}
	if err := out.compare(ending{ends: true, Outcome: repay.Outcome{Interest: -huge}}, ending{ends: true, Outcome: repay.Outcome{Interest: half}}, 0); err == nil {
		t.Error("compare diff overflow succeeded")
	}
	if _, _, err := way(math.MinInt64); err == nil {
		t.Error("way(MinInt64) succeeded")
	}

	// old_page.go: better overflow branches (saves overflow and abs(MinInt64)).
	if _, err := b.better(
		OldOrder{OrderResult: OrderResult{Ends: true, Interest: money.New(-huge, "USD")}},
		OldOrder{OrderResult: OrderResult{Ends: true, Interest: money.New(half, "USD")}},
	); err == nil {
		t.Error("better saves overflow succeeded")
	}
	if _, err := b.better(
		OldOrder{OrderResult: OrderResult{Ends: true, Interest: money.New(huge, "USD")}},
		OldOrder{OrderResult: OrderResult{Ends: true, Interest: money.New(-1, "USD")}},
	); err == nil {
		t.Error("better abs(MinInt64) overflow succeeded")
	}
}

func TestDebtStampAndSetPlanStorageErrors(t *testing.T) {
	f := kerneltest.New(t)
	f.Unreadable("corrupt settings/values for error branch coverage")
	api := New(f.Kernel)

	// Corrupt settings -> stampOf and SetPlan fail cleanly.
	f.Store.Write(t, "settings", "app", "not-json")
	if _, err := api.SetPlan(t.Context(), PlanEdit{Extra: money.New(100, "USD")}); err == nil {
		t.Error("SetPlan with corrupt settings succeeded")
	}
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return stampOf(r)
	})
	if err == nil {
		t.Error("stampOf with corrupt settings succeeded")
	}
}
