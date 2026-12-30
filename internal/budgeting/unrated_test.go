// SPDX-License-Identifier: MIT

package budgeting_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestRatedRecurringChecksHistoricalVersionCurrencies(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{}}
	bill := domain.Recurring{
		ID:         "ins",
		Label:      "Insurance",
		Amount:     money.New(-120000, "USD"),
		Cadence:    domain.CadenceYearly,
		CategoryID: "cat-home",
		NextDue:    time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		History: []domain.BillVersion{
			{
				Until:      time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
				Amount:     money.New(-120000, ""),
				Cadence:    domain.CadenceYearly,
				CategoryID: "cat-home",
				Spread:     true,
			},
		},
	}

	rated, unrated := budgeting.RatedRecurring([]domain.Recurring{bill}, rates)
	if len(rated) != 0 || len(unrated) != 1 {
		t.Fatalf("RatedRecurring with empty historical currency: rated=%d unrated=%d, want 0 and 1", len(rated), len(unrated))
	}

	bill.History[0].Amount = money.New(-120000, "CHF")
	rated, unrated = budgeting.RatedRecurring([]domain.Recurring{bill}, rates)
	if len(rated) != 0 || len(unrated) != 1 {
		t.Fatalf("RatedRecurring with unrated CHF history: rated=%d unrated=%d, want 0 and 1", len(rated), len(unrated))
	}

	budget := domain.Budget{
		ID:         "b-home",
		Name:       "Home",
		CategoryID: "cat-home",
		Period:     domain.PeriodMonthly,
		Limit:      money.New(50000, "USD"),
	}
	now := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
	in := budgeting.ViewInput{
		Base:      "USD",
		Rates:     rates,
		Recurring: []domain.Recurring{bill},
		Period:    budgeting.ResolveViewPeriod(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), now, time.Sunday, time.Time{}),
	}
	view := budgeting.EvaluateViewBudget(budget, in)
	if view.Error == nil {
		t.Fatal("expected EvaluateViewBudget to fail on unrated CHF spread history")
	}
	got := in.Unrated(view)
	if len(got) != 1 || got[0] != "CHF" {
		t.Fatalf("Unrated = %v, want [CHF]", got)
	}
}
