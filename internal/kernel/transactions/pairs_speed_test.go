// SPDX-License-Identifier: MIT

package transactions

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

func TestScanUnlinkedWindowPrunesAndMatchesTenYears(t *testing.T) {
	// 1. Exact parity on TenYears(3000).
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Clock.Set(lastDay)
	f.Broken("TenYears includes intentional split/orphan edge cases", integrity.CheckSplitSum, integrity.CheckTransferOrphan)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "savings", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed},
		domain.Account{ID: "euro", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
		domain.Account{ID: "swiss", Name: "Swiss", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "CHF"},
		domain.Account{ID: "old", Name: "Old", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	all, links := TenYears(3000)
	kerneltest.Seed(t, f, kernel.Transactions, all...)
	kerneltest.Seed(t, f, kernel.TxnLinks, links...)
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		got, err := scanUnlinked(r)
		if err != nil {
			return 0, err
		}
		b, err := readBooks(r, f.Kernel.Now())
		if err != nil {
			return 0, err
		}
		txns, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return 0, err
		}
		sides := transferpair.NewSides(txns, b.rates, b.accounts...)
		want := transferpair.FindUnlinked(txns, sides, b.accounts)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("TenYears(3000) scanUnlinked mismatch:\n got orphans=%d maybe=%d\nwant orphans=%d maybe=%d",
				len(got.Orphans), len(got.Maybe), len(want.Orphans), len(want.Maybe))
		}
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Work count: 2,000 transactions across 10 years sharing recurring amounts on two accounts
	//    (always > 4 days apart) plus 1 real unflagged transfer pair within 2 days.
	//    Without window pruning, all 2,000 rows enter candidates and transferpair.FindUnlinked.
	f2 := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	kerneltest.Seed(t, f2, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
	)
	base := time.Date(2016, time.January, 1, 0, 0, 0, 0, time.UTC)
	txns := make([]domain.Transaction, 0, 2002)
	for i := range 2000 {
		amt := int64(5_000 + (i%50)*100)
		acc, signed := "chk", -amt
		if i%2 == 1 {
			acc, signed = "sav", amt
		}
		// Space occurrences of the same amount by 30+ days so none fall inside transferpair.Window.
		txns = append(txns, domain.Transaction{
			ID:        fmt.Sprintf("hist-%04d", i),
			AccountID: acc,
			Payee:     "Recurring",
			Date:      base.AddDate(0, 0, (i/50)*30+(i%2)*15),
			Amount:    money.New(signed, "USD"),
		})
	}
	txns = append(txns,
		domain.Transaction{ID: "real-out", AccountID: "chk", Payee: "Move", Date: base.AddDate(9, 0, 1), Amount: money.New(-77_700, "USD")},
		domain.Transaction{ID: "real-in", AccountID: "sav", Payee: "Move", Date: base.AddDate(9, 0, 3), Amount: money.New(77_700, "USD")},
	)
	kerneltest.Seed(t, f2, kernel.Transactions, txns...)
	// Warm decoded table.
	var got transferpair.Unlinked
	if _, err := kernel.Query(t.Context(), f2.Kernel, func(r kernel.Reader) (int, error) {
		var err error
		got, err = scanUnlinked(r)
		return 0, err
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Maybe["real-out"]; !ok || len(got.Maybe) != 1 {
		t.Fatalf("expected only real-out in Maybe, got %+v", got.Maybe)
	}
	allocs := testing.AllocsPerRun(5, func() {
		if _, err := kernel.Query(t.Context(), f2.Kernel, func(r kernel.Reader) (int, error) {
			_, err := scanUnlinked(r)
			return 0, err
		}); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("scanUnlinked allocs on 2,002 cross-account same-amount txns: %.0f", allocs)
	if allocs > 120 {
		t.Fatalf("scanUnlinked allocated %.0f objects (want <= 120; window pruning regression)", allocs)
	}
}
