// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// twoEntries previews a payment of June 5 and a charge of the lender of June 4 one after the other, and returns what the
// app booked beside them.
func twoEntries(t *testing.T, loan domain.Account, rows ...domain.Transaction) (booked int64) {
	t.Helper()
	var all []domain.Transaction
	for _, row := range rows {
		var err error
		if all, err = PreviewAdded(loan, all, []domain.Transaction{row}, day(2026, 6, 20), nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range all {
		if row.ID != "payment" && row.ID != "bank" {
			booked -= row.Amount.Amount
		}
	}
	return booked
}

// The lender's own charge for one month took the place of the interest of all months that a payment was charged for, or
// stood beside all of it, by the order in which the two were entered. $16,200.00 at 7.4 % bears $99.90 a month.
func TestTheLendersChargeTakesThePlaceOfItsMonth(t *testing.T) {
	for _, c := range []struct {
		name     string
		since    time.Month // the month in which the debt was confirmed
		charge   int64
		interest int64
	}{
		// The charge of June 4 is owed on June 5: $16,299.90 bears $100.5160… a month.
		{"nothing missed", 5, 99_90, 0},
		{"one month missed", 4, 99_90, 100_52},
		{"two months missed", 3, 99_90, 201_03},
		{"one charge for both months", 4, 199_80, 0},
		{"one charge for all three", 3, 299_70, 0},
		{"nearer to one month", 4, 149_00, 100_82}, // $16,349.00 bears $100.8188… a month, and $150.00 is about the middle
		{"nearer to both", 4, 153_00, 0},
		// Less than half a month is no interest. $16,240.00 bears $200.2933… in two months.
		{"something else", 4, 40_00, 200_29},
	} {
		t.Run(c.name, func(t *testing.T) {
			loan := bookLoan(7.4)
			loan.DueDayOfMonth, loan.BalanceAsOf = 5, day(2026, c.since, 5)
			entries := []domain.Transaction{payment("payment", day(2026, 6, 5), 620_00), charged("bank", day(2026, 6, 4), c.charge)}
			for range 2 {
				if got := twoEntries(t, loan, entries...); got != c.interest {
					t.Errorf("%s first: %d booked beside %d, want %d", entries[0].ID, got, c.charge, c.interest)
				}
				slices.Reverse(entries)
			}
		})
	}
}

// Whoever takes the charge back gets the interest of its month back.
func TestTheInterestComesBackWithoutTheCharge(t *testing.T) {
	for since, want := range map[time.Month]int64{5: 99_90, 4: 199_80} {
		loan := bookLoan(7.4)
		loan.DueDayOfMonth, loan.BalanceAsOf = 5, day(2026, since, 5)
		charge := charged("bank", day(2026, 6, 4), 99_90)
		rows, err := PreviewAdded(loan, nil, []domain.Transaction{payment("payment", day(2026, 6, 5), 620_00), charge}, day(2026, 6, 20), nil)
		if err != nil {
			t.Fatal(err)
		}
		b := NewBook(loan, slices.DeleteFunc(rows, func(row domain.Transaction) bool { return row.ID == "bank" }), day(2026, 6, 20))
		if err := b.FollowAll([]Change{{Before: &charge}}, Scope{}, nil); err != nil {
			t.Fatal(err)
		}
		i := b.Find(ShareID(InterestPrefix, "car", day(2026, 6, 5)))
		if i < 0 || b.Rows[i].Amount.Amount != -want {
			t.Errorf("confirmed in month %d: %+v, want %d", since, b.Rows, want)
		}
	}
}
