// SPDX-License-Identifier: MIT

package accounts_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// longKept is a household with 40 accounts, 10,000 entries in three years and 20 bills.
func longKept(b testing.TB) (*kerneltest.Fixture, accounts.API) {
	b.Helper()
	f := kerneltest.New(b, func(c *kernel.Config) { c.VerifyReads = false })
	all := make([]domain.Account, 40)
	for i := range all {
		id := fmt.Sprintf("a%02d", i)
		if all[i] = asset(id, "Account "+id, domain.TypeChecking); i >= 30 {
			all[i] = debt(id, "Card "+id, domain.TypeCreditCard, domain.LiabilityNegativeOwed)
			all[i].DueDayOfMonth, all[i].MinPayment = 1+i%28, usd(25_00)
		}
	}
	rows := make([]domain.Transaction, 8_000, 10_000) // and 2,000 payments to cards leave the first account
	for i := range rows {
		rows[i] = domain.Transaction{ID: fmt.Sprintf("t%05d", i), AccountID: all[i%len(all)].ID, Date: f.Today().AddDate(0, 0, -i%1100),
			Payee: fmt.Sprintf("Shop %d", i%200), Desc: "Entry", Amount: usd(int64(500 - i%1500)), Source: domain.TxnSourceImported, Cleared: i%2 == 0}
		if i%len(all) >= 30 { // a payment to a card
			rows[i].Amount, rows[i].TransferAccountID, rows[i].Desc = usd(25_00), "a00", "Payment"
			out := rows[i]
			out.ID, out.AccountID, out.TransferAccountID, out.Amount = "o"+out.ID, "a00", rows[i].AccountID, usd(-25_00)
			rows = append(rows, out)
		}
	}
	bills := make([]domain.Recurring, 20)
	for i := range bills {
		bills[i] = domain.Recurring{ID: fmt.Sprintf("r%02d", i), Label: fmt.Sprintf("Shop %d", i), AccountID: all[i].ID, Amount: usd(-int64(1000 + i)),
			Cadence: domain.CadenceMonthly, NextDue: f.Today().AddDate(0, 0, i)}
	}
	kerneltest.Seed(b, f, kernel.Accounts, all...)
	kerneltest.Seed(b, f, kernel.Transactions, rows...)
	kerneltest.Seed(b, f, kernel.Recurring, bills...)
	return f, accounts.New(f.Kernel)
}

// BenchmarkOpen measures what the page asks when it opens and when an account is tapped, with the records read once.
func BenchmarkOpen(b *testing.B) {
	_, api := longKept(b)
	for _, ask := range []struct {
		name string
		run  func(context.Context) error
	}{
		{"page", func(ctx context.Context) error { _, err := api.Page(ctx, accounts.View{}); return err }},
		{"checks", func(ctx context.Context) error { _, err := api.Checks(ctx); return err }},
		{"debts", func(ctx context.Context) error {
			_, err := api.DebtRepairs(ctx, accounts.DebtQuery{Scope: accounts.OpenDebts})
			return err
		}},
		{"account", func(ctx context.Context) error { _, err := api.Details(ctx, "a03", 6); return err }},
	} {
		b.Run(ask.name, func(b *testing.B) {
			for b.Loop() {
				if err := ask.run(b.Context()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkFirstOpen is the same question with nothing read before.
func BenchmarkFirstOpen(b *testing.B) {
	f, _ := longKept(b)
	for b.Loop() {
		k, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
		if err != nil {
			b.Fatal(err)
		}
		if _, err := accounts.New(k).Page(b.Context(), accounts.View{}); err != nil {
			b.Fatal(err)
		}
	}
}

// Which payment is for which due date was worked out again for every account that was tapped, from a copy of every
// transaction of the household. Now the first one that is opened does it for all.
func TestTheNextAccountOpensFromWhatWasRead(t *testing.T) {
	_, api := longKept(t)
	open := func() {
		if _, err := api.Details(t.Context(), "a03", 6); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := api.Details(t.Context(), "a04", 6); err != nil {
		t.Fatal(err)
	}
	if made := testing.AllocsPerRun(5, open); made > 1000 { // it was 7,000, and is about 160
		t.Errorf("opening another account made %.0f things", made)
	}
}

// What an opened account shows is kept for the next one who opens it, so nobody may change it for others.
func TestAnOpenedAccountIsACopy(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, asset("main", "Main", domain.TypeChecking), asset("old", "Old", domain.TypeSavings))
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(900_00), CurrentAmount: usd(5_00),
		Allocations: []domain.GoalAllocation{{AccountID: "main", Amount: usd(5_00)}}})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", AccountID: "main", Amount: usd(-20_00),
		Cadence: domain.CadenceMonthly, NextDue: f.Today().AddDate(0, 0, 3)})
	api := accounts.New(f.Kernel)
	first, err := api.Details(t.Context(), "main", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Ahead) == 0 || len(first.Soon) == 0 || len(first.Aside) != 1 || first.Low == nil {
		t.Fatalf("the household is too simple for this test: %+v", first)
	}
	ahead, soon, aside, low := first.Ahead[0], first.Soon[0], first.Aside[0], *first.Low
	first.Ahead[0].Amount, first.Soon[0].Name, first.Aside[0].Name, first.Low.Cause = usd(1), "x", "x", "x"
	again, err := api.Details(t.Context(), "main", 3)
	if err != nil {
		t.Fatal(err)
	}
	if again.Ahead[0] != ahead || again.Soon[0] != soon || again.Aside[0] != aside || *again.Low != low {
		t.Errorf("the change of one reader is seen by the next: %+v", again)
	}
}
