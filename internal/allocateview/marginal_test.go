// SPDX-License-Identifier: MIT

package allocateview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/marginal"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A year at 22% on $1,000 is $220, but only on a debt that is there to be paid.
func TestADebtSavesInterestOnWhatIsOwed(t *testing.T) {
	card := func(id, code string, balance int64) domain.Account {
		return domain.Account{ID: id, Name: id, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: code,
			OpeningBalance: money.New(balance, code)}.WithRateAPR(22)
	}
	unknown := card("mixed currencies", "USD", -100)
	got, err := Prepare(Input{
		Accounts: []domain.Account{
			card("owes $5,000", "USD", -500_000), card("owes $500", "USD", -50_000), card("owes €100", "EUR", -10_000),
			card("paid off", "USD", 0), card("overpaid", "USD", 20_000), card("no rate", "GBP", -500_000), unknown,
		},
		Transactions: []domain.Transaction{{AccountID: unknown.ID, Amount: money.New(-1, "EUR")}},
		Rates:        currency.Rates{Base: "USD", Rates: map[string]float64{"EUR": 1.25}},
	})
	if err != nil {
		t.Fatal(err)
	}
	type figure struct {
		year  int64
		known bool
	}
	want := map[string]figure{
		"owes $5,000": {22_000, true}, "owes $500": {11_000, true}, "owes €100": {2_750, true},
		"no rate": {}, "mixed currencies": {},
	}
	list := marginal.Compare(got.Marginal, 100_000)
	for _, b := range list {
		w, listed := want[b.Destination.ID]
		if !listed {
			t.Errorf("%s: %d a year, although nothing is owed", b.Destination.ID, b.AnnualMinor)
		} else if (figure{b.AnnualMinor, b.Known}) != w {
			t.Errorf("%s: %d a year (known %t), want %+v", b.Destination.ID, b.AnnualMinor, b.Known, w)
		}
	}
	if len(list) != len(want) {
		t.Errorf("%d destinations, want %d", len(list), len(want))
	}
}
