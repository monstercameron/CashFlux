// SPDX-License-Identifier: MIT

package repay

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A payment is for the due date of April only when allocate gives it to that one. Payments of both days around the first
// one are entered, to compare the two answers.
func TestAPaymentIsForADueDateFromTheDayOnWhichItGetsIt(t *testing.T) {
	on := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }
	debt := func(kind domain.AccountType, statement int) domain.Account {
		return domain.Account{ID: "debt", Name: "Debt", Class: domain.ClassLiability, Type: kind, Currency: "USD", DueDayOfMonth: 10,
			StatementDay: statement, MinPayment: money.New(145_00, "USD"), OpeningBalance: money.New(-4850_00, "USD")}
	}
	in := func(when time.Time) domain.Transaction {
		return domain.Transaction{ID: "paid " + when.String(), AccountID: "debt", TransferAccountID: "checking", Date: when, Amount: money.New(145_00, "USD")}
	}
	march := []domain.Transaction{in(on(3, 8))}
	for name, c := range map[string]struct {
		account domain.Account
		rows    []domain.Transaction
		from    time.Time
	}{
		"a card, and nothing is known of March":                    {debt(domain.TypeCreditCard, 15), nil, on(3, 16)},
		"a card that is paid for March waits for its statement":    {debt(domain.TypeCreditCard, 20), march, on(3, 21)},
		"a card whose statement closes before March is over":       {debt(domain.TypeCreditCard, 12), march, on(3, 13)},
		"a card without the day of its statement":                  {debt(domain.TypeCreditCard, 0), march, on(3, 16)},
		"a loan, and nothing is known of March":                    {debt(domain.TypeLoan, 0), nil, on(3, 16)},
		"a loan that is paid for March takes the next one at once": {debt(domain.TypeLoan, 0), march, on(2, 16)},
	} {
		t.Run(name, func(t *testing.T) {
			at := func(today time.Time, rows ...domain.Transaction) Household {
				return Household{Accounts: []domain.Account{c.account}, Rows: func(string) []domain.Transaction { return rows },
					Stated: func(domain.Account) (int64, bool) { return -4000_00, true }, Today: today}
			}
			from, err := at(on(3, 25), c.rows...).TakesFrom("debt", on(4, 10))
			if err != nil {
				t.Fatal(err)
			}
			for _, day := range []time.Time{c.from.AddDate(0, 0, -1), c.from} {
				payments, err := at(later(day, on(3, 8)), append([]domain.Transaction{in(day)}, c.rows...)...).Payments(c.account)
				if err != nil {
					t.Fatal(err)
				}
				april, err := payments.PaidFor(on(4, 10))
				if err != nil {
					t.Fatal(err)
				}
				if got, want := april.Amount > 0, !day.Before(from); got != want {
					t.Errorf("a payment on %s is for April: %v, and TakesFrom says %v (from %s)", day.Format("Jan 2"), got, want, from.Format("Jan 2"))
				}
			}
			if !from.Equal(c.from) {
				t.Errorf("from %s, want %s", from.Format("Jan 2"), c.from.Format("Jan 2"))
			}
		})
	}
}
