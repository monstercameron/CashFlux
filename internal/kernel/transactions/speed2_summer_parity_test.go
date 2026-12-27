// SPDX-License-Identifier: MIT

package transactions

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestLocalSummerAndDivideParity(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	now := d(2026, 3, 18)
	fx := kerneltest.New(t)
	if _, err := fx.Do(t.Context(), kernel.Command{
		Name:  "test",
		Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{
				BaseCurrency: "USD",
				FXRates:      currency.Quotes(map[string]float64{"EUR": 2}),
			})
		},
	}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, fx, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		domain.Account{ID: "eur", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
		domain.Account{ID: "gbp", Name: "Pound", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "GBP"},
	)
	kerneltest.Seed(t, fx, kernel.Transactions,
		domain.Transaction{ID: "in1", AccountID: "chk", Date: d(2026, 3, 10), Amount: money.New(5000, "USD")},
		domain.Transaction{ID: "out1", AccountID: "chk", Date: d(2026, 3, 10), Amount: money.New(-2000, "USD")},
		domain.Transaction{ID: "out-eur", AccountID: "eur", Date: d(2026, 3, 10), Amount: money.New(-1000, "EUR")},
		domain.Transaction{ID: "out-gbp", AccountID: "gbp", Date: d(2026, 3, 10), Amount: money.New(-500, "GBP")},
		domain.Transaction{ID: "buy", AccountID: "chk", Date: d(2026, 3, 9), Amount: money.New(-1000, "USD")},
		domain.Transaction{ID: "ref", AccountID: "chk", Date: d(2026, 3, 10), Amount: money.New(1500, "USD")},
		domain.Transaction{ID: "xfer", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "t1", Date: d(2026, 3, 10), Amount: money.New(-300, "USD")},
		domain.Transaction{ID: "xfer-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "t1", Date: d(2026, 3, 10), Amount: money.New(300, "USD")},
		domain.Transaction{ID: "future", AccountID: "chk", Date: d(2026, 3, 25), Amount: money.New(-999, "USD")},
	)
	kerneltest.Seed(t, fx, kernel.TxnLinks, domain.TxnLink{
		ID: "r1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy", "ref"},
	})

	_, err := kernel.Query(t.Context(), fx.Kernel, func(r kernel.Reader) (struct{}, error) {
		b, err := readBooks(r, now)
		if err != nil {
			return struct{}{}, err
		}
		if _, err := b.txns(); err != nil {
			return struct{}{}, err
		}
		var hits []hit
		for _, txn := range b.all {
			entry, err := b.count(txn)
			if err != nil {
				return struct{}{}, err
			}
			hits = append(hits, hit{Transaction: txn, entry: entry})
		}

		// Compare b.summer() against kernel.NewSummer(b.r).
		gotS := b.summer()
		wantS, err := kernel.NewSummer(b.r)
		if err != nil {
			return struct{}{}, err
		}
		for _, txn := range b.all {
			if err := gotS.add(txn.Amount); err != nil {
				return struct{}{}, err
			}
			if err := wantS.Add(txn.Amount); err != nil {
				return struct{}{}, err
			}
		}
		if !reflect.DeepEqual(gotS.total(), wantS.Total()) {
			t.Fatalf("summer differ: got %+v want %+v", gotS.total(), wantS.Total())
		}

		// Compare single-pass b.divide against reference clone+summed.
		sumHits := func(hs []hit) (kernel.Total, error) {
			ks, err := kernel.NewSummer(b.r)
			if err != nil {
				return kernel.Total{}, err
			}
			for _, h := range hs {
				if b.later(h.Transaction) || h.entry.Kind != counted.Spent && h.entry.Kind != counted.Income {
					continue
				}
				if h.entry.NoRate {
					if err := ks.Add(h.entry.Own); err != nil {
						return kernel.Total{}, err
					}
					continue
				}
				if err := ks.Add(h.entry.Value); err != nil {
					return kernel.Total{}, err
				}
			}
			return ks.Total(), nil
		}
		var gotDay, wantDay DaySum
		if err := b.divide(&gotDay, hits); err != nil {
			return struct{}{}, err
		}
		spent := slices.DeleteFunc(slices.Clone(hits), func(h hit) bool { return h.entry.Kind != counted.Spent })
		came := slices.DeleteFunc(slices.Clone(hits), func(h hit) bool { return h.entry.Kind != counted.Income })
		net, err := sumHits(spent)
		if err != nil {
			return struct{}{}, err
		}
		if wantDay.In, err = sumHits(came); err != nil {
			return struct{}{}, err
		}
		if wantDay.Spent.Amount, err = net.Amount.NegChecked(); err != nil {
			return struct{}{}, err
		}
		wantDay.Spent.Missing = net.Missing
		if net.Amount.IsPositive() {
			wantDay.Spent.Amount = money.Zero(net.Amount.Currency)
			if wantDay.In.Amount, err = wantDay.In.Amount.Add(net.Amount); err != nil {
				return struct{}{}, err
			}
		}
		if !reflect.DeepEqual(gotDay, wantDay) {
			t.Fatalf("divide differ:\ngot:  %+v\nwant: %+v", gotDay, wantDay)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
