// SPDX-License-Identifier: MIT

package tasks

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/tasksuggest"
)

func seedVariedSuggestionsHousehold(t *testing.T, f *kerneltest.Fixture) {
	t.Helper()
	today := f.Today()
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	eur := func(c int64) money.Money { return money.New(c, "EUR") }
	jpy := func(c int64) money.Money { return money.New(c, "JPY") }

	eurRate, err := money.ParseRate("1.1")
	if err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "settings", "app", settings.Settings{
		BaseCurrency: "USD",
		FXRates:      map[string]money.Rate{"EUR": eurRate}, // JPY intentionally missing
	})

	old := today.AddDate(0, -6, 0)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", BalanceAsOf: today},
		domain.Account{ID: "savings", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", BalanceAsOf: old},
		domain.Account{ID: "archived", Name: "Closed Old", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", BalanceAsOf: old, Archived: true},
		domain.Account{ID: "euracct", Name: "Euro Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "EUR", BalanceAsOf: today},
		domain.Account{ID: "jpyacct", Name: "Yen Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "JPY", BalanceAsOf: today},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense},
		domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "gift", Name: "Gift", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-dining", Name: "Dining", CategoryID: "dining", Period: domain.PeriodMonthly, Limit: usd(10000)},
		domain.Budget{ID: "b-groceries", Name: "Groceries", CategoryID: "groceries", Period: domain.PeriodMonthly, Limit: usd(20000), Rollover: true, RolloverStart: today.AddDate(0, -2, 0)},
		domain.Budget{ID: "b-travel", Name: "Travel", CategoryID: "travel", Period: domain.PeriodQuarterly, Limit: usd(5000)},
		domain.Budget{ID: "b-fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodWeekly, Limit: usd(3000)},
		domain.Budget{ID: "b-missing", Name: "Japan Trip", CategoryID: "gift", Period: domain.PeriodMonthly, Limit: jpy(10000)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tx-dining-1", AccountID: "checking", Date: today, Payee: "Bistro", CategoryID: "dining", Amount: usd(-9000)},
		domain.Transaction{ID: "tx-dining-eur", AccountID: "euracct", Date: today, Payee: "Paris Cafe", CategoryID: "dining", Amount: eur(-5000)},
		domain.Transaction{ID: "tx-groceries-1", AccountID: "checking", Date: today, Payee: "Market", CategoryID: "groceries", Amount: usd(-25000)},
		domain.Transaction{ID: "tx-groceries-ref", AccountID: "checking", Date: today, Payee: "Market Refund", CategoryID: "groceries", Amount: usd(10000)},
		domain.Transaction{ID: "tx-split", AccountID: "checking", Date: today, Payee: "MegaStore", CategoryID: "fun", Amount: usd(-8000), Splits: []domain.CategorySplit{
			{CategoryID: "travel", Amount: usd(-6000)},
			{CategoryID: "fun", Amount: usd(-2000)},
		}},
		domain.Transaction{ID: "tx-xfer-a", AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "xg1", Date: today, Amount: usd(-50000)},
		domain.Transaction{ID: "tx-xfer-b", AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "xg1", Date: today, Amount: usd(50000)},
		domain.Transaction{ID: "tx-jpy", AccountID: "jpyacct", Date: today, Payee: "Tokyo", CategoryID: "gift", Amount: jpy(-50000)},
		domain.Transaction{ID: "tx-u1", AccountID: "checking", Date: today, Payee: "Raw 1", Amount: usd(-100)},
		domain.Transaction{ID: "tx-u2", AccountID: "checking", Date: today, Payee: "Raw 2", Amount: usd(-100)},
		domain.Transaction{ID: "tx-u3", AccountID: "checking", Date: today, Payee: "Raw 3", Amount: usd(-100)},
		domain.Transaction{ID: "tx-u4", AccountID: "checking", Date: today, Payee: "Raw 4", Amount: usd(-100)},
		domain.Transaction{ID: "tx-u5", AccountID: "checking", Date: today, Payee: "Raw 5", Amount: usd(-100)},
	)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{
		ID: "link-ref-1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"tx-groceries-1", "tx-groceries-ref"},
	})
}

func scanUnindexed(r kernel.Reader, now time.Time) ([]tasksuggest.Suggestion, error) {
	s, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	accts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	buds, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return nil, err
	}
	in, err := kernelread.Budgets(r, now)
	if err != nil {
		return nil, err
	}
	return tasksuggest.Scan(accts, buds, kernelread.FreshnessWindows(s), in), nil
}

func assertScanParityAndDeps(t *testing.T, f *kerneltest.Fixture, when string) []tasksuggest.Suggestion {
	t.Helper()
	var want []tasksuggest.Suggestion
	for pass := range 2 {
		got, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) ([]tasksuggest.Suggestion, error) {
			var err error
			if want, err = scanUnindexed(r, f.Now()); err != nil {
				return nil, err
			}
			return scanCached(r, f.Now())
		})
		if err != nil {
			t.Fatalf("%s (pass %d): %v", when, pass, err)
		}
		if len(calls) != 1 || calls[0].Name != "tasks.suggestScan" {
			t.Fatalf("%s (pass %d): got cached calls %+v, want 1 tasks.suggestScan", when, pass, calls)
		}
		if len(calls[0].Missing) > 0 {
			t.Fatalf("%s: undeclared deps %v", when, calls[0].Missing)
		}
		if pass == 1 && !calls[0].Hit {
			t.Fatalf("%s: expected cache hit on second read", when)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: cached %+v != unindexed %+v", when, got, want)
		}
		// Mutate returned copy to prove cached slice and Resolve pointers are detached.
		for i := range got {
			got[i].Name = "mutated"
			if got[i].Resolve != nil {
				got[i].Resolve.Condition = "mutated"
			}
		}
	}
	return want
}

func TestSuggestionsScanCacheDepsParityAndInvalidation(t *testing.T) {
	f := kerneltest.New(t)
	seedVariedSuggestionsHousehold(t, f)
	api := New(f.Kernel)

	before := assertScanParityAndDeps(t, f, "initial")
	if len(before) < 3 {
		t.Fatalf("expected stale account, review backlog, and overspent budgets, got %+v", before)
	}

	// Change a transaction (pushes Fun over budget) -> cache must notice.
	receipt, err := f.Kernel.Do(t.Context(), kernel.Command{
		Name: "test.addTxn", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{
				ID: "tx-fun-over", AccountID: "checking", Date: f.Today(), Payee: "Arcade", CategoryID: "fun", Amount: money.New(-5000, "USD"),
			})
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	afterAdd := assertScanParityAndDeps(t, f, "after adding transaction")
	if len(afterAdd) <= len(before) {
		t.Fatalf("expected extra overspent budget suggestion after txn add: before=%d after=%d", len(before), len(afterAdd))
	}

	// Undo -> cache must revert to initial suggestions.
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	afterUndo := assertScanParityAndDeps(t, f, "after undo")
	if !reflect.DeepEqual(afterUndo, before) {
		t.Fatalf("after undo: got %+v, want %+v", afterUndo, before)
	}

	// Task change + suggestion dismissal do not break API filtering even with warm scan cache.
	if _, err := api.DismissSuggestion(t.Context(), "stale:savings"); err != nil {
		t.Fatal(err)
	}
	got, err := api.Suggestions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range got {
		if s.Key == "stale:savings" {
			t.Fatalf("dismissed suggestion still returned: %+v", got)
		}
	}

	// Change of member/actor -> cache must separate entries and match unindexed scan.
	f.Identity.Become(domain.RoleViewer)
	assertScanParityAndDeps(t, f, "as viewer")

	// Day advance across midnight -> key changes and reflects newly stale account.
	f.Clock.Set(f.Now().Add(40 * 24 * time.Hour))
	afterAdvance := assertScanParityAndDeps(t, f, "after 40 days")
	if reflect.DeepEqual(afterAdvance, before) {
		t.Fatalf("expected suggestions to change after 40 days")
	}
}
