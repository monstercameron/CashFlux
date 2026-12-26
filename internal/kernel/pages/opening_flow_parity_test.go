// SPDX-License-Identifier: MIT

package pages

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestOpeningFlowRecordsMatchesFullRecords(t *testing.T) {
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	d := func(day int) time.Time { return time.Date(2026, 6, day, 0, 0, 0, 0, time.UTC) }
	today := d(20)

	run := func(t *testing.T, custom []domain.Molecule, text string) (Opening, Opening) {
		t.Helper()
		f := kerneltest.New(t)
		f.Clock.Set(now)
		if _, err := f.Do(t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.2})})
		}}); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
			domain.Account{ID: "eur-a", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
			domain.Account{ID: "gbp-a", Name: "Pound", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "GBP"},
		)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "inc", AccountID: "chk", Date: d(1), Amount: money.New(5000_00, "USD")},
			domain.Transaction{ID: "exp", AccountID: "chk", Date: d(5), Amount: money.New(-1000_00, "USD")},
			domain.Transaction{ID: "eur", AccountID: "eur-a", Date: d(6), Amount: money.New(-100_00, "EUR")},
			domain.Transaction{ID: "gbp", AccountID: "gbp-a", Date: d(7), Amount: money.New(-50_00, "GBP")},
		)
		if len(custom) > 0 {
			kerneltest.Seed(t, f, kernel.Molecules, custom...)
		}
		var got, want Opening
		if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
			var err error
			if got, err = opening(r, now, today, text); err != nil {
				return struct{}{}, err
			}
			// Compare with full-records path by passing a sentinel empty call to readBook.
			b, err := readBook(r, now, today)
			if err != nil {
				return struct{}{}, err
			}
			want = Opening{State: Ready}
			v, missing, err := b.value("cashflow_net")
			if err != nil {
				return struct{}{}, err
			}
			want.Words = []Words{{Value: v}}
			want.Missing = missing
			return struct{}{}, nil
		}); err != nil {
			t.Fatal(err)
		}
		return got, want
	}

	got, want := run(t, nil, "{{cashflow_net}}")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("flow-only mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
	got, want = run(t, []domain.Molecule{{Name: "cashflow_net", Title: "Custom", Formula: "(income - expense) * 3"}}, "{{cashflow_net}}")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("override mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}
