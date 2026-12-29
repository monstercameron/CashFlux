// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/store"
)

// The app is going to book March 27, which somebody put on April 22, and 1,080.00 came on March 17. Somebody took the booking
// of April 27 back. Once April 22 is booked, the money of March 17 is for April 27, so 1,080.00 leaves the cash in April and
// not 2,160.00. Home took off both, and Bills listed one.
func TestHomeCountsNoBillThatMoneyCoversOnceTheAppBooked(t *testing.T) {
	bill := debtBill("a", "Bill a", 1_080_00, domain.CadenceMonthly, onDay(2026, 3, 27), "car")
	bill.CreatedAt, bill.Autopost = onDay(2026, 3, 1), true
	h := newDebtHome(t, onDay(2026, 3, 17), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 43_200_10, 1_080_00, 0, 27)}, Recurring: []domain.Recurring{bill}})
	h.send("chk", "car", dollars(1_080_00), onDay(2026, 3, 17))
	h.on(onDay(2026, 3, 18))
	done, err := h.h.Recurring.Pay(t.Context(), recurring.Payment{ID: "a", Due: onDay(2026, 4, 27)})
	h.must(err)
	_, err = h.h.Kernel.Undo(t.Context(), done.Receipt)
	h.must(err)
	_, err = h.h.Recurring.Move(t.Context(), "a", onDay(2026, 3, 27), onDay(2026, 4, 22))
	h.must(err)
	h.on(onDay(2026, 4, 2))
	if got := h.home().Spendable.BillsTotal; got != dollars(1_080_00) {
		list, _ := h.asked("car", onDay(2026, 4, 30))
		t.Errorf("Home counts %v of bills in April, want 1080.00: Bills has %v", got, list)
	}
}
