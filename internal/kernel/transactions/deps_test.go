// SPDX-License-Identifier: MIT

package transactions

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTransactionsCachedDeps(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
	f := kerneltest.New(t)
	f.Clock.Set(now)
	svc := New(f.Kernel).(service)

	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(50_000, "USD")},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Members,
		domain.Member{ID: "m1", Name: "Pat", Role: domain.RoleOwner},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "t1", AccountID: "chk", CategoryID: "food", Payee: "Market", Desc: "Market",
			Date: time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-4200, "USD"),
			Source: domain.TxnSourceManual,
		},
		domain.Transaction{
			ID: "t2", AccountID: "chk", CategoryID: "food", Payee: "Market", Desc: "Market",
			Date: time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-4200, "USD"),
			Source: domain.TxnSourceImported, SourceDocID: "doc1",
		},
		domain.Transaction{
			ID: "t3", AccountID: "chk", Payee: "Transfer",
			Date: time.Date(2026, time.April, 11, 0, 0, 0, 0, time.UTC), Amount: money.New(-1000, "USD"),
			TransferAccountID: "sav",
		},
		domain.Transaction{
			ID: "t4", AccountID: "sav", Payee: "Transfer",
			Date: time.Date(2026, time.April, 11, 0, 0, 0, 0, time.UTC), Amount: money.New(1000, "USD"),
			TransferAccountID: "chk",
		},
		domain.Transaction{
			ID: "t5", AccountID: "chk", Payee: "Market", Desc: "Market",
			Date: time.Date(2026, time.April, 12, 0, 0, 0, 0, time.UTC), Amount: money.New(-1500, "USD"),
			Source: domain.TxnSourceManual,
		},
	)

	_, calls, err := kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) (Page, error) {
		b, err := readBooks(r, f.Kernel.Now())
		if err != nil {
			return Page{}, err
		}
		p, err := b.page(View{Time: Time{Kind: ThisMonth}}, svc.canEdit())
		if err != nil {
			return Page{}, err
		}
		if _, err := b.details("t1", svc.canEdit()); err != nil {
			return Page{}, err
		}
		return p, nil
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps failed: %v (calls=%+v)", err, calls)
	}
	seen := make(map[string]bool)
	for _, c := range calls {
		seen[c.Name] = true
		if len(c.Missing) > 0 {
			t.Errorf("%s missing declared deps %v (read=%v declared=%v)", c.Name, c.Missing, c.Read, c.Declared)
		}
	}
	for _, name := range []string{
		"transactions.counter",
		"transactions.sides",
		"transactions.pairs",
		"transactions.twice",
		"transactions.paid",
		"transactions.habits",
		"transactions.shops",
		"transactions.waiting",
		"transactions.choices",
	} {
		if !seen[name] {
			t.Errorf("expected CheckCachedDeps to exercise %q, saw %v", name, seen)
		}
	}
}
