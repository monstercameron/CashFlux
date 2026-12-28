// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestCarLoanTransferPaymentsClearBudgetCommittedHoldback(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 26, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
		domain.Category{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "car-m", Name: "Marcus Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "car-p", Name: "Priya Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(130000)},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec-carpay-m", Label: "Car payment (Marcus)", Amount: usd(-62000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
		domain.Recurring{ID: "rec-carpay-p", Label: "Car payment (Priya)", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tx-cm-out", AccountID: "chk", TransferAccountID: "car-m", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cm-in", AccountID: "car-m", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(62000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cp-out", AccountID: "chk", TransferAccountID: "car-p", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cp-in", AccountID: "car-p", TransferAccountID: "chk", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(48000), Source: domain.TxnSourceRecurring},
	)
	billsPaid(t, f)
	page, err := api.Page(t.Context(), budgets.View{
		From: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Budgets) != 1 {
		t.Fatalf("got %d budgets, want 1", len(page.Budgets))
	}
	if page.Budgets[0].BillsDue.Amount != usd(0) {
		t.Errorf("Transportation BillsDue = %v, want $0 after both car loan transfer payments posted", page.Budgets[0].BillsDue.Amount)
	}
	if page.Budgets[0].Free != usd(20000) {
		t.Errorf("Transportation Free = %v, want $200 (transfer-paid $1,100 must never jump back into Free)", page.Budgets[0].Free)
	}
	if page.Budgets[0].PerDay != usd(20000/6) {
		t.Errorf("Transportation PerDay = %v, want %v ($200 over 6 remaining days)", page.Budgets[0].PerDay, usd(20000/6))
	}
	// View spans Dec 1..Jan 1 inclusive: $200 free in Dec + 1/31 of Jan's $200 ($6.45) = $206.45.
	if page.Opening.Left.Amount != usd(20645) {
		t.Errorf("Opening.Left = %v, want $206.45 (must not count transfer-paid $1,100 as free)", page.Opening.Left.Amount)
	}
	if page.Whole == nil {
		t.Fatalf("expected non-nil Whole summary on current month")
	}
	if page.Whole.Bills.Amount != usd(0) {
		t.Errorf("Whole.Bills = %v, want $0 after both car loan transfer payments posted", page.Whole.Bills.Amount)
	}
	if page.Whole.PaidByTransfer != usd(110000) || page.Budgets[0].PaidByTransfer != usd(110000) {
		t.Errorf("PaidByTransfer whole=%v line=%v, want $1,100 / $1,100", page.Whole.PaidByTransfer, page.Budgets[0].PaidByTransfer)
	}
}

func TestTransferPaidBillsExcludedFromAllLeftovers(t *testing.T) {
	// Report R7-squad-2-1: Limit $300, one $300 payment by transfer last month:
	// pooled leftover, sweep, closing, openPast, rollover carry and envelope carry must all be $0.
	seedCarHousehold := func(t *testing.T, limitMinor int64, rollover bool, method string, poolRollover bool) (*kerneltest.Fixture, budgets.API) {
		t.Helper()
		f := kerneltest.New(t)
		f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
		api := budgets.New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
			domain.Category{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
			domain.Category{ID: "cat-misc", Name: "Misc", Kind: domain.KindExpense},
		)
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
			domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(500000)},
			domain.Account{ID: "car", Name: "Car Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", OwnerID: budgets.Shared},
		)
		b := domain.Budget{
			ID: "bud-car", Name: "Car", Scope: domain.ScopeShared, OwnerID: budgets.Shared,
			CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(limitMinor),
			Rollover: rollover, Methodology: method,
		}
		if rollover || method == "envelope" {
			b.RolloverStart = time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
		}
		kerneltest.Seed(t, f, kernel.Budgets, b)
		kerneltest.Seed(t, f, kernel.Goals,
			domain.Goal{ID: "baby", Name: "Baby fund", AccountID: "sav", TargetAmount: usd(500000)},
		)
		kerneltest.Seed(t, f, kernel.Recurring,
			domain.Recurring{ID: "rec-car", Label: "Car payment", Amount: usd(-30000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
		)
		kerneltest.Seed(t, f, kernel.Transactions,
			// Anchor transaction on Oct 1 so Oct and Nov are recorded as whole months.
			domain.Transaction{ID: "tx-anchor", AccountID: "chk", CategoryID: "cat-misc", Date: time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC), Desc: "Anchor", Amount: usd(-100)},
			// $300 transfer payment in Oct, Nov, and Dec.
			domain.Transaction{ID: "tx-oct-out", AccountID: "chk", TransferAccountID: "car", Date: time.Date(2026, time.October, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-30000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-oct-in", AccountID: "car", TransferAccountID: "chk", Date: time.Date(2026, time.October, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(30000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-nov-out", AccountID: "chk", TransferAccountID: "car", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-30000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-nov-in", AccountID: "car", TransferAccountID: "chk", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(30000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-dec-out", AccountID: "chk", TransferAccountID: "car", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-30000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-dec-in", AccountID: "car", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(30000), Source: domain.TxnSourceRecurring},
		)
		if poolRollover {
			savePrefs(t, f, `{"budgetRolloverLeftover":true}`)
		}
		return f, api
	}

	dec := budgets.View{From: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)}
	nov := budgets.View{From: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC)}

	t.Run("pooled leftover is zero when limit equals transfer-paid bill", func(t *testing.T) {
		_, api := seedCarHousehold(t, 30000, false, "", true)
		p := page(t, api, dec)
		if p.CarriedIn.Amount != usd(0) {
			t.Errorf("December CarriedIn = %v, want $0", p.CarriedIn.Amount)
		}
	})

	t.Run("pooled leftover is $100 when limit is $400 and $300 paid by transfer", func(t *testing.T) {
		_, api := seedCarHousehold(t, 40000, false, "", true)
		p := page(t, api, dec)
		if p.CarriedIn.Amount != usd(10000) {
			t.Errorf("December CarriedIn = %v, want $100", p.CarriedIn.Amount)
		}
	})

	t.Run("sweep, closing, and openPast are zero for $300 limit and $300 transfer-paid bill", func(t *testing.T) {
		_, api := seedCarHousehold(t, 30000, false, "", false)
		if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "baby", BudgetIDs: []string{"bud-car"}}); err != nil {
			t.Fatal(err)
		}
		lo, err := api.Leftover(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		if lo.Due || lo.Found != usd(0) || lo.Amount != usd(0) {
			t.Errorf("Leftover sweep = %+v, want Due=false Found=$0 Amount=$0", lo)
		}
		cl, err := api.Closing(t.Context(), time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), "")
		if err != nil {
			t.Fatal(err)
		}
		if cl.Left.Amount != usd(0) || cl.OverTotal.Amount != usd(0) {
			t.Errorf("November Closing Left=%v Over=%v, want $0 / $0", cl.Left.Amount, cl.OverTotal.Amount)
		}
		past := page(t, api, nov)
		if past.Opening.Amount.Amount != usd(0) {
			t.Errorf("November openPast Opening.Amount = %v, want $0", past.Opening.Amount.Amount)
		}
	})

	t.Run("sweep, closing, and openPast are $100 for $400 limit and $300 transfer-paid bill", func(t *testing.T) {
		_, api := seedCarHousehold(t, 40000, false, "", false)
		if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "baby", BudgetIDs: []string{"bud-car"}}); err != nil {
			t.Fatal(err)
		}
		lo, err := api.Leftover(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		if !lo.Due || lo.Found != usd(10000) || lo.Amount != usd(10000) {
			t.Errorf("Leftover sweep = %+v, want Due=true Found=$100 Amount=$100", lo)
		}
		cl, err := api.Closing(t.Context(), time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), "")
		if err != nil {
			t.Fatal(err)
		}
		if cl.Left.Amount != usd(10000) {
			t.Errorf("November Closing Left=%v, want $100", cl.Left.Amount)
		}
		past := page(t, api, nov)
		if past.Opening.Amount.Amount != usd(10000) {
			t.Errorf("November openPast Opening.Amount = %v, want $100", past.Opening.Amount.Amount)
		}
	})

	t.Run("rollover and envelope carry stay zero instead of growing every month", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			rollover bool
			method   string
		}{
			{"rollover", true, ""},
			{"envelope", false, "envelope"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, api := seedCarHousehold(t, 30000, tc.rollover, tc.method, false)
				p := page(t, api, dec)
				if len(p.Budgets) != 1 {
					t.Fatalf("got %d budgets, want 1", len(p.Budgets))
				}
				if p.Budgets[0].CarriedIn != usd(0) {
					t.Errorf("%s December CarriedIn = %v, want $0 (Oct and Nov $300 bills were paid by transfer)", tc.name, p.Budgets[0].CarriedIn)
				}
				if p.Budgets[0].Limit != usd(30000) {
					t.Errorf("%s December Limit = %v, want $300", tc.name, p.Budgets[0].Limit)
				}
			})
		}
	})

	t.Run("release cannot wipe out transfer-paid bill room", func(t *testing.T) {
		_, api := seedCarHousehold(t, 30000, false, "", false)
		why, err := api.Why(t.Context(), "bud-car", time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		if why.CanRelease {
			t.Errorf("CanRelease = true when entire $300 limit was paid by transfer, want false")
		}
		if _, err := api.Release(t.Context(), "bud-car", why.Line.Stamp, time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC)); err == nil {
			t.Errorf("Release succeeded when entire $300 limit was paid by transfer, want ProblemNothingLeft")
		}
	})

	t.Run("sample numbers: $1,300 transport with $117.97 spent and $1,100 car payments plus $25 other leaves $107.03", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
		api := budgets.New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
			domain.Category{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
			domain.Category{ID: "cat-other", Name: "Other", Kind: domain.KindExpense},
		)
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
			domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(500000)},
			domain.Account{ID: "car-m", Name: "Marcus Car Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", OwnerID: budgets.Shared},
			domain.Account{ID: "car-p", Name: "Priya Car Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", OwnerID: budgets.Shared},
		)
		kerneltest.Seed(t, f, kernel.Budgets,
			domain.Budget{ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(130000)},
			domain.Budget{ID: "bud-other", Name: "Other", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "cat-other", Period: domain.PeriodMonthly, Limit: usd(10000)},
		)
		kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "baby", Name: "Baby fund", AccountID: "sav", TargetAmount: usd(500000)})
		kerneltest.Seed(t, f, kernel.Recurring,
			domain.Recurring{ID: "rec-carpay-m", Label: "Car payment (Marcus)", Amount: usd(-62000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
			domain.Recurring{ID: "rec-carpay-p", Label: "Car payment (Priya)", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
		)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "tx-nov-1", AccountID: "chk", CategoryID: "cat-other", Date: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), Amount: usd(-7500)},
			domain.Transaction{ID: "tx-nov-gas", AccountID: "chk", CategoryID: "cat-transport", Date: time.Date(2026, time.November, 8, 0, 0, 0, 0, time.UTC), Amount: usd(-11797)},
			domain.Transaction{ID: "tx-nov-cm-out", AccountID: "chk", TransferAccountID: "car-m", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-nov-cm-in", AccountID: "car-m", TransferAccountID: "chk", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(62000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-nov-cp-out", AccountID: "chk", TransferAccountID: "car-p", Date: time.Date(2026, time.November, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-nov-cp-in", AccountID: "car-p", TransferAccountID: "chk", Date: time.Date(2026, time.November, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(48000), Source: domain.TxnSourceRecurring},
		)
		savePrefs(t, f, `{"budgetRolloverLeftover":true}`)
		p := page(t, api, dec)
		// $25.00 + $82.03 = $107.03 (not $1,207.03).
		if p.CarriedIn.Amount != usd(10703) {
			t.Errorf("December CarriedIn = %v, want $107.03", p.CarriedIn.Amount)
		}
		cl, err := api.Closing(t.Context(), time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), "")
		if err != nil {
			t.Fatal(err)
		}
		if cl.Left.Amount != usd(10703) {
			t.Errorf("November Closing Left = %v, want $107.03", cl.Left.Amount)
		}
		savePrefs(t, f, `{"budgetRolloverLeftover":false}`)
		if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "baby", BudgetIDs: []string{"bud-transport"}}); err != nil {
			t.Fatal(err)
		}
		lo, err := api.Leftover(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		if !lo.Due || lo.Found != usd(8203) || lo.Amount != usd(8203) {
			t.Errorf("Leftover sweep for Transportation = %+v, want $82.03 (not $1,182.03)", lo)
		}
	})
}

// Report R7-squad-2-5: Once a bill is paid by transfer and no bills are due,
// standing must never say "short for bills" or "for bills".
func TestTransferPaidBillStandingNeverBlamesBills(t *testing.T) {
	dec := budgets.View{From: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)}

	t.Run("sample Transportation over by $5.14 after $1,100 car payments is OverLimit not ShortForBills", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
		api := budgets.New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
			domain.Category{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
		)
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
			domain.Account{ID: "car-m", Name: "Marcus Car Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", OwnerID: budgets.Shared},
			domain.Account{ID: "car-p", Name: "Priya Car Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", OwnerID: budgets.Shared},
		)
		kerneltest.Seed(t, f, kernel.Budgets,
			domain.Budget{ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(130000)},
		)
		kerneltest.Seed(t, f, kernel.Recurring,
			domain.Recurring{ID: "rec-carpay-m", Label: "Car payment (Marcus)", Amount: usd(-62000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
			domain.Recurring{ID: "rec-carpay-p", Label: "Car payment (Priya)", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
		)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "tx-gas", AccountID: "chk", CategoryID: "cat-transport", Date: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-20514)},
			domain.Transaction{ID: "tx-cm-out", AccountID: "chk", TransferAccountID: "car-m", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-cm-in", AccountID: "car-m", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(62000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-cp-out", AccountID: "chk", TransferAccountID: "car-p", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-cp-in", AccountID: "car-p", TransferAccountID: "chk", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(48000), Source: domain.TxnSourceRecurring},
		)
		p := page(t, api, dec)
		line := p.Budgets[0]
		if line.Standing != budgets.OverLimit || line.By != usd(514) {
			t.Errorf("Transportation standing = %q by %v, want OverLimit by $5.14 (must not blame bills)", line.Standing, line.By)
		}
		for _, c := range p.Concerns {
			if c.Kind == budgets.BillsShort {
				t.Errorf("got BillsShort concern %+v when no bills are due", c)
			}
		}
	})

	t.Run("car budget whose only $300 bill is paid by transfer is UsedUp not ForBills", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
		api := budgets.New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "cat-car", Name: "Car", Kind: domain.KindExpense},
		)
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
			domain.Account{ID: "loan", Name: "Car Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", OwnerID: budgets.Shared},
		)
		kerneltest.Seed(t, f, kernel.Budgets,
			domain.Budget{ID: "bud-car", Name: "Car", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "cat-car", Period: domain.PeriodMonthly, Limit: usd(30000)},
		)
		kerneltest.Seed(t, f, kernel.Recurring,
			domain.Recurring{ID: "rec-car", Label: "Car payment", Amount: usd(-30000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-car", Autopost: true},
		)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "tx-out", AccountID: "chk", TransferAccountID: "loan", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-30000), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-in", AccountID: "loan", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(30000), Source: domain.TxnSourceRecurring},
		)
		billsPaid(t, f)
		p := page(t, api, dec)
		line := p.Budgets[0]
		if line.Standing != budgets.UsedUp {
			t.Errorf("Car standing = %q, want UsedUp (not ForBills)", line.Standing)
		}
	})
}

// Report R7-squad-2-6: "What you usually spend" (Usual and Proposal StartUsual)
// must include recurring bills paid by transfer.
func TestUsualIncludesTransferPaidBills(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
		domain.Category{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "loan", Name: "Car Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(40000)},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec-car", Label: "Car payment", Amount: usd(-30000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tx-oct-gas", AccountID: "chk", CategoryID: "cat-transport", Date: time.Date(2026, time.October, 8, 0, 0, 0, 0, time.UTC), Amount: usd(-5000)},
		domain.Transaction{ID: "tx-oct-out", AccountID: "chk", TransferAccountID: "loan", Date: time.Date(2026, time.October, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-30000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-oct-in", AccountID: "loan", TransferAccountID: "chk", Date: time.Date(2026, time.October, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(30000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-nov-gas", AccountID: "chk", CategoryID: "cat-transport", Date: time.Date(2026, time.November, 8, 0, 0, 0, 0, time.UTC), Amount: usd(-5000)},
		domain.Transaction{ID: "tx-nov-out", AccountID: "chk", TransferAccountID: "loan", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-30000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-nov-in", AccountID: "loan", TransferAccountID: "chk", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(30000), Source: domain.TxnSourceRecurring},
	)

	got, err := api.Usual(t.Context(), budgets.UsualAsk{CategoryIDs: []string{"cat-transport"}, Period: budgets.Monthly})
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || *got != usd(35000) {
		t.Errorf("Usual = %v, want $350.00 ($50 gas + $300 transfer-paid car payment)", got)
	}

	prop, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), Start: budgets.StartUsual})
	if err != nil {
		t.Fatal(err)
	}
	if len(prop.Rows) != 1 || prop.Rows[0].Amount != usd(35000) {
		t.Errorf("StartUsual row = %+v, want Amount $350.00", prop.Rows)
	}
}
