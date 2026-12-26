// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestUnratedSavingBudgetAndSinkingFundKeepMissingFX(t *testing.T) {
	f, api := small(t, saving("usd-save", 10000), domain.Budget{ID: "pln-save", Limit: money.New(5000, "PLN"), Direction: domain.DirectionSave})
	putAside(t, f, "usd-save", date(3, 5), 2500)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{
		ID:            "tax-pln",
		Name:          "Taxes PLN",
		Kind:          domain.GoalKindFinancial,
		IsSinkingFund: true,
		TargetAmount:  money.New(120000, "PLN"),
		TargetDate:    date(12, 31),
	})

	p := page(t, api, monthView(time.March, ""))
	if !slices.Contains(p.Saved.Missing, "PLN") {
		t.Errorf("Saved.Missing = %v, want PLN", p.Saved.Missing)
	}
	if !slices.Contains(p.Funds.Missing, "PLN") {
		t.Errorf("Funds.Missing = %v, want PLN", p.Funds.Missing)
	}
	if p.Opening.Case != budgets.OnlySaving {
		t.Fatalf("Opening.Case = %s, want %s", p.Opening.Case, budgets.OnlySaving)
	}
	if !slices.Contains(p.Opening.Amount.Missing, "PLN") || !slices.Contains(p.Opening.Of.Missing, "PLN") {
		t.Errorf("openSaving missing FX dropped: amount=%v of=%v", p.Opening.Amount.Missing, p.Opening.Of.Missing)
	}
}

func TestOpeningNextAndPastPreserveIncompleteTotals(t *testing.T) {
	t.Run("next month with unrated income stays NextPlain", func(t *testing.T) {
		f, api := small(t, limit("food", 10000))
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "zlotys", Name: "Zlotys", Currency: "PLN"})
		plnPay := spend("pay-pln", "salary", date(2, 2), -50000)
		plnPay.AccountID, plnPay.Amount = "zlotys", money.New(50000, "PLN")
		kerneltest.Seed(t, f, kernel.Transactions, plnPay)

		p := page(t, api, monthView(time.April, ""))
		if p.Opening.Case != budgets.NextPlain {
			t.Errorf("Opening.Case = %s, want %s (incomplete income must not claim NextFits/NextOver)", p.Opening.Case, budgets.NextPlain)
		}
		if !slices.Contains(p.Opening.Of.Missing, "PLN") {
			t.Errorf("Opening.Of.Missing = %v, want PLN", p.Opening.Of.Missing)
		}
	})

	t.Run("past month fallback merges Planned and Spent Missing", func(t *testing.T) {
		yearly := limit("year", 120000)
		yearly.Period = domain.PeriodYearly
		f, api := small(t, yearly, domain.Budget{ID: "pln", Limit: money.New(10000, "PLN")})
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "zlotys", Name: "Zlotys", Currency: "PLN"})
		plnSpend := spend("pln-spend", "pln", date(2, 5), 2500)
		plnSpend.AccountID, plnSpend.Amount = "zlotys", money.New(-2500, "PLN")
		kerneltest.Seed(t, f, kernel.Transactions, plnSpend)
		// Only the yearly budget has figures (and does not end in February), so openPast uses Planned - Spent.
		p := page(t, api, monthView(time.February, ""))
		if p.Opening.Case != budgets.PastFine && p.Opening.Case != budgets.PastOver {
			t.Fatalf("Opening.Case = %s, want past-fine/past-over", p.Opening.Case)
		}
		if !slices.Contains(p.Opening.Amount.Missing, "PLN") {
			t.Errorf("Opening.Amount.Missing = %v, want PLN", p.Opening.Amount.Missing)
		}
	})
}

func TestProposalSplitSkipsPartialIncome(t *testing.T) {
	f, api := small(t, limit("food", 40000), limit("fun", 10000))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "zlotys", Name: "Zlotys", Currency: "PLN"})
	plnPay := spend("pay-pln", "salary", date(2, 2), -50000)
	plnPay.AccountID, plnPay.Amount = "zlotys", money.New(50000, "PLN")
	kerneltest.Seed(t, f, kernel.Transactions, plnPay)

	got, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: date(4, 1), Start: budgets.StartSplit})
	if err != nil {
		t.Fatal(err)
	}
	if got.Income.Complete() {
		t.Fatalf("expected incomplete income, got %+v", got.Income)
	}
	// Without a complete income, StartSplit must not overwrite rows using partial 50/30/20 income.
	for _, row := range got.Rows {
		if row.Name == "food" && row.Amount != usd(40000) {
			t.Errorf("food changed to %v from partial income split", row.Amount)
		}
		if row.Name == "fun" && row.Amount != usd(10000) {
			t.Errorf("fun changed to %v from partial income split", row.Amount)
		}
	}
}

func TestReleaseRejectsPastPeriod(t *testing.T) {
	f, api := small(t, limit("food", 10000))
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "food", date(2, 5), 4000))
	f.Clock.Set(date(3, 18))

	seen := form(t, api, "food", date(2, 1))
	_, err := api.Release(t.Context(), "food", seen.Stamp, date(2, 1))
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != budgets.ProblemNothingLeft {
		t.Fatalf("Release on past period = %v, want InvalidError(%s)", err, budgets.ProblemNothingLeft)
	}
}

func TestSkipLeftoverRejectsZeroMonth(t *testing.T) {
	_, api := small(t, limit("food", 10000))
	_, err := api.SkipLeftover(t.Context(), "", time.Time{})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != budgets.ProblemMonths {
		t.Fatalf("SkipLeftover zero month = %v, want InvalidError(%s)", err, budgets.ProblemMonths)
	}
}
