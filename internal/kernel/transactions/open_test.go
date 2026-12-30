// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"fmt"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

type tableCountingStore struct {
	kernel.Storage
	txns         atomic.Int64
	institutions atomic.Int64
	budgets      atomic.Int64
	events       atomic.Int64
}

func (c *tableCountingStore) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	switch table {
	case kernel.Transactions.Table():
		c.txns.Add(1)
	case kernel.Institutions.Table():
		c.institutions.Add(1)
	case kernel.Budgets.Table():
		c.budgets.Add(1)
	case kernel.Events.Table():
		c.events.Add(1)
	}
	return c.Storage.List(ctx, at, table)
}

func seedMixedHousehold(t testing.TB) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Clock.Set(time.Date(2026, time.March, 15, 12, 0, 0, 0, time.UTC))
	f.Store.Write(t, "settings", "app", settings.Settings{
		BaseCurrency: "USD",
		FXRates:      currency.Quotes(map[string]float64{"EUR": 1.1}),
	})
	kerneltest.Seed(t, f, kernel.Members,
		domain.Member{ID: "m1", Name: "Alex", Role: domain.RoleOwner},
		domain.Member{ID: "m2", Name: "Sam", Role: domain.RoleOwner},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", OwnerID: "m1", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_000, "USD")},
		domain.Account{ID: "sav", Name: "Savings", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
		domain.Account{ID: "eur", Name: "Euro Card", OwnerID: "m2", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "EUR", LiabilitySign: domain.LiabilityNegativeOwed},
		domain.Account{ID: "chf", Name: "Swiss", OwnerID: "m1", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "CHF"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "dine", Name: "Dining", Kind: domain.KindExpense, ParentID: "food"},
		domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome},
	)
	kerneltest.Seed(t, f, kernel.Institutions, domain.Institution{ID: "bank1", Name: "First Bank"})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "bud1", Name: "Groceries", CategoryID: "food", Limit: money.New(50_000, "USD")})
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "ev1", Name: "Trip"})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "rec1", Label: "Fiberline", Amount: money.New(-7_500, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.March, 20, 0, 0, 0, 0, time.UTC), AccountID: "chk"})

	// Cross-month transfer (Feb 28 -> Mar 1), same-month transfer, refund pair, split, foreign,
	// unrated currency, uncategorized, and 1,200 historical rows across 4 years.
	txns := []domain.Transaction{
		{ID: "xm-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "xm", Date: time.Date(2026, time.February, 28, 0, 0, 0, 0, time.UTC), Amount: money.New(-15_000, "USD"), Payee: "Transfer"},
		{ID: "xm-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "xm", Date: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(15_000, "USD"), Payee: "Transfer"},
		{ID: "sm-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "sm", Date: time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-8_000, "USD"), Payee: "Transfer"},
		{ID: "sm-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "sm", Date: time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(8_000, "USD"), Payee: "Transfer"},
		{ID: "buy1", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.March, 3, 0, 0, 0, 0, time.UTC), Amount: money.New(-12_000, "USD"), Payee: "Market", Tags: []string{"home"}},
		{ID: "ref1", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.March, 6, 0, 0, 0, 0, time.UTC), Amount: money.New(3_000, "USD"), Payee: "Market"},
		{ID: "spl1", AccountID: "chk", Date: time.Date(2026, time.March, 7, 0, 0, 0, 0, time.UTC), Amount: money.New(-9_000, "USD"), Payee: "Depot", MemberIDs: []string{"m1", "m2"},
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-6_000, "USD")}, {CategoryID: "dine", Amount: money.New(-3_000, "USD")}}},
		{ID: "eur1", AccountID: "eur", CategoryID: "dine", Date: time.Date(2026, time.March, 8, 0, 0, 0, 0, time.UTC), Amount: money.New(-4_500, "EUR"), Payee: "Bistro"},
		{ID: "chf1", AccountID: "chf", CategoryID: "food", Date: time.Date(2026, time.March, 9, 0, 0, 0, 0, time.UTC), Amount: money.New(-2_500, "CHF"), Payee: "Alpine"},
		{ID: "unc1", AccountID: "chk", Date: time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-3_300, "USD"), Payee: "Mystery Shop"},
		{ID: "sal1", AccountID: "chk", CategoryID: "pay", Date: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(300_000, "USD"), Payee: "Employer"},
	}
	for i := range 1200 {
		cat := "food"
		if i%11 == 0 {
			cat = ""
		}
		txns = append(txns, domain.Transaction{
			ID:         fmt.Sprintf("hist-%04d", i),
			AccountID:  "chk",
			CategoryID: cat,
			Date:       time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(i + 1)),
			Amount:     money.New(int64(-500-i%2000), "USD"),
			Payee:      fmt.Sprintf("Shop %d", i%30),
			Desc:       fmt.Sprintf("Shop %d", i%30),
		})
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "lnk-ref", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy1", "ref1"}},
		domain.TxnLink{ID: "lnk-ev", Kind: domain.TxnLinkEventTxn, EventID: "ev1", TxnIDs: []string{"eur1"}},
	)
	kerneltest.Seed(t, f, kernel.SharedExpenses,
		domain.SharedExpense{ID: "se1", TransactionID: "spl1", Desc: "Shared groceries", Date: time.Date(2026, time.March, 7, 0, 0, 0, 0, time.UTC), PayerID: "m1",
			Shares: []domain.SharedExpenseShare{{MemberID: "m1", Amount: money.New(4_500, "USD")}, {MemberID: "m2", Amount: money.New(4_500, "USD")}}},
	)
	return f
}

func TestPageWithStripParity(t *testing.T) {
	f := seedMixedHousehold(t)
	svc := New(f.Kernel).(service)
	ctx := t.Context()

	views := []View{
		{Time: Time{Kind: ThisMonth}, Limit: 25},
		{Time: Time{Kind: Month, From: time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC)}, Limit: 25},
		{Time: Time{Kind: ThisMonth}, AccountIDs: []string{"chk"}, Limit: 25},
		{Time: Time{Kind: ThisMonth}, CategoryIDs: []string{"food"}, Limit: 25},
	}
	for i, view := range views {
		wantPage, err := svc.Page(ctx, view)
		if err != nil {
			t.Fatalf("case %d Page: %v", i, err)
		}
		wantCal, err := svc.Calendar(ctx, view)
		if err != nil {
			t.Fatalf("case %d Calendar: %v", i, err)
		}
		gotPage, gotCal, err := svc.PageWithStrip(ctx, view, true, true)
		if err != nil {
			t.Fatalf("case %d PageWithStrip: %v", i, err)
		}
		gotChoices, err := svc.FilterChoices(ctx)
		if err != nil {
			t.Fatalf("case %d FilterChoices: %v", i, err)
		}
		gotPage.Choices = gotChoices
		if !reflect.DeepEqual(gotPage, wantPage) {
			t.Fatalf("case %d Page mismatch:\n got=%+v\nwant=%+v", i, gotPage, wantPage)
		}
		if !reflect.DeepEqual(gotCal, wantCal) {
			t.Fatalf("case %d Calendar mismatch:\n got=%+v\nwant=%+v", i, gotCal, wantCal)
		}
	}
	// Also cover withStrip=false (all days / search) and withStrip=true when f.days.to is zero.
	for _, view := range []View{
		{Time: Time{Kind: AllDays}, Limit: 25},
		{Time: Time{Kind: ThisMonth}, Search: "Market", Limit: 25},
	} {
		want, err := svc.Page(ctx, view)
		if err != nil {
			t.Fatalf("Page(%+v): %v", view, err)
		}
		got, _, err := svc.PageWithStrip(ctx, view, false, false)
		if err != nil {
			t.Fatalf("PageWithStrip(%+v): %v", view, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("withStrip=false mismatch for %+v", view)
		}
	}
	// Open-ended Days range with withStrip=true falls back to today for the month strip.
	openRange := View{Time: Time{Kind: Days, From: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)}, Limit: 25}
	wantCal, err := svc.Calendar(ctx, openRange)
	if err != nil {
		t.Fatal(err)
	}
	_, gotCal, err := svc.PageWithStrip(ctx, openRange, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotCal, wantCal) {
		t.Fatalf("open-ended strip mismatch:\n got=%+v\nwant=%+v", gotCal, wantCal)
	}
}

func TestPageWithStripSkipsChoicesTablesOnColdOpen(t *testing.T) {
	f := seedMixedHousehold(t)
	counting := &tableCountingStore{Storage: f.Store}
	k, err := kernel.New(kernel.Config{Storage: counting, Clock: f.Clock, Identity: f.Identity, VerifyReads: false})
	if err != nil {
		t.Fatal(err)
	}
	svc := New(k).(service)
	p, cal, err := svc.PageWithStrip(t.Context(), View{Time: Time{Kind: ThisMonth}, Limit: 25}, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if p.Count == 0 || len(cal.Days) == 0 {
		t.Fatalf("expected populated month page and strip, got count=%d days=%d", p.Count, len(cal.Days))
	}
	if got := counting.txns.Load(); got != 1 {
		t.Fatalf("transactions table read %d times, want 1", got)
	}
	if counting.institutions.Load() != 0 || counting.budgets.Load() != 0 || counting.events.Load() != 0 {
		t.Fatalf("cold unfiltered open read filter-only tables: institutions=%d budgets=%d events=%d",
			counting.institutions.Load(), counting.budgets.Load(), counting.events.Load())
	}
}

func TestUnlinkedStreamMatchesFullFindUnlinked(t *testing.T) {
	// Case 1: mixed household with transfers, multi-account matches, and orphan transfer.
	f := seedMixedHousehold(t)
	f.Broken("intentionally seeds an orphan transfer to test unlinked matching", integrity.CheckTransferOrphan)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "orp1", AccountID: "chk", TransferAccountID: "sav", Date: time.Date(2026, time.March, 11, 0, 0, 0, 0, time.UTC), Amount: money.New(-7_777, "USD"), Payee: "Orphan"},
		domain.Transaction{ID: "uf-out", AccountID: "chk", Date: time.Date(2026, time.March, 12, 0, 0, 0, 0, time.UTC), Amount: money.New(-11_111, "USD"), Payee: "Bank move"},
		domain.Transaction{ID: "uf-in", AccountID: "sav", Date: time.Date(2026, time.March, 12, 0, 0, 0, 0, time.UTC), Amount: money.New(11_111, "USD"), Payee: "Bank move"},
	)
	check := func(t *testing.T, f *kerneltest.Fixture) {
		t.Helper()
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
			b, err := readBooks(r, f.Kernel.Now())
			if err != nil {
				return 0, err
			}
			got, err := b.unlinked()
			if err != nil {
				return 0, err
			}
			all, err := kernel.List(r, kernel.Transactions)
			if err != nil {
				return 0, err
			}
			sides := transferpair.NewSides(all, b.rates, b.accounts...)
			want := transferpair.FindUnlinked(all, sides, b.accounts)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("unlinked mismatch:\n got=%+v\nwant=%+v", got, want)
			}
			return 0, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	check(t, f)

	// Case 2: household with an orphan transfer and no multi-account duplicate amounts.
	f2 := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f2.Broken("intentionally seeds an orphan transfer to test unlinked matching", integrity.CheckTransferOrphan)
	kerneltest.Seed(t, f2, kernel.Accounts,
		domain.Account{ID: "a1", Name: "A1", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "a2", Name: "A2", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
	)
	kerneltest.Seed(t, f2, kernel.Transactions,
		domain.Transaction{ID: "orp-only", AccountID: "a1", TransferAccountID: "a2", Date: time.Date(2026, time.March, 2, 0, 0, 0, 0, time.UTC), Amount: money.New(-5_000, "USD")},
		domain.Transaction{ID: "normal", AccountID: "a1", CategoryID: "food", Date: time.Date(2026, time.March, 3, 0, 0, 0, 0, time.UTC), Amount: money.New(-1_200, "USD")},
	)
	check(t, f2)
}

func TestSettledFastPathMatchesTier(t *testing.T) {
	f := seedMixedHousehold(t)
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		b, err := readBooks(r, f.Kernel.Now())
		if err != nil {
			return 0, err
		}
		cases := []struct {
			name        string
			txn         domain.Transaction
			wantSettled bool
		}{
			{"plain", domain.Transaction{ID: "p1", AccountID: "chk", CategoryID: "food", Amount: money.New(-100, "USD")}, true},
			{"normal tag", domain.Transaction{ID: "p2", AccountID: "chk", CategoryID: "food", Tags: []string{"business"}, Amount: money.New(-100, "USD")}, true},
			{"review tag", domain.Transaction{ID: "p3", AccountID: "chk", CategoryID: "food", Tags: []string{"business", reviewqueue.ReviewTag}, Amount: money.New(-100, "USD")}, false},
			{"reconciled split", domain.Transaction{ID: "p4", AccountID: "chk", Amount: money.New(-300, "USD"), Splits: []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-100, "USD")}, {CategoryID: "dine", Amount: money.New(-200, "USD")}}}, true},
			{"unbalanced split", domain.Transaction{ID: "p5", AccountID: "chk", Amount: money.New(-300, "USD"), Splits: []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-100, "USD")}}}, false},
			{"uncategorized split", domain.Transaction{ID: "p6", AccountID: "chk", Amount: money.New(-300, "USD"), Splits: []domain.CategorySplit{{CategoryID: "", Amount: money.New(-300, "USD")}}}, false},
			{"transfer", domain.Transaction{ID: "p7", AccountID: "chk", TransferAccountID: "sav", Amount: money.New(-100, "USD")}, false},
		}
		for _, tc := range cases {
			got := b.settled(&tc.txn)
			if got != tc.wantSettled {
				t.Errorf("%s: settled=%v, want %v", tc.name, got, tc.wantSettled)
			}
			if got {
				tier, err := b.tier(tc.txn)
				if err != nil || tier != "" {
					t.Errorf("%s: settled=true but tier=%q err=%v", tc.name, tier, err)
				}
			}
		}
		return 0, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func BenchmarkOpenCombinedCold(b *testing.B) {
	f := seedMixedHousehold(b)
	view := View{Time: Time{Kind: ThisMonth}, Limit: 25}
	fresh := func(b *testing.B) service {
		b.StopTimer()
		defer b.StartTimer()
		k, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
		if err != nil {
			b.Fatal(err)
		}
		if _, err := kernel.Query(b.Context(), k, func(r kernel.Reader) (int, error) {
			l, err := kernel.List(r, kernel.Transactions)
			return len(l), err
		}); err != nil {
			b.Fatal(err)
		}
		return New(k).(service)
	}
	b.Run("Page+Calendar", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			svc := fresh(b)
			if _, err := svc.Page(b.Context(), view); err != nil {
				b.Fatal(err)
			}
			if _, err := svc.Calendar(b.Context(), view); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("PageWithStrip", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			svc := fresh(b)
			if _, _, err := svc.PageWithStrip(b.Context(), view, true, true); err != nil {
				b.Fatal(err)
			}
		}
	})
}
