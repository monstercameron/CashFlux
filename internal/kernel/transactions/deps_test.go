// SPDX-License-Identifier: MIT

package transactions

import (
	"slices"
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
		if _, err := b.calendar(View{Time: Time{Kind: ThisMonth}}); err != nil {
			return Page{}, err
		}
		return p, nil
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps failed: %v (calls=%+v)", err, calls)
	}
	seen := make(map[string]kernel.CheckedCall)
	for _, c := range calls {
		if !c.Hit {
			seen[c.Name] = c
		}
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
		"transactions.calendar",
	} {
		if _, ok := seen[name]; !ok {
			t.Errorf("expected cold CheckCachedDeps build for %q, saw %v", name, seen)
		}
	}
	// Every kept answer must read the tables it depends on inside its watched build so losing
	// a dependency from its dep list fails CheckCachedDeps (R7-specialist-10-5).
	requiredReads := map[string][]string{
		"transactions.counter":  {kernel.TxnLinks.Table(), kernel.SettingsTable},
		"transactions.sides":    {kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.SettingsTable},
		"transactions.pairs":    {kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.SettingsTable},
		"transactions.twice":    {kernel.TxnLinks.Table(), kernel.PayeeAliases.Table(), kernel.SettingsTable},
		"transactions.paid":     {kernel.Transactions.Table(), kernel.PayeeAliases.Table()},
		"transactions.habits":   {kernel.Transactions.Table(), kernel.Categories.Table(), kernel.PayeeAliases.Table()},
		"transactions.shops":    {kernel.Transactions.Table(), kernel.PayeeAliases.Table()},
		"transactions.waiting":  {kernel.TxnLinks.Table(), kernel.PayeeAliases.Table(), kernel.Rules.Table()},
		"transactions.calendar": {kernel.TxnLinks.Table(), kernel.Accounts.Table(), kernel.SettingsTable, kernel.SettingValues.Table()},
	}
	for name, tables := range requiredReads {
		for _, table := range tables {
			if !slices.Contains(seen[name].Read, table) {
				t.Errorf("%s did not read %q inside watched build (read=%v)", name, table, seen[name].Read)
			}
		}
	}
}

// Regression test for R7-specialist-10-5: linking a $40 refund to a $100 purchase invalidates
// the cached Page and Calendar answers immediately so they show spent 60.00, in 0.00.
func TestRefundLinkInvalidatesCalendarAndPage(t *testing.T) {
	ctx := t.Context()
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC))
	api := New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "buy", AccountID: "chk", CategoryID: "food", Payee: "Coat", Date: time.Date(2026, 4, 3, 0, 0, 0, 0, time.UTC), Amount: money.New(-10000, "USD")},
		domain.Transaction{ID: "back", AccountID: "chk", CategoryID: "food", Payee: "Coat", Date: time.Date(2026, 4, 9, 0, 0, 0, 0, time.UTC), Amount: money.New(4000, "USD")},
	)
	view := View{Time: Time{Kind: ThisMonth}}
	calBefore, err := api.Calendar(ctx, view)
	if err != nil {
		t.Fatal(err)
	}
	if len(calBefore.Days) != 2 || calBefore.Days[0].Spent.Amount.Amount != 10000 || calBefore.Days[1].In.Amount.Amount != 4000 {
		t.Fatalf("before link calendar = %+v", calBefore.Days)
	}
	if _, err := api.Page(ctx, view); err != nil {
		t.Fatal(err)
	}
	backRefs, err := api.Refs(ctx, []string{"back"})
	if err != nil || len(backRefs) != 1 {
		t.Fatalf("refs = %+v, err=%v", backRefs, err)
	}
	if _, err := api.Link(ctx, Link{Transaction: backRefs[0], Kind: LinkRefund, RecordID: "buy"}); err != nil {
		t.Fatal(err)
	}
	calAfter, err := api.Calendar(ctx, view)
	if err != nil {
		t.Fatal(err)
	}
	if len(calAfter.Days) != 2 || calAfter.Days[0].Spent.Amount.Amount != 6000 || calAfter.Days[1].In.Amount.Amount != 0 {
		t.Fatalf("after refund link calendar stayed stale: %+v", calAfter.Days)
	}
	pageAfter, err := api.Page(ctx, view)
	if err != nil {
		t.Fatal(err)
	}
	if pageAfter.Answer.Spent.Amount.Amount != 6000 || pageAfter.Answer.In.Amount.Amount != 0 {
		t.Fatalf("after refund link page answer stayed stale: spent=%v in=%v", pageAfter.Answer.Spent, pageAfter.Answer.In)
	}
}

func TestCalendarCacheInvalidatesOnChangeUndoAndMember(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "t1", AccountID: "chk", CategoryID: "food", Payee: "Market",
		Date: time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-4200, "USD"),
	})
	view := View{Time: Time{Kind: ThisMonth}}
	c1, err := api.Calendar(ctx, view)
	if err != nil || len(c1.Days) != 1 || c1.Days[0].Spent.Amount.Amount != 4200 {
		t.Fatalf("initial calendar = %+v, err=%v", c1, err)
	}
	// Mutating returned slice must not corrupt cache.
	c1.Days[0].Count = 999
	c1Again, err := api.Calendar(ctx, view)
	if err != nil || c1Again.Days[0].Count != 1 {
		t.Fatalf("cache mutated: %+v, err=%v", c1Again, err)
	}
	// Adding a transaction invalidates the cache.
	receipt, err := api.Add(ctx, Draft{
		ID: "t2", AccountID: "chk", CategoryID: "food", Payee: "Cafe",
		Day: time.Date(2026, time.April, 11, 0, 0, 0, 0, time.UTC), Amount: new(money.New(800, "USD")),
	})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := api.Calendar(ctx, view)
	if err != nil || len(c2.Days) != 2 {
		t.Fatalf("after add calendar = %+v, err=%v", c2, err)
	}
	// Undoing restores the original calendar.
	if _, err := f.Kernel.Undo(ctx, receipt); err != nil {
		t.Fatal(err)
	}
	c3, err := api.Calendar(ctx, view)
	if err != nil || len(c3.Days) != 1 || c3.Days[0].Spent.Amount.Amount != 4200 {
		t.Fatalf("after undo calendar = %+v, err=%v", c3, err)
	}
	// Switching member still returns exact results.
	f.Identity.Become(domain.RoleViewer)
	c4, err := api.Calendar(ctx, view)
	if err != nil || len(c4.Days) != 1 || c4.Days[0].Spent.Amount.Amount != 4200 {
		t.Fatalf("as viewer calendar = %+v, err=%v", c4, err)
	}
}
