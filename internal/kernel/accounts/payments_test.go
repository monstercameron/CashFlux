// SPDX-License-Identifier: MIT

package accounts_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// Today is March 18. Days before a change of the monthly payment keep the old one, and so does today when it was
// paid already.
func TestAChangedMonthlyPaymentHoldsFromTheNextDayThatIsUnpaid(t *testing.T) {
	for name, c := range map[string]struct {
		due   int
		paid  int64
		until time.Time
	}{
		"due on another day":          {due: 5, until: day(17)},
		"due today and not paid":      {due: 18, until: day(17)},
		"due today and paid":          {due: 18, paid: 50_00, until: day(18)},
		"due today and paid in part":  {due: 18, paid: 20_00, until: day(17)},
		"due another day, paid today": {due: 5, paid: 50_00, until: day(17)},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t, func(c *kernel.Config) { c.Reactions = accounts.Reactions() })
			card := record(t, f, kernel.Accounts, "card")
			card.DueDayOfMonth, card.MinPayment = c.due, usd(50_00)
			kerneltest.Seed(t, f, kernel.Accounts, card)
			if c.paid > 0 {
				kerneltest.Seed(t, f, kernel.Transactions,
					domain.Transaction{ID: "pay-out", AccountID: "checking", TransferAccountID: "card", Date: day(18), Amount: usd(-c.paid), Desc: "Card"},
					domain.Transaction{ID: "pay-in", AccountID: "card", TransferAccountID: "checking", Date: day(18), Amount: usd(-c.paid), Desc: "Card"},
				)
			}
			before := f.Store.Dump()

			change := edit(t, api, "card")
			change.MinPayment = usd(80_00)
			receipt, err := api.Edit(t.Context(), change)
			if err != nil {
				t.Fatal(err)
			}
			got := record(t, f, kernel.Accounts, "card")
			want := []domain.PastPayment{{Until: c.until, Amount: usd(50_00)}}
			if got.MinPayment != usd(80_00) || !reflect.DeepEqual(got.PastPayments, want) {
				t.Errorf("payment = %v, past ones = %+v, want %+v", got.MinPayment, got.PastPayments, want)
			}
			if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Error("undo did not restore the earlier payment")
			}
		})
	}
}

// An amount that is fine where it leaves can be too large in the currency in which it arrives.
func TestTransferThatIsTooLargeWhereItArrivesIsRefused(t *testing.T) {
	f, api := household(t)
	euro := asset("euro", "Euro", domain.TypeSavings)
	euro.Currency, euro.OpeningBalance = "EUR", money.New(0, "EUR")
	kerneltest.Seed(t, f, kernel.Accounts, euro)
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 0.5})})
	}}); err != nil {
		t.Fatal(err)
	}
	before := f.Store.Dump()
	_, err := api.Transfer(t.Context(), accounts.Transfer{
		ID: "huge", FromAccountID: "checking", ToAccountID: "euro", Day: day(18), Description: "Move", Amount: usd(money.MaxMinor),
	})
	if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"amount=" + accounts.ProblemTooLarge}) {
		t.Fatalf("problems = %v", got)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("a refused transfer changed something")
	}
}
