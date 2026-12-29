// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A loan at 3% was paid on December 19, and in January with 80.00 and 170.32: 1,694.16 is owed on March 7. That day the app
// books 80.00 on top for March, and somebody sends the late 960.00 of February. The first of the two costs two months of
// 1,694.16, which is 8.47, whichever it is, so 662.63 is left for March 19. The list of bills said 660.25: it took the
// 960.00 for a payment with a mark on February, which costs one month of the whole and one of what is left after it.
func TestBillsAsksForWhatIsLeftOnceALateLoanPaymentIsMade(t *testing.T) {
	x := monthlyBill("x", 80_00, onDay(2026, 1, 7))
	x.CreatedAt, x.Autopost = onDay(2026, 1, 1), true
	c := newDebtHome(t, onDay(2026, 1, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 2_892_40, 960_00, 3, 19)}, Recurring: []domain.Recurring{x}})
	c.send("chk", "car", dollars(960_00), onDay(2025, 12, 19))
	_, err := c.h.Recurring.Pay(t.Context(), recurring.Payment{ID: "x", Due: onDay(2026, 1, 7)})
	c.must(err)
	c.on(onDay(2026, 1, 29)).send("chk", "car", dollars(170_32), onDay(2026, 1, 29))
	_, err = c.on(onDay(2026, 2, 6)).h.Recurring.Skip(t.Context(), "x", onDay(2026, 2, 7))
	c.must(err)
	c.on(onDay(2026, 3, 7))
	asks := func(when string, want ...string) {
		t.Helper()
		if got, _ := c.asked("car", onDay(2026, 3, 30)); !slices.Equal(got, want) {
			t.Errorf("%s Bills asks for %v, want %v", when, got, want)
		}
	}
	asks("before both", "02-19 96000", "03-07 8000", "03-19 66263")
	_, err = c.h.Recurring.PostDue(t.Context())
	c.must(err)
	asks("80.00 is booked:", "02-19 96000", "03-19 66263")
	c.send("chk", "car", dollars(960_00), onDay(2026, 3, 7))
	if _, left := c.asked("car", onDay(2026, 3, 30)); left != 662_63 {
		t.Errorf("Bills asks for %d once both are paid, want 66263", left)
	}
}
