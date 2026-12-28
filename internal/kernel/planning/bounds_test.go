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
	wantTooLarge(t, "SetRetirement added > MaxMinor", err, "added")
	_, err = api.Retirement(t.Context(), &badAdded)
	wantTooLarge(t, "Retirement try added > MaxMinor", err, "added")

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

// A plan can start within the limit and still grow past what can be counted. It is refused when it is
// saved, because no page could show it later.
func TestAPlanThatGrowsPastWhatCanBeCountedIsRefused(t *testing.T) {
	_, api := setup(t, account("chk", domain.TypeChecking, usd(50000)))
	draft := PlanDraft{
		ID: "grows", Name: "Fifty years", StartsWith: StartAmount, Amount: some(usd(money.MaxMinor)),
		From: day(4, 1), To: day(3, 31).AddDate(50, 0, 0), Monthly: some(usd(100_00)), Return: some(10000),
	}
	_, err := api.AddPlan(t.Context(), draft)
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || invalid.Problems[0].Code != ProblemTooLarge {
		t.Fatalf("got %v, want %s", err, ProblemTooLarge)
	}
	if _, err := api.PlanForm(t.Context(), draft.ID); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("the refused plan was saved: %v", err)
	}
}

// What was typed comes back when the plan is opened again, and the same request twice makes one plan.
func TestAPlanFromAnAccountKeepsItsReturn(t *testing.T) {
	_, api := setup(t, account("chk", domain.TypeChecking, usd(50000)))
	draft := PlanDraft{
		ID: "grows", Name: "A year", StartsWith: "chk", From: day(4, 1), To: day(12, 31), Monthly: some(usd(100_00)), Return: some(450),
	}
	for range 2 {
		if _, err := api.AddPlan(t.Context(), draft); err != nil {
			t.Fatal(err)
		}
	}
	form := must(api.PlanForm(t.Context(), draft.ID))(t)
	if form.Return == nil || *form.Return != 450 {
		t.Errorf("the return is %v, want 450", form.Return)
	}
	if form.StartsWith != StartAmount || form.Amount == nil || *form.Amount != usd(50000) {
		t.Errorf("it starts with %q %v, want the balance of the account as an amount", form.StartsWith, form.Amount)
	}
}

// Retirement assumptions within MaxMinor can still grow past what can be counted over a long
// horizon. SetRetirement must refuse them so the saved plan never breaks Retirement().
func TestSetRetirementRefusesPlanThatGrowsPastWhatCanBeCounted(t *testing.T) {
	_, api := setup(t, pension(10000000), account("chk", domain.TypeChecking, usd(50000)))
	ret := must(api.Retirement(t.Context(), nil))(t)
	year := 2106
	growth := 2500 // 25%
	huge := Assumptions{Stamp: ret.Saved.Stamp, Year: &year, Added: some(usd(money.MaxMinor)), Return: &growth}
	_, err := api.SetRetirement(t.Context(), huge)
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || invalid.Problems[0].Code != ProblemTooLarge || invalid.Problems[0].Field != "added" {
		t.Fatalf("SetRetirement overflowing plan = %v, want %s at added", err, ProblemTooLarge)
	}
	// With nothing added it is the return that makes the savings too large.
	most := 10000
	huge.Added, huge.Return = some(usd(0)), &most
	if _, err := api.SetRetirement(t.Context(), huge); !errors.As(err, &invalid) || invalid.Problems[0].Code != ProblemTooLarge || invalid.Problems[0].Field != "return" {
		t.Fatalf("SetRetirement with a huge return = %v, want %s at return", err, ProblemTooLarge)
	}
	if _, err := api.Retirement(t.Context(), nil); err != nil {
		t.Errorf("Retirement broken after refused save: %v", err)
	}
}
