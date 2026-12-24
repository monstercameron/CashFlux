// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLookbackReadsRatesAndRefunds(t *testing.T) {
	f := seeded(t)
	book := read(t, f, func(r kernel.Reader) (*lookback.Book, error) {
		return kernelread.Lookback(r, day(31), lookback.Asked{})
	})
	flow, err := book.Flow(lookback.Month(day(1)))
	if err != nil {
		t.Fatal(err)
	}
	// 9.00 euros, and 8.00 less 2.00 dollars at 0.5.
	if want := money.New(-1200, "EUR"); flow.Kept.Amount != want || !flow.In.Amount.IsZero() {
		t.Errorf("%+v, want %v kept", flow, want)
	}
}

func TestLookbackReportsDamagedRecords(t *testing.T) {
	for _, collection := range []string{"transactions", "txnlinks"} {
		f := seeded(t)
		if books, ok := any(f).(interface{ Unreadable(string) }); ok {
			books.Unreadable("a damaged record is not a missing one")
		}
		f.Store.Write(t, collection, "damaged", "no record")
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (*lookback.Book, error) {
			return kernelread.Lookback(r, day(31), lookback.Asked{})
		})
		if err == nil {
			t.Errorf("damaged %s are not an error", collection)
		}
	}
}
