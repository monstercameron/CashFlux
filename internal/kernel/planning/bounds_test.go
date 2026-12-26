// SPDX-License-Identifier: MIT

package planning

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPlanningRefusesAmountsAboveMax(t *testing.T) {
	_, api := setup(t, pension(10000000), account("chk", domain.TypeChecking, usd(50000)))
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	wantTooLarge := func(t *testing.T, label string, err error, field string) {
		t.Helper()
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 ||
			invalid.Problems[0].Code != ProblemTooLarge || invalid.Problems[0].Field != field {
			t.Errorf("%s: got %v, want %s=%s", label, err, field, ProblemTooLarge)
		}
	}

	// 1. AddPlan refuses StartAmount, Monthly, and Once amounts above MaxMinor.
	baseDraft := func(id string) PlanDraft {
		return PlanDraft{
			ID: id, Name: "Plan", StartsWith: StartHousehold,
			From: day(4, 1), To: day(6, 30), Monthly: some(usd(100_00)),
		}
	}

	dStart := baseDraft("p-start")
	dStart.StartsWith, dStart.Amount = StartAmount, some(usd(over))
	_, err := api.AddPlan(t.Context(), dStart)
	wantTooLarge(t, "AddPlan start amount > MaxMinor", err, "monthly")

	dStartNeg := baseDraft("p-start-neg")
	dStartNeg.StartsWith, dStartNeg.Amount = StartAmount, some(usd(-over))
	_, err = api.AddPlan(t.Context(), dStartNeg)
	wantTooLarge(t, "AddPlan start amount < -MaxMinor", err, "monthly")

	dMonthly := baseDraft("p-monthly")
	dMonthly.Monthly = some(usd(over))
	_, err = api.AddPlan(t.Context(), dMonthly)
	wantTooLarge(t, "AddPlan monthly > MaxMinor", err, "monthly")

	dOnce := baseDraft("p-once")
	dOnce.Monthly = nil
	dOnce.Once = []Once{{ID: "o1", Name: "Bonus", Amount: some(usd(quad)), Day: day(4, 15)}}
	_, err = api.AddPlan(t.Context(), dOnce)
	wantTooLarge(t, "AddPlan once > MaxMinor", err, "once.o1.amount")

	// 2. Retirement & SetRetirement refuse Added and Spent above MaxMinor.
	ret := must(api.Retirement(t.Context(), nil))(t)
	year := 2040
	badAdded := Assumptions{Stamp: ret.Saved.Stamp, Year: &year, Added: some(usd(over))}
	_, err = api.SetRetirement(t.Context(), badAdded)
	wantTooLarge(t, "SetRetirement added > MaxMinor", err, "spent")
	_, err = api.Retirement(t.Context(), &badAdded)
	wantTooLarge(t, "Retirement try added > MaxMinor", err, "spent")

	badSpent := Assumptions{Stamp: ret.Saved.Stamp, Year: &year, Spent: some(usd(math.MaxInt64))}
	_, err = api.SetRetirement(t.Context(), badSpent)
	wantTooLarge(t, "SetRetirement spent MaxInt64", err, "spent")
	_, err = api.Retirement(t.Context(), &badSpent)
	wantTooLarge(t, "Retirement try spent MaxInt64", err, "spent")

	// 3. Purchase refuses price above MaxMinor ($1,000,000,000,000.01).
	_, err = api.Purchase(t.Context(), PurchaseTry{Price: "1000000000000.01"})
	wantTooLarge(t, "Purchase price > MaxMinor", err, "price")

	// 4. Year refuses less-spending input above MaxMinor.
	_, apiUsual := usual(t)
	_, err = apiUsual.Year(t.Context(), "1000000000000.01")
	wantTooLarge(t, "Year less > MaxMinor", err, "less")
}
