// SPDX-License-Identifier: MIT

package saving

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func legacyEveryday(b Book) (*money.Money, error) {
	if !b.Month.Known() {
		return nil, nil
	}
	paid, names := map[string]bool{}, map[string]bool{}
	for id := range b.Taken {
		paid[id] = true
	}
	for _, item := range b.Items {
		if name := plain(item.Label); name != "" && item.Amount.IsNegative() {
			names[name] = true
		}
	}
	rest := slices.Clone(b.netted)
	for i, t := range rest {
		if paid[t.ID] || t.Source == domain.TxnSourceRecurring || names[plain(t.Payee)] || names[plain(t.Desc)] {
			rest[i].Amount, rest[i].Splits = money.Zero(t.Amount.Currency), nil
		}
	}
	month, err := cashflow.Typical(rest, b.Accounts, b.Rates, b.Today, usualMonths, cashflow.Cards{})
	if err != nil {
		return nil, err
	}
	return &month.Spending, nil
}

func TestEverydayWindowMatchesLegacyClone(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	f := kerneltest.New(t)
	f.Clock.Set(now)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.2})})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5000_00, "USD")},
		domain.Account{ID: "eur-a", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
		domain.Account{ID: "gbp-a", Name: "Pound", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "GBP"},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(1000_00, "USD")},
		domain.Account{ID: "arch", Name: "Archived", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", Archived: true},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rent", Label: "Rent", AccountID: "chk", Amount: money.New(-1500_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: d(2026, 7, 1)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		// First whole month (March 2026) has ONLY a bill payment; must still count as whole month!
		domain.Transaction{ID: "old-bill", AccountID: "chk", Date: d(2026, 3, 1), Payee: "Rent", Amount: money.New(-1500_00, "USD"), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "apr-inc", AccountID: "chk", Date: d(2026, 4, 1), Payee: "Salary", Amount: money.New(4000_00, "USD")},
		domain.Transaction{ID: "apr-food", AccountID: "chk", Date: d(2026, 4, 10), Payee: "Groceries", Amount: money.New(-200_00, "USD"), Splits: []domain.CategorySplit{{CategoryID: "c1", Amount: money.New(-120_00, "USD")}, {CategoryID: "c2", Amount: money.New(-80_00, "USD")}}},
		domain.Transaction{ID: "apr-eur", AccountID: "eur-a", Date: d(2026, 4, 12), Payee: "Cafe", Amount: money.New(-50_00, "EUR")},
		domain.Transaction{ID: "apr-gbp", AccountID: "gbp-a", Date: d(2026, 4, 12), Payee: "NoRate", Amount: money.New(-30_00, "GBP")},
		domain.Transaction{ID: "apr-tr1", AccountID: "chk", Date: d(2026, 4, 15), Amount: money.New(-300_00, "USD"), TransferAccountID: "sav", TransferGroupID: "g1"},
		domain.Transaction{ID: "apr-tr2", AccountID: "sav", Date: d(2026, 4, 15), Amount: money.New(300_00, "USD"), TransferAccountID: "chk", TransferGroupID: "g1"},
		domain.Transaction{ID: "may-buy", AccountID: "chk", Date: d(2026, 5, 5), Payee: "Store", Amount: money.New(-100_00, "USD")},
		domain.Transaction{ID: "may-ref", AccountID: "chk", Date: d(2026, 5, 8), Payee: "Store", Amount: money.New(40_00, "USD")},
		domain.Transaction{ID: "may-rent", AccountID: "chk", Date: d(2026, 5, 1), Payee: "Rent", Amount: money.New(-1500_00, "USD")},
		domain.Transaction{ID: "may-arch", AccountID: "arch", Date: d(2026, 5, 20), Payee: "ArchFee", Amount: money.New(-15_00, "USD")},
		domain.Transaction{ID: "jun-fut", AccountID: "chk", Date: d(2026, 6, 25), Payee: "Future", Amount: money.New(-999_00, "USD")},
	)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "ref1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"may-buy", "may-ref"}},
	)
	b, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (Book, error) { return Read(r, now) })
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	got, err := b.Everyday()
	if err != nil {
		t.Fatalf("Everyday: %v", err)
	}
	want, err := legacyEveryday(b)
	if err != nil {
		t.Fatalf("legacyEveryday: %v", err)
	}
	if (got == nil) != (want == nil) || (got != nil && *got != *want) {
		t.Fatalf("Everyday mismatch: got %v, want %v", got, want)
	}
}
