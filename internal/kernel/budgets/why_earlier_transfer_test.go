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

func TestEarlierPeriodsAndProposalSpentIncludeTransferPaidBills(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
		domain.Category{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
		domain.Category{ID: "cat-car", Name: "Car", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "loan", Name: "Car Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		// $1,300 limit with $1,100 transfer-paid car loan + $250 gas in Oct & Nov -> over every month ($1,350).
		domain.Budget{ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(130000)},
		// $300 limit paid ONLY by transfer ($0 direct spending).
		domain.Budget{ID: "bud-car", Name: "Car", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "cat-car", Period: domain.PeriodMonthly, Limit: usd(30000)},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec-t", Label: "Auto loan", Amount: usd(-110000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
		domain.Recurring{ID: "rec-c", Label: "Car payment", Amount: usd(-30000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-car", Autopost: true},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		// The records have October from its first day on.
		domain.Transaction{ID: "tx-oct-pay", AccountID: "chk", Date: time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC), Amount: usd(300000)},
		domain.Transaction{ID: "tx-oct-gas", AccountID: "chk", CategoryID: "cat-transport", Date: time.Date(2026, time.October, 8, 0, 0, 0, 0, time.UTC), Amount: usd(-25000)},
		domain.Transaction{ID: "tx-oct-t-out", AccountID: "chk", TransferAccountID: "loan", Date: time.Date(2026, time.October, 15, 0, 0, 0, 0, time.UTC), Desc: "Auto loan", Amount: usd(-110000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-oct-t-in", AccountID: "loan", TransferAccountID: "chk", Date: time.Date(2026, time.October, 15, 0, 0, 0, 0, time.UTC), Desc: "Auto loan", Amount: usd(110000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-nov-gas", AccountID: "chk", CategoryID: "cat-transport", Date: time.Date(2026, time.November, 8, 0, 0, 0, 0, time.UTC), Amount: usd(-25000)},
		domain.Transaction{ID: "tx-nov-t-out", AccountID: "chk", TransferAccountID: "loan", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Auto loan", Amount: usd(-110000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-nov-t-in", AccountID: "loan", TransferAccountID: "chk", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Auto loan", Amount: usd(110000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-nov-c-out", AccountID: "chk", TransferAccountID: "loan", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-30000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-nov-c-in", AccountID: "loan", TransferAccountID: "chk", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(30000), Source: domain.TxnSourceRecurring},
	)

	dec27 := time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC)
	why, err := api.Why(t.Context(), "bud-transport", dec27)
	if err != nil {
		t.Fatal(err)
	}
	if len(why.Earlier) < 2 {
		t.Fatalf("Earlier len = %d, want >= 2", len(why.Earlier))
	}
	if why.Earlier[0].Spent != usd(135000) || why.Earlier[0].Left != usd(-5000) {
		t.Errorf("November Earlier = Spent %v Left %v, want $1,350 / -$50", why.Earlier[0].Spent, why.Earlier[0].Left)
	}
	if why.EarlierAverage == nil || *why.EarlierAverage != usd(135000) {
		t.Errorf("EarlierAverage = %v, want $1,350 (must include $1,100 transfer-paid bill)", why.EarlierAverage)
	}
	if !why.OfferUsual {
		t.Errorf("OfferUsual = false, want true for $1,350 average above $1,300 limit")
	}

	whyCar, err := api.Why(t.Context(), "bud-car", dec27)
	if err != nil {
		t.Fatal(err)
	}
	if len(whyCar.Earlier) == 0 || whyCar.Earlier[0].Spent != usd(30000) {
		t.Errorf("transfer-only bud-car Earlier = %+v, want November Spent $300", whyCar.Earlier)
	}

	prop, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), Start: budgets.StartNow})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range prop.Rows {
		switch r.ID {
		case "bud-transport":
			if r.Spent == nil || *r.Spent != usd(135000) {
				t.Errorf("Proposal bud-transport Spent = %v, want $1,350", r.Spent)
			}
		case "bud-car":
			if r.Spent == nil || *r.Spent != usd(30000) {
				t.Errorf("Proposal bud-car Spent = %v, want $300", r.Spent)
			}
		}
	}
}
