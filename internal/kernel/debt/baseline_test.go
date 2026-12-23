// SPDX-License-Identifier: MIT

package debt_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
)

// The worked examples of docs/port/pages/debt.md. They were worked out by a script with the same
// rounding before this code was there, so the figures are never to be taken from it. Every debt is due
// on the 5th, and the first payment is on July 5, 2026.
func TestTheWrittenExamples(t *testing.T) {
	card := owes("card", 9000_00, 24.99, 250_00, 5)
	student := with(owes("student", 18400_00, 5.5, 210_00, 5), func(a *domain.Account) { a.Type = domain.TypeLoan })
	shop := owes("shop", 640_00, 29.99, 35_00, 5)
	loan := with(owes("loan", 60000_00, 5, 200_00, 5), func(a *domain.Account) { a.Type = domain.TypeLoan })
	for name, want := range map[string]struct {
		debts    []domain.Account
		extra    string
		months   []int // after how many payments each of the debts is gone
		interest int64
	}{
		"one card":               {[]domain.Account{owes("one", 5000_00, 22, 150_00, 5)}, "0", []int{52}, 2798_09},
		"one card at 0%":         {[]domain.Account{owes("one", 5000_00, 0, 150_00, 5)}, "0", []int{34}, 0},
		"three debts":            {[]domain.Account{shop, card, student}, "0", []int{25, 60, 81}, 11741_59},
		"three debts and more":   {[]domain.Account{shop, card, student}, "200", []int{3, 26, 49}, 5761_44},
		"a total that rises":     {[]domain.Account{owes("card", 10000_00, 30, 200_00, 5), loan}, "95", []int{0, 265}, 60833_15},
		"less than the interest": {[]domain.Account{owes("one", 2900_00, 24.99, 60_00, 5)}, "0", nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t, want.debts...)
			save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":0}`)
			interest := int64(0)
			for i, account := range want.debts {
				d := detail(t, api, account.ID, debt.View{Extra: want.extra, By: debt.ByRate})
				if want.months == nil {
					if d.State != debt.Endless || !d.Done.IsZero() {
						t.Errorf("%s ends on %v, state %v", account.ID, d.Done, d.State)
					}
					continue
				}
				// No month is written down for the card of the total that rises.
				if months := want.months[i]; d.State != debt.InPlan || months > 0 && !d.Done.Equal(on(2026, 7, 5).AddDate(0, months-1, 0)) {
					t.Errorf("%s ends on %v and not after %d payments, state %v", account.ID, d.Done, months, d.State)
				}
				interest += d.Interest.Amount
			}
			if interest != want.interest {
				t.Errorf("%d of interest, want %d", interest, want.interest)
			}
		})
	}
}
