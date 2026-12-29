// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestDashboardBudgetsCountTransferPaidBills verifies Home agrees with Budgets when a budget's
// recurring bills are paid by outgoing transfers (such as car loan payments under Transportation).
func TestDashboardBudgetsCountTransferPaidBills(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	api := dashboard.New(f.Kernel)

	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
		domain.Category{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		domain.Account{ID: "car-m", Name: "Marcus Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: domain.GroupOwnerID},
		domain.Account{ID: "car-p", Name: "Priya Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: domain.GroupOwnerID},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(130000)},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec-carpay-m", Label: "Car payment (Marcus)", Amount: usd(-62000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
		domain.Recurring{ID: "rec-carpay-p", Label: "Car payment (Priya)", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tx-gas", AccountID: "chk", CategoryID: "cat-transport", Date: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), Payee: "Chevron", Amount: usd(-20514)},
		domain.Transaction{ID: "tx-cm-out", AccountID: "chk", TransferAccountID: "car-m", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cm-in", AccountID: "car-m", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(62000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cp-out", AccountID: "chk", TransferAccountID: "car-p", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cp-in", AccountID: "car-p", TransferAccountID: "chk", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(48000), Source: domain.TxnSourceRecurring},
	)

	page := home(t, api, "", dashboard.TileBudgets)
	b := page.Tiles.Budgets
	if b == nil {
		t.Fatalf("expected Budgets tile")
	}
	if b.Over != 1 {
		t.Errorf("Budgets.Over = %d, want 1 ($205.14 gas + $1,100 car loan transfers = $1,305.14 > $1,300 limit)", b.Over)
	}
	if len(b.Rows) != 1 {
		t.Fatalf("len(Budgets.Rows) = %d, want 1", len(b.Rows))
	}
	row := b.Rows[0]
	if row.State != budgeting.StateOver || row.Spent != usd(130514) || row.Lacking != usd(514) {
		t.Errorf("Transportation row = {State:%v Spent:%v Lacking:%v}, want {over $1,305.14 $5.14}", row.State, row.Spent, row.Lacking)
	}
	var foundNeed bool
	for _, n := range page.Needs {
		if n.Kind == dashboard.NeedOver && n.RecordID == "bud-transport" {
			foundNeed = true
			if n.Amount != usd(514) {
				t.Errorf("NeedOver amount = %v, want $5.14", n.Amount)
			}
		}
	}
	if !foundNeed {
		t.Errorf("expected NeedOver for bud-transport in Needs: %+v", page.Needs)
	}

	// Raise limit to $1,500 so $1,305.14 (87%) puts the budget in StateNear, not StateOver.
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(150000)},
	)
	nearPage := home(t, api, "", dashboard.TileBudgets)
	// Without billmatch links, Budgets reports the two recurring bills as still due (short-for-bills), so Home counts Look: 1.
	if nb := nearPage.Tiles.Budgets; nb.Over != 0 || nb.Look != 1 || nb.Near != 0 || nb.Rows[0].State != budgeting.StateNear {
		t.Errorf("near-limit transfer budget = %+v, want {Over:0 Look:1 Near:0 State:near}", nb)
	}
}
