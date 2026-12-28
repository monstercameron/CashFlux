// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Money that goes to a debt without a payment day of its own pays the linked bill. With two currencies the bill is
// compared with what arrived, not with what left the account.
func TestATransferIsMatchedWithTheBillOfItsDebt(t *testing.T) {
	for name, c := range map[string]struct {
		code          string
		sent, arrived int64
		want          string
	}{
		"the same currency":              {code: "USD", sent: 48000, arrived: 48000, want: "out"},
		"a loan in euros":                {code: "EUR", sent: 62000, arrived: 48000, want: "out"},
		"the figure, but in dollars":     {code: "EUR", sent: 48000, arrived: 37000},
		"another amount in one currency": {code: "USD", sent: 20000, arrived: 20000},
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := setup(t, carBill(func(b *domain.Recurring) {
				b.PaysAccountID, b.Amount = "car", money.New(-48000, c.code)
			}))
			mustDo(t, f, func(tx *kernel.Tx) error {
				car, err := kernel.Require(tx, kernel.Accounts, "car")
				if err != nil {
					return err
				}
				car.Currency, car.MinPayment, car.OpeningBalance = c.code, money.New(48000, c.code), money.New(-2000000, c.code)
				return kernel.Put(tx, kernel.Accounts, car)
			})
			mustDo(t, f, func(tx *kernel.Tx) error {
				if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: "out", AccountID: "chk", Date: day(3, 17),
					Amount: usd(-c.sent), TransferAccountID: "car", TransferGroupID: "g"}); err != nil {
					return err
				}
				return kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: "in", AccountID: "car", Date: day(3, 17),
					Amount: money.New(c.arrived, c.code), TransferAccountID: "chk", TransferGroupID: "g"})
			})
			if got := links(t, f)["car-bill|2026-03-17"]; got != c.want {
				t.Errorf("the due date is matched with %q, want %q", got, c.want)
			}
		})
	}
}

// Nobody pays a due date that was skipped: what comes a week after it is for the next one.
func TestAPaymentAfterASkippedDueDateIsForTheNextOne(t *testing.T) {
	for name, c := range map[string]struct {
		skip bool
		want string
	}{
		"it was skipped": {true, "gym|2026-04-10"},
		"it is open":     {false, "gym|2026-03-10"},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, bill("gym", day(3, 10)))
			if c.skip {
				if _, err := api.Skip(t.Context(), "gym", day(3, 10)); err != nil {
					t.Fatal(err)
				}
			}
			arrive(t, f, "paid", day(3, 17), "GYM", -3000)
			if got := links(t, f); len(got) != 1 || got[c.want] != "paid" {
				t.Errorf("matched %v, want %s", got, c.want)
			}
		})
	}
}
