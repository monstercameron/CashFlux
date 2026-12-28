// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"context"
	"fmt"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestCopies(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "euro", Name: "Euro", Currency: "EUR"})
	for _, id := range []string{"typed", "filed", "alone"} {
		entry := domain.Transaction{ID: id, AccountID: "euro", Desc: "Shop", Date: day(15), Amount: money.New(-900, "EUR"), Source: domain.TxnSourceManual}
		switch id {
		case "filed":
			entry.Source, entry.SourceDocID = domain.TxnSourceImported, "march"
		case "alone":
			entry.Desc, entry.Date = "Cafe", day(25)
		}
		kerneltest.Seed(t, f, kernel.Transactions, entry)
	}
	copies := read(t, f, kernelread.Copies)
	if len(copies) != 1 || !copies[0].Has("typed") || !copies[0].Has("filed") || !copies[0].Likely || len(kernelread.Open(copies)) != 1 {
		t.Fatalf("got %+v", copies)
	}

	// Somebody says that both are real.
	for id, other := range map[string]string{"typed": "filed", "filed": "typed"} {
		text, err := dedupe.ApartText([]string{other})
		if err != nil {
			t.Fatal(err)
		}
		f.Store.Write(t, "appkv", dedupe.ApartName(id), text)
	}
	copies = read(t, f, kernelread.Copies)
	if len(copies) != 1 || !copies[0].Apart || len(kernelread.Open(copies)) != 0 {
		t.Errorf("got %+v", copies)
	}

	f.Store.Write(t, "appkv", dedupe.ApartName("typed"), "{")
	if _, err := kernel.Query(t.Context(), f.Kernel, kernelread.Copies); err == nil {
		t.Error("a value that cannot be read was passed over")
	}
	f.Store.Write(t, "appkv", dedupe.ApartNamesName("cafe"), "{")
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]string, error) { return kernelread.ApartNames(r, "cafe") }); err == nil {
		t.Error("names that cannot be read were passed over")
	}
	for _, table := range []string{"payeealiases", "recurring", "txnlinks", "accounts", "transactions"} {
		f.Unreadable("a record is damaged")
		f.Store.Write(t, table, "damaged", 7)
		if _, err := kernel.Query(t.Context(), f.Kernel, kernelread.Copies); err == nil {
			t.Errorf("a damaged record of %s was passed over", table)
		}
	}
}

type recurringCounterStore struct {
	kernel.Storage
	recurring atomic.Int64
}

func (s *recurringCounterStore) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if table == kernel.Recurring.Table() {
		s.recurring.Add(1)
	}
	return s.Storage.List(ctx, at, table)
}

func TestCopiesStreamMatchesFullSliceAndCopiesFromSkipsRecurringRead(t *testing.T) {
	f := kerneltest.New(t)
	f.Store.Write(t, "settings", "app", settings.Settings{
		BaseCurrency: "USD",
		FXRates:      currency.Quotes(map[string]float64{"EUR": 1.1}),
	})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		domain.Account{ID: "eur", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "bill1", Label: "Fiberline", Amount: money.New(-7_500, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(10), AccountID: "chk"},
	)
	// Seed a large mixed ledger: unique rows, same-day dupes, near-day dupes, bill+file dupes,
	// paired transfers (both unique and near-duplicate), refunds, splits, EUR rows, and checkpoints.
	txns := []domain.Transaction{
		{ID: "same-1", AccountID: "chk", Payee: "Cafe", Date: day(10), Amount: money.New(-550, "USD"), Source: domain.TxnSourceManual},
		{ID: "same-2", AccountID: "chk", Payee: "Cafe", Date: day(10), Amount: money.New(-550, "USD"), Source: domain.TxnSourceImported, SourceDocID: "d1"},
		{ID: "near-1", AccountID: "eur", Payee: "Bistro", Date: day(11), Amount: money.New(-2_400, "eur"), Source: domain.TxnSourceManual},
		{ID: "near-2", AccountID: "eur", Payee: "Bistro", Date: day(14), Amount: money.New(-2_400, "EUR"), Source: domain.TxnSourceImported, SourceDocID: "d1"},
		{ID: "bill-1", AccountID: "chk", Payee: "Fiberline", Date: day(10), Amount: money.New(-7_500, "USD"), Source: domain.TxnSourceRecurring},
		{ID: "bill-2", AccountID: "chk", Payee: "FIBERLINE INC", Date: day(12), Amount: money.New(-7_500, "USD"), Source: domain.TxnSourceImported, SourceDocID: "d1"},
		{ID: "tr1-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Date: day(5), Amount: money.New(-20_000, "USD")},
		{ID: "tr1-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Date: day(5), Amount: money.New(20_000, "USD")},
		{ID: "tr2-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g2", Date: day(7), Amount: money.New(-20_000, "USD")},
		{ID: "tr2-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g2", Date: day(7), Amount: money.New(20_000, "USD")},
		{ID: "tr3-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g3", Date: day(25), Amount: money.New(-99_000, "USD")},
		{ID: "tr3-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g3", Date: day(25), Amount: money.New(99_000, "USD")},
		{ID: "buy", AccountID: "chk", Payee: "Shop", Date: day(8), Amount: money.New(-12_000, "USD")},
		{ID: "ref", AccountID: "chk", Payee: "Shop", Date: day(9), Amount: money.New(12_000, "USD")},
		{ID: "spl", AccountID: "chk", Payee: "Market", Date: day(15), Amount: money.New(-9_000, "USD"),
			Splits: []domain.CategorySplit{{CategoryID: "a", Amount: money.New(-4_000, "USD")}, {CategoryID: "b", Amount: money.New(-5_000, "USD")}}},
		{ID: "cp", AccountID: "chk", Date: day(1), Amount: money.New(-550, "USD"), BalanceCheckpointAt: day(1)},
	}
	base := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	for i := range 500 {
		txns = append(txns, domain.Transaction{
			ID:        fmt.Sprintf("hist-%04d", i),
			AccountID: "chk",
			Payee:     fmt.Sprintf("Shop %d", i%30),
			Date:      base.AddDate(0, 0, i*2),
			Amount:    money.New(int64(-1000-i*13), "USD"),
		})
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "l-ref", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy", "ref"}},
		domain.TxnLink{ID: "l-bill", Kind: domain.TxnLinkBillMatch, RecurringID: "bill1", OccurrenceDate: day(10), TxnIDs: []string{"bill-1"}},
	)

	got := read(t, f, kernelread.Copies)
	want := read(t, f, func(r kernel.Reader) ([]dedupe.Copies, error) {
		hh, err := kernel.Settings(r)
		if err != nil {
			return nil, err
		}
		all, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return nil, err
		}
		accts, err := kernel.List(r, kernel.Accounts)
		if err != nil {
			return nil, err
		}
		links, err := kernel.List(r, kernel.TxnLinks)
		if err != nil {
			return nil, err
		}
		rec, err := kernel.List(r, kernel.Recurring)
		if err != nil {
			return nil, err
		}
		return kernelread.CopiesFrom(r, all, accts, links, rec, kernelread.Rates(hh))
	})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("streaming Copies mismatch:\n got=%+v\nwant=%+v", got, want)
	}
	if len(got) < 3 {
		t.Fatalf("expected at least 3 duplicate groups, got %d", len(got))
	}

	// Verify CopiesFrom does not re-read the recurring table when recurring is already provided.
	counting := &recurringCounterStore{Storage: f.Store}
	k, err := kernel.New(kernel.Config{Storage: counting, Clock: f.Clock, Identity: f.Identity, VerifyReads: false})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) ([]dedupe.Copies, error) {
		return kernelread.CopiesFrom(r, txns, nil, nil, nil, currency.Rates{Base: "USD"})
	}); err != nil {
		t.Fatal(err)
	}
	if gotReads := counting.recurring.Load(); gotReads != 0 {
		t.Fatalf("CopiesFrom read recurring table %d times, want 0", gotReads)
	}
}

func TestCopiesAvoidsPerBucketSliceAllocs(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	base := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	// 2,400 transactions across 800 distinct repeating amounts (3x each, 30 days apart — not duplicates)
	// plus 2 real same-day duplicate pairs.
	txns := make([]domain.Transaction, 0, 2404)
	for i := range 2400 {
		bucket := i % 800
		occ := i / 800
		txns = append(txns, domain.Transaction{
			ID:        fmt.Sprintf("rep-%04d", i),
			AccountID: "chk",
			Payee:     fmt.Sprintf("Shop %d", bucket%40),
			Date:      base.AddDate(0, 0, occ*30+bucket%20),
			Amount:    money.New(int64(-1000-bucket*7), "USD"),
			Source:    domain.TxnSourceImported,
		})
	}
	txns = append(txns,
		domain.Transaction{ID: "dup-1a", AccountID: "chk", Payee: "Bakery", Date: base.AddDate(0, 0, 5), Amount: money.New(-4250, "USD"), Source: domain.TxnSourceManual},
		domain.Transaction{ID: "dup-1b", AccountID: "chk", Payee: "Bakery", Date: base.AddDate(0, 0, 5), Amount: money.New(-4250, "USD"), Source: domain.TxnSourceImported, SourceDocID: "d1"},
		domain.Transaction{ID: "dup-2a", AccountID: "chk", Payee: "Cafe", Date: base.AddDate(0, 0, 12), Amount: money.New(-975, "USD"), Source: domain.TxnSourceManual},
		domain.Transaction{ID: "dup-2b", AccountID: "chk", Payee: "Cafe", Date: base.AddDate(0, 0, 14), Amount: money.New(-975, "USD"), Source: domain.TxnSourceImported, SourceDocID: "d1"},
	)
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	// Warm the kernel decoded table so we measure Copies work, not initial JSON decoding.
	got := read(t, f, kernelread.Copies)
	want := read(t, f, func(r kernel.Reader) ([]dedupe.Copies, error) {
		hh, err := kernel.Settings(r)
		if err != nil {
			return nil, err
		}
		all, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return nil, err
		}
		accts, err := kernel.List(r, kernel.Accounts)
		if err != nil {
			return nil, err
		}
		return kernelread.CopiesFrom(r, all, accts, nil, nil, kernelread.Rates(hh))
	})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Copies mismatch:\n got=%+v\nwant=%+v", got, want)
	}
	if len(got) != 2 {
		t.Fatalf("got %d duplicate groups, want 2", len(got))
	}

	// Before intrusive linked lists, 800 repeating buckets allocated >1,600 slice objects in copyCandidates alone.
	allocs := testing.AllocsPerRun(5, func() {
		if _, err := kernel.Query(t.Context(), f.Kernel, kernelread.Copies); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("kernelread.Copies allocs on 2,404 txns (800 repeating buckets): %.0f", allocs)
	if allocs > 400 {
		t.Fatalf("kernelread.Copies allocated %.0f objects (want <= 400; per-bucket slice regression)", allocs)
	}
}

// TestKeptCopiesServeEveryPage checks that pages which mention copies share one search, that an answer
// is searched again after each table it depends on changed, and that nobody can change what is kept.
func TestKeptCopiesServeEveryPage(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	entry := func(id string, source domain.TxnSource) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", Payee: "Cafe", Date: day(10), Amount: money.New(-550, "USD"), Source: source}
	}
	kerneltest.Seed(t, f, kernel.Transactions, entry("typed", domain.TxnSourceManual), entry("filed", domain.TxnSourceImported))
	ask := func() (searches int) {
		t.Helper()
		for range 3 {
			got, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, kernelread.KeptCopies)
			if err != nil {
				t.Fatal(err)
			}
			if want := read(t, f, kernelread.Copies); !reflect.DeepEqual(got, want) || len(want) != 1 {
				t.Fatalf("kept %+v, found %+v", got, want)
			}
			got[0].Entries[0].From.ID, got[0].Likely = "changed", false
			for _, call := range calls {
				if call.Name == "kernelread.copies" && !call.Hit {
					searches++
				}
			}
		}
		return searches
	}
	if n := ask(); n != 1 {
		t.Fatalf("searched %d times for three pages, want once", n)
	}
	changes := map[string]func(){
		"transactions": func() { kerneltest.Seed(t, f, kernel.Transactions, entry("other", domain.TxnSourceManual)) },
		"accounts": func() {
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"})
		},
		"links": func() {
			kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "l", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"typed", "x"}})
		},
		"recurring": func() {
			kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "bill", Label: "Cafe", Amount: money.New(-550, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(10)})
		},
		"aliases": func() {
			kerneltest.Seed(t, f, kernel.PayeeAliases, domain.PayeeAlias{ID: "a", RawPayee: "Cafe", Display: "The Cafe"})
		},
	}
	for name, change := range changes {
		change()
		if n := ask(); n != 1 {
			t.Errorf("searched %d times after a change to %s, want once", n, name)
		}
	}
}
