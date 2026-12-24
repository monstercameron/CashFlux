// SPDX-License-Identifier: MIT

package txnfilter

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestIssue558SortByAmountUsesHouseholdCurrencyAndMissingLast(t *testing.T) {
	// ¥100,000 at 1 JPY = 0.0065 USD is $650.00, which is smaller in magnitude than $900.00.
	// With signed descending: -$900 < -$650, or positive: $900 > $650 > no-rate.
	// Using positive amounts so ascending/descending is unmistakable.
	rows := []domain.Transaction{
		{ID: "jpy", Amount: money.New(100_000, "JPY")},  // $650
		{ID: "usd", Amount: money.New(90_000, "USD")},   // $900
		{ID: "btc", Amount: money.New(5, "XXX")},        // no rate
		{ID: "small", Amount: money.New(10_000, "USD")}, // $100
	}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"JPY": 0.0065})}
	labels := Labels{
		BaseCurrency: "USD",
		ToBase: func(m money.Money) (money.Money, error) {
			if m.Currency == "XXX" {
				return money.Money{}, errors.New("no rate")
			}
			return rates.Convert(m, "USD")
		},
	}

	desc := ApplyWithLabels(rows, Criteria{Sort: "amount", Dir: Desc}, labels)
	wantDesc := []string{"usd", "jpy", "small", "btc"}
	for i, id := range wantDesc {
		if desc[i].ID != id {
			t.Fatalf("desc[%d] = %q, want %q (all=%v)", i, desc[i].ID, id, idsOf(desc))
		}
	}

	asc := ApplyWithLabels(rows, Criteria{Sort: "amount", Dir: Asc}, labels)
	wantAsc := []string{"small", "jpy", "usd", "btc"}
	for i, id := range wantAsc {
		if asc[i].ID != id {
			t.Fatalf("asc[%d] = %q, want %q (all=%v)", i, asc[i].ID, id, idsOf(asc))
		}
	}
}

func idsOf(rows []domain.Transaction) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}
