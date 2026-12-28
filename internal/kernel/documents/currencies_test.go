// SPDX-License-Identifier: MIT

package documents

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// Money that goes to an account in another currency comes in two files, one for each account. The amounts are not the
// same, and the review asks when they are about the same at the saved rate. It counted as spending and as income.
func TestATransferBetweenTwoCurrenciesInTwoFiles(t *testing.T) {
	const out = "2026-06-10,TO BERLIN,-108.37\n"
	for name, c := range map[string]struct {
		rates map[string]float64 // float: the household's own rate
		came  string
		more  string
		want  string // the amount that the review asks about
	}{
		"about the same":        {map[string]float64{"EUR": 1.1}, "2026-06-11,FROM CHECKING,100.00\n", "", "108.37 USD"},
		"exactly that is there": {map[string]float64{"EUR": 1.1}, "2026-06-11,FROM CHECKING,100.00\n", "typed", "-100.00 EUR"},
		"too much apart":        {map[string]float64{"EUR": 1.2}, "2026-06-11,FROM CHECKING,100.00\n", "", ""},
		"no rate":               {nil, "2026-06-11,FROM CHECKING,100.00\n", "", ""},
		"the same way":          {map[string]float64{"EUR": 1.1}, "2026-06-11,HOTEL,-100.00\n", "", ""},
		"too late":              {map[string]float64{"EUR": 1.1}, "2026-06-19,FROM CHECKING,100.00\n", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			h.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(c.rates)})
			for _, id := range []string{"berlin", "paris"} {
				a := account(id, id, domain.TypeChecking, 0)
				a.Currency, a.OpeningBalance = "EUR", money.Zero("EUR")
				kerneltest.Seed(t, h.Fixture, kernel.Accounts, a)
			}
			h.read("one", "checking", out)
			h.add("one")
			if c.more != "" {
				h.change(c.more, func(t *domain.Transaction) {
					t.AccountID, t.Date, t.Desc, t.Amount, t.Source = "paris", on(6, 14), "To Berlin", money.New(-100_00, "EUR"), domain.TxnSourceManual
				})
			}
			before := kerneltest.All(t, h.Fixture, kernel.Transactions)
			r := h.read("two", "berlin", c.came+"2026-06-12,CAFE,-3.00\n")
			if c.want == "" {
				if r.Counts.New != 2 {
					t.Errorf("the review asks: %+v", r.Lines.Need)
				}
				return
			}
			if len(r.Lines.Need) != 1 || r.Lines.Need[0].Doubt != DoubtTransfer {
				t.Fatalf("nobody is asked: %+v", r.Lines)
			}
			if got := plain(r.Lines.Need[0].Others[0].Amount); got != c.want && "-"+c.want != got {
				t.Errorf("asked about %s, want %s", got, c.want)
			}
			h.decide("two", Decision{Kind: Transfer}, r.Lines.Need[0].ID)
			added, err := h.s.Add(t.Context(), "two", h.review("two").Stamp)
			h.ok(added, err)
			other := r.Lines.Need[0].Others[0]
			came, went := h.booked("FROM CHECKING"), h.transaction(other.TransactionID)
			if !came.IsTransfer() || came.TransferAccountID != other.AccountID || went.TransferAccountID != "berlin" || came.TransferGroupID != went.TransferGroupID {
				t.Errorf("no transfer: %+v and %+v", came, went)
			}
			if came.Amount != money.New(100_00, "EUR") || went.Amount != other.Amount {
				t.Errorf("the amounts changed: %v and %v", came.Amount, went.Amount)
			}
			undone, err := h.Kernel.Undo(t.Context(), added)
			h.ok(undone, err)
			if got := kerneltest.All(t, h.Fixture, kernel.Transactions); !equalRows(got, before) {
				t.Errorf("undone: %+v", got)
			}
			h.add("two")
			h.ok(h.s.TakeBack(t.Context(), "two", ChangedAsk))
			if got := kerneltest.All(t, h.Fixture, kernel.Transactions); !equalRows(got, before) {
				t.Errorf("taken back: %+v", got)
			}
		})
	}
}
