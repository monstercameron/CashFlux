// SPDX-License-Identifier: MIT

package categories_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTryEditWarnsEarlierAndDouble(t *testing.T) {
	f, api := empty(t)
	nov := time.Date(today.Year(), today.Month()-1, 3, 0, 0, 0, 0, time.UTC)
	sep := time.Date(today.Year(), today.Month()-3, 1, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""), spending("shop", "Groceries", "food"), spending("home", "Home", ""))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "a", AccountID: "chk", Date: nov, CategoryID: "shop", Amount: money.New(-300_00, "USD"),
	})
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b1", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(250_00, "USD"), EffectiveFrom: sep},
		domain.Budget{ID: "b2", Name: "Groceries", CategoryID: "shop", Period: domain.PeriodMonthly, Limit: money.New(400_00, "USD"), EffectiveFrom: sep},
		domain.Budget{ID: "b3", Name: "Home", CategoryID: "home", Period: domain.PeriodMonthly, Limit: money.New(500_00, "USD"), EffectiveFrom: sep},
	)
	form := must[categories.Form](t)(api.Form(t.Context(), "shop", ""))
	form.Draft.PartOfID = ""
	eff := must[categories.EditEffects](t)(api.TryEdit(t.Context(), form.Draft))
	wantMonth := time.Date(nov.Year(), nov.Month(), 1, 0, 0, 0, 0, time.UTC)
	if len(eff.Earlier) != 1 || eff.Earlier[0].Name != "Food" || !eff.Earlier[0].Month.Equal(wantMonth) ||
		eff.Earlier[0].Before != money.New(300_00, "USD") || eff.Earlier[0].After != money.New(0, "USD") {
		t.Fatalf("move out earlier = %+v, want Food %v 300 -> 0", eff.Earlier, wantMonth)
	}
	if len(eff.Double) != 0 {
		t.Fatalf("move out double = %v, want empty", eff.Double)
	}

	// Moving shop under Home makes both Home and Groceries count shop and changes Home's November month.
	form.Draft.PartOfID = "home"
	eff = must[categories.EditEffects](t)(api.TryEdit(t.Context(), form.Draft))
	if !slices.Equal(eff.Double, []string{"Groceries", "Home"}) {
		t.Fatalf("move into Home double = %v, want [Groceries Home]", eff.Double)
	}
	if len(eff.Earlier) != 2 || eff.Earlier[0].Name != "Food" || eff.Earlier[1].Name != "Home" ||
		eff.Earlier[1].Before != money.New(0, "USD") || eff.Earlier[1].After != money.New(300_00, "USD") {
		t.Fatalf("move into Home earlier = %+v", eff.Earlier)
	}
}

func TestTryMergeWarnsEarlier(t *testing.T) {
	f, api := empty(t)
	nov := time.Date(today.Year(), today.Month()-1, 3, 0, 0, 0, 0, time.UTC)
	sep := time.Date(today.Year(), today.Month()-3, 1, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""), spending("shop", "Groceries", "food"), spending("other", "Other", ""))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "a", AccountID: "chk", Date: nov, CategoryID: "shop", Amount: money.New(-300_00, "USD"),
	})
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b1", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(250_00, "USD"), EffectiveFrom: sep},
	)
	ask := merge(t, api, "shop", categories.MergeTarget{ID: "other"})
	eff := try(t, api, ask)
	wantMonth := time.Date(nov.Year(), nov.Month(), 1, 0, 0, 0, 0, time.UTC)
	if len(eff.Earlier) != 1 || eff.Earlier[0].Name != "Food" || !eff.Earlier[0].Month.Equal(wantMonth) ||
		eff.Earlier[0].Before != money.New(300_00, "USD") || eff.Earlier[0].After != money.New(0, "USD") {
		t.Fatalf("merge earlier = %+v, want Food %v 300 -> 0", eff.Earlier, wantMonth)
	}
}

func TestTryMergeWarnsEndedBudget(t *testing.T) {
	nov := time.Date(today.Year(), today.Month()-1, 3, 0, 0, 0, 0, time.UTC)
	sep := time.Date(today.Year(), today.Month()-3, 1, 0, 0, 0, 0, time.UTC)
	ended := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	wantMonth := time.Date(nov.Year(), nov.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		on     string
		before int64
		after  int64
	}{
		{on: "car", before: 300_00, after: 400_00},
		{on: "tires", before: 100_00, after: 400_00},
	} {
		t.Run(tc.on, func(t *testing.T) {
			f, api := empty(t)
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
			kerneltest.Seed(t, f, kernel.Categories, spending("car", "Car", ""), spending("tires", "Tires", ""))
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "a", AccountID: "chk", Date: nov, CategoryID: "car", Amount: money.New(-300_00, "USD")},
				domain.Transaction{ID: "b", AccountID: "chk", Date: nov, CategoryID: "tires", Amount: money.New(-100_00, "USD")},
			)
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
				ID: "b", Name: "B", CategoryID: tc.on, Period: domain.PeriodMonthly,
				Limit: money.New(350_00, "USD"), EffectiveFrom: sep, EndedOn: ended,
			})
			eff := try(t, api, merge(t, api, "tires", categories.MergeTarget{ID: "car"}))
			if len(eff.Earlier) != 1 || eff.Earlier[0].Name != "B" || !eff.Earlier[0].Month.Equal(wantMonth) ||
				eff.Earlier[0].Before != money.New(tc.before, "USD") || eff.Earlier[0].After != money.New(tc.after, "USD") {
				t.Fatalf("ended budget on %s: earlier = %+v, want B %v %d -> %d", tc.on, eff.Earlier, wantMonth, tc.before, tc.after)
			}
		})
	}
}

func TestTryEditWarnsSpreadBillAndPurchase(t *testing.T) {
	nov := time.Date(today.Year(), today.Month()-1, 3, 0, 0, 0, 0, time.UTC)
	sep := time.Date(today.Year(), today.Month()-3, 1, 0, 0, 0, 0, time.UTC)
	wantMonth := time.Date(nov.Year(), nov.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		purchase bool
		want     int64
	}{
		{name: "spread bill only", purchase: false, want: 100_00},
		{name: "spread bill and purchase", purchase: true, want: 180_00},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, api := empty(t)
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
			kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""), spending("shop", "Groceries", "food"))
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
				ID: "b", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly,
				Limit: money.New(200_00, "USD"), EffectiveFrom: sep,
			})
			kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
				ID: "y", Label: "Annual", Amount: money.New(-1200_00, "USD"), Cadence: domain.CadenceYearly,
				NextDue: today.AddDate(1, 0, 0), AccountID: "chk", CategoryID: "shop", SmoothIntoBudgets: true,
			})
			if tc.purchase {
				kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
					ID: "a", AccountID: "chk", Date: nov, CategoryID: "shop", Amount: money.New(-80_00, "USD"),
				})
			}
			form := must[categories.Form](t)(api.Form(t.Context(), "shop", ""))
			form.Draft.PartOfID = ""
			eff := must[categories.EditEffects](t)(api.TryEdit(t.Context(), form.Draft))
			if len(eff.Earlier) != 1 || eff.Earlier[0].Name != "Food" || !eff.Earlier[0].Month.Equal(wantMonth) ||
				eff.Earlier[0].Before != money.New(tc.want, "USD") || eff.Earlier[0].After != money.New(0, "USD") {
				t.Fatalf("%s: earlier = %+v, want Food %v %d -> 0", tc.name, eff.Earlier, wantMonth, tc.want)
			}
		})
	}
}

func TestTryEditWarnsWeeklyBudgetMidMonth(t *testing.T) {
	f, api := empty(t)
	sep := time.Date(today.Year(), today.Month()-3, 1, 0, 0, 0, 0, time.UTC)
	midNov := time.Date(today.Year(), today.Month()-1, 18, 0, 0, 0, 0, time.UTC)
	wantMonth := time.Date(midNov.Year(), midNov.Month(), 1, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""), spending("shop", "Shop", "food"))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "mid", AccountID: "chk", Date: midNov, CategoryID: "shop", Amount: money.New(-75_00, "USD"),
	})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "b", Name: "Weekly Food", CategoryID: "food", Period: domain.PeriodWeekly,
		Limit: money.New(100_00, "USD"), EffectiveFrom: sep,
	})
	form := must[categories.Form](t)(api.Form(t.Context(), "shop", ""))
	form.Draft.PartOfID = ""
	eff := must[categories.EditEffects](t)(api.TryEdit(t.Context(), form.Draft))
	if len(eff.Earlier) != 1 || eff.Earlier[0].Name != "Weekly Food" || !eff.Earlier[0].Month.Equal(wantMonth) ||
		eff.Earlier[0].Before != money.New(75_00, "USD") || eff.Earlier[0].After != money.New(0, "USD") {
		t.Fatalf("weekly mid-month earlier = %+v, want Weekly Food %v 75 -> 0", eff.Earlier, wantMonth)
	}
}

func TestTryEditWarnsSpreadBillZeroEffectiveFrom(t *testing.T) {
	f, api := empty(t)
	sep := time.Date(today.Year(), today.Month()-3, 1, 0, 0, 0, 0, time.UTC)
	wantMonth := time.Date(today.Year(), today.Month()-1, 1, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""), spending("shop", "Shop", "food"))
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "b", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly,
		Limit: money.New(200_00, "USD"),
	})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "y", Label: "Annual", Amount: money.New(-1200_00, "USD"), Cadence: domain.CadenceYearly,
		NextDue: sep.AddDate(1, 0, 0), CreatedAt: sep, AccountID: "chk", CategoryID: "shop", SmoothIntoBudgets: true,
	})
	form := must[categories.Form](t)(api.Form(t.Context(), "shop", ""))
	form.Draft.PartOfID = ""
	eff := must[categories.EditEffects](t)(api.TryEdit(t.Context(), form.Draft))
	// Seeded without BillVersion history, DECISIONS.md rule (7) spreads $1,200 as steady twelfths ($100/mo).
	if len(eff.Earlier) != 1 || eff.Earlier[0].Name != "Food" || !eff.Earlier[0].Month.Equal(wantMonth) ||
		eff.Earlier[0].Before != money.New(100_00, "USD") || eff.Earlier[0].After != money.New(0, "USD") {
		t.Fatalf("zero EffectiveFrom spread bill earlier = %+v, want Food %v 100 -> 0", eff.Earlier, wantMonth)
	}
}
