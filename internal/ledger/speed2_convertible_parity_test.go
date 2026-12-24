// SPDX-License-Identifier: MIT

package ledger

import (
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func refConvertibleBetween(transactions []domain.Transaction, rates currency.Rates, start, end time.Time) ([]domain.Transaction, []string) {
	var kept []domain.Transaction
	var missing map[string]bool
	for i := range transactions {
		date := transactions[i].Date
		if date.Before(start) || !date.Before(end) {
			continue
		}
		txn := transactions[i]
		if rates.Has(txn.Amount.Currency) {
			kept = append(kept, txn)
		} else if !txn.IsTransfer() && txn.CountsInReports() && !txn.Amount.IsZero() {
			if missing == nil {
				missing = map[string]bool{}
			}
			missing[txn.Amount.Currency] = true
		}
	}
	if len(missing) == 0 {
		return kept, nil
	}
	return kept, slices.Sorted(maps.Keys(missing))
}

func TestConvertibleBetweenParity(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
	txns := []domain.Transaction{
		{ID: "before", Date: d(2026, 1, 31), Amount: money.New(-100, "USD")},
		{ID: "start-usd", Date: d(2026, 2, 1), Amount: money.New(-200, "USD")},
		{ID: "tie-eur", Date: d(2026, 2, 1), Amount: money.New(-300, "EUR")},
		{ID: "tie-jpy", Date: d(2026, 2, 1), Amount: money.New(-400, "JPY")},
		{ID: "xfer-gbp", Date: d(2026, 2, 5), TransferAccountID: "sav", Amount: money.New(-500, "GBP")},
		{ID: "excl-cad", Date: d(2026, 2, 5), ExcludeFromReports: true, Amount: money.New(-600, "CAD")},
		{ID: "zero-chf", Date: d(2026, 2, 5), Amount: money.Zero("CHF")},
		{ID: "end-excl", Date: d(2026, 3, 1), Amount: money.New(-700, "USD")},
		{ID: "future", Date: d(2026, 6, 1), Amount: money.New(-800, "MXN")},
		{ID: "damaged", Date: time.Time{}, Amount: money.Money{}},
	}
	for _, r := range [][2]time.Time{
		{d(2026, 2, 1), d(2026, 3, 1)},
		{d(2020, 1, 1), d(2020, 2, 1)},
		{d(2026, 2, 1), d(2026, 2, 1)},
		{d(2026, 1, 1), d(2027, 1, 1)},
	} {
		gotK, gotM := ConvertibleBetween(txns, rates, r[0], r[1])
		wantK, wantM := refConvertibleBetween(txns, rates, r[0], r[1])
		if !reflect.DeepEqual(gotK, wantK) || !reflect.DeepEqual(gotM, wantM) {
			t.Fatalf("range %v..%v differ:\ngot:  %v %v\nwant: %v %v", r[0], r[1], gotK, gotM, wantK, wantM)
		}
	}
}
