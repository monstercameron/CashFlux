// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// Numbers question 4: a purchase of a closed month entered after its leftover went to a goal
// is named on that closed month with all three figures; nothing is moved by itself.
func TestClosingFlagsLatePurchaseAfterLeftoverMoved(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.July, 5, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(500000)},
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(100000)},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(40000), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "trip", Name: "Trip", AccountID: "sav", TargetAmount: usd(200000)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "jun-food", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC), Amount: usd(-14000)},
	)
	if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "trip", BudgetIDs: []string{"food"}}); err != nil {
		t.Fatal(err)
	}
	lo, err := api.Leftover(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if lo.Amount != usd(26000) {
		t.Fatalf("leftover = %v, want $260.00", lo.Amount)
	}
	if _, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: lo.Month, Amount: lo.Amount}); err != nil {
		t.Fatal(err)
	}
	// Late purchase of $35.00 in June, entered after $260.00 was moved to Trip.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "jun-late", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.June, 28, 0, 0, 0, 0, time.UTC), Amount: usd(-3500)},
	)
	cl, err := api.Closing(t.Context(), time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC), "")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Moved == nil {
		t.Fatalf("Closing.Moved = nil, want moved=$260 spentMore=$35 left=$225")
	}
	if cl.Moved.GoalName != "Trip" || cl.Moved.Moved != usd(26000) || cl.Moved.SpentMore != usd(3500) || cl.Moved.Left != usd(22500) {
		t.Errorf("Closing.Moved = %+v, want Trip $260 / $35 / $225", cl.Moved)
	}
	// Goal allocation must not change automatically.
	g, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Goal, error) {
		got, _, err := kernel.Get(r, kernel.Goals, "trip")
		return got, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Contributions) != 1 || g.Contributions[0].Amount != usd(26000) {
		t.Errorf("goal contributions changed unexpectedly: %+v", g.Contributions)
	}
}

func TestClosingFlagsLatePurchaseWhenOtherBudgetLimitsLeftover(t *testing.T) {
	jun := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name          string
		foodSp, funSp int64
		lateCat       string
		wantMoved     int64
		wantSpentMore int64
		wantLeft      int64
	}{
		{"other overspent by 40, late 35 in food", 30000, 14000, "food", 6000, 3500, 2500},
		{"other exact, late 35 in fun", 30000, 10000, "fun", 10000, 3500, 6500},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC))
			api := budgets.New(f.Kernel)
			kerneltest.Seed(t, f, kernel.Categories,
				domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
				domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
			)
			kerneltest.Seed(t, f, kernel.Accounts,
				domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(500000)},
				domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(100000)},
			)
			kerneltest.Seed(t, f, kernel.Budgets,
				domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(40000), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: jun},
				domain.Budget{ID: "fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(10000), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: jun},
			)
			kerneltest.Seed(t, f, kernel.Goals,
				domain.Goal{ID: "trip", Name: "Trip", AccountID: "sav", TargetAmount: usd(200000)},
			)
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "jun-food", AccountID: "chk", CategoryID: "food", Date: jun, Amount: usd(-tc.foodSp)},
				domain.Transaction{ID: "jun-fun", AccountID: "chk", CategoryID: "fun", Date: jun, Amount: usd(-tc.funSp)},
			)
			if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "trip", BudgetIDs: []string{"food"}}); err != nil {
				t.Fatal(err)
			}
			lo, err := api.Leftover(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: lo.Month, Amount: lo.Amount}); err != nil {
				t.Fatal(err)
			}
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "jun-late", AccountID: "chk", CategoryID: tc.lateCat, Date: jun.AddDate(0, 0, 27), Amount: usd(-3500)},
			)
			cl, err := api.Closing(t.Context(), jun.AddDate(0, 0, 14), "")
			if err != nil {
				t.Fatal(err)
			}
			if cl.Moved == nil {
				t.Fatalf("Closing.Moved = nil, want moved=%d spentMore=%d left=%d", tc.wantMoved, tc.wantSpentMore, tc.wantLeft)
			}
			if cl.Moved.Moved != usd(tc.wantMoved) || cl.Moved.SpentMore != usd(tc.wantSpentMore) || cl.Moved.Left != usd(tc.wantLeft) {
				t.Errorf("Closing.Moved = %+v, want moved=%d spentMore=%d left=%d", cl.Moved, tc.wantMoved, tc.wantSpentMore, tc.wantLeft)
			}
		})
	}
}

func TestClosingMovedIgnoresExchangeRateChangeAlone(t *testing.T) {
	jun := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		late      int64
		stripBase bool
		wantNote  bool
	}{
		{"rate move only stays silent", 0, false, false},
		{"rate move plus late 35 flags 35", 3500, false, true},
		{"legacy euro move without base amount stays silent", 0, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC))
			api := budgets.New(f.Kernel)
			setRate := func(v float64) {
				if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": v})})
				}}); err != nil {
					t.Fatal(err)
				}
			}
			setRate(1.10)
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
			kerneltest.Seed(t, f, kernel.Accounts,
				domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(500000)},
				domain.Account{ID: "sav", Name: "Savings EUR", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "EUR", OwnerID: budgets.Shared, OpeningBalance: money.New(100000, "EUR")},
			)
			kerneltest.Seed(t, f, kernel.Budgets,
				domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(40000), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: jun},
			)
			kerneltest.Seed(t, f, kernel.Goals,
				domain.Goal{ID: "trip", Name: "Trip", AccountID: "sav", TargetAmount: money.New(200000, "EUR")},
			)
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "jun-food", AccountID: "chk", CategoryID: "food", Date: jun, Amount: usd(-14000)},
			)
			if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "trip", BudgetIDs: []string{"food"}}); err != nil {
				t.Fatal(err)
			}
			lo, err := api.Leftover(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: lo.Month, Amount: lo.Amount}); err != nil {
				t.Fatal(err)
			}
			if tc.stripBase {
				if _, err := f.Do(t.Context(), kernel.Command{Name: "test.strip", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					g, _, _ := kernel.Get(tx, kernel.Goals, "trip")
					g.Contributions[0].BaseAmount = money.Money{}
					return kernel.Put(tx, kernel.Goals, g)
				}}); err != nil {
					t.Fatal(err)
				}
			}
			setRate(1.20)
			if tc.late > 0 {
				kerneltest.Seed(t, f, kernel.Transactions,
					domain.Transaction{ID: "jun-late", AccountID: "chk", CategoryID: "food", Date: jun.AddDate(0, 0, 27), Amount: usd(-tc.late)},
				)
			}
			cl, err := api.Closing(t.Context(), jun.AddDate(0, 0, 14), "")
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantNote {
				if cl.Moved == nil || cl.Moved.Moved != usd(26000) || cl.Moved.SpentMore != usd(3500) || cl.Moved.Left != usd(22500) {
					t.Errorf("Closing.Moved = %+v, want $260 / $35 / $225", cl.Moved)
				}
			} else if cl.Moved != nil {
				t.Errorf("Closing.Moved = %+v, want nil", cl.Moved)
			}
		})
	}
}

func TestClosingMovedDeleteHistoryAndCurrencyChange(t *testing.T) {
	jun := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	setup := func(t *testing.T, budgetCur, goalCur string) (*kerneltest.Fixture, budgets.API, func(string, float64)) {
		t.Helper()
		f := kerneltest.New(t)
		f.Clock.Set(time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC))
		api := budgets.New(f.Kernel)
		set := func(base string, v float64) {
			q := map[string]float64{"EUR": v}
			if base == "EUR" {
				q = map[string]float64{"USD": 1 / v}
			}
			if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.PutSettings(tx, settings.Settings{BaseCurrency: base, FXRates: currency.Quotes(q)})
			}}); err != nil {
				t.Fatal(err)
			}
		}
		set("USD", 1.10)
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(500000)},
			domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: goalCur, OwnerID: budgets.Shared, OpeningBalance: money.New(100000, goalCur)})
		kerneltest.Seed(t, f, kernel.Budgets,
			domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(40000, budgetCur), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: jun},
			domain.Budget{ID: "fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(10000), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: jun})
		kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", AccountID: "sav", TargetAmount: money.New(200000, goalCur)})
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "jun-food", AccountID: "chk", CategoryID: "food", Date: jun, Amount: usd(-14000)})
		if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "trip", BudgetIDs: []string{"food"}}); err != nil {
			t.Fatal(err)
		}
		lo, err := api.Leftover(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: lo.Month, Amount: lo.Amount}); err != nil {
			t.Fatal(err)
		}
		return f, api, set
	}

	t.Run("R8 delete with history stays silent", func(t *testing.T) {
		f, api, _ := setup(t, "USD", "USD")
		fm, err := api.Form(t.Context(), "food", f.Clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := api.RemoveWithHistory(t.Context(), "food", fm.Stamp); err != nil {
			t.Fatal(err)
		}
		cl, err := api.Closing(t.Context(), jun.AddDate(0, 0, 14), "")
		if err != nil {
			t.Fatal(err)
		}
		if cl.Moved != nil {
			t.Errorf("Closing.Moved = %+v, want nil", cl.Moved)
		}
	})

	t.Run("R9 EUR budget rate change stays silent", func(t *testing.T) {
		_, api, set := setup(t, "EUR", "USD")
		set("USD", 1.00)
		cl, err := api.Closing(t.Context(), jun.AddDate(0, 0, 14), "")
		if err != nil {
			t.Fatal(err)
		}
		if cl.Moved != nil {
			t.Errorf("Closing.Moved = %+v, want nil", cl.Moved)
		}
	})

	t.Run("R9 base currency changed to EUR stays silent without extra spend", func(t *testing.T) {
		_, api, set := setup(t, "USD", "EUR")
		set("EUR", 1.25)
		cl, err := api.Closing(t.Context(), jun.AddDate(0, 0, 14), "")
		if err != nil {
			t.Fatal(err)
		}
		if cl.Moved != nil {
			t.Errorf("Closing.Moved = %+v, want nil", cl.Moved)
		}
	})

	t.Run("R9 base currency changed to EUR still flags real USD spend", func(t *testing.T) {
		f, api, set := setup(t, "USD", "EUR")
		set("EUR", 1.25)
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "jun-late", AccountID: "chk", CategoryID: "food", Date: jun.AddDate(0, 0, 27), Amount: usd(-3500)})
		cl, err := api.Closing(t.Context(), jun.AddDate(0, 0, 14), "")
		if err != nil {
			t.Fatal(err)
		}
		if cl.Moved == nil || cl.Moved.Moved != usd(26000) || cl.Moved.SpentMore != usd(3500) || cl.Moved.Left != usd(22500) {
			t.Errorf("Closing.Moved = %+v, want $260 / $35 / $225 USD", cl.Moved)
		}
	})
}
