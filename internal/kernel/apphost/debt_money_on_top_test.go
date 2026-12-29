// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/store"
)

// The app is going to book March 27, and somebody sent 1,080.00 on March 17. That is on top of March, and April is booked
// by the app as well, so all are asked for. When somebody takes the booking of April back, April is no longer the app's:
// once March is booked, the money of March 17 is for April. Bills says so before the app books March and after it. A card
// that closed its statement on the 10th is paid ahead as well; without one nobody knows what April asks for, and the money stays with March.
func TestMoneyOnTopIsForTheNextDueDateOnceTheAppBooked(t *testing.T) {
	const march, april, may = "03-27 108000", "04-27 108000", "05-27 108000"
	for name, c := range map[string]struct {
		kind      domain.AccountType
		statement int
		open      []string // of April and May
	}{
		"a loan":                   {kind: domain.TypeLoan, open: []string{may}},
		"a card":                   {kind: domain.TypeCreditCard, statement: 10, open: []string{may}},
		"a card without statement": {kind: domain.TypeCreditCard, open: []string{april, may}},
	} {
		t.Run(name, func(t *testing.T) {
			debt := carLoan("car", 43_200_10, 1_080_00, 0, 7)
			debt.Type, debt.StatementDay = c.kind, c.statement
			bill := monthlyBill("a", 1_080_00, onDay(2026, 3, 27))
			bill.CreatedAt, bill.Autopost = onDay(2026, 3, 1), true
			h := newDebtHome(t, onDay(2026, 3, 17), store.Dataset{Accounts: []domain.Account{checkingOf(), debt}, Recurring: []domain.Recurring{bill}})
			asks := func(when string, want ...string) {
				t.Helper()
				if got, _ := h.asked("car", onDay(2026, 5, 31)); !slices.Equal(got, want) {
					t.Errorf("%s Bills asks for %v, want %v", when, got, want)
				}
			}
			h.send("chk", "car", dollars(1_080_00), onDay(2026, 3, 17))
			h.on(onDay(2026, 3, 29))
			asks("before", march, april, may)
			done, err := h.h.Recurring.Pay(t.Context(), recurring.Payment{ID: "a", Due: onDay(2026, 4, 27)})
			h.must(err)
			_, err = h.h.Kernel.Undo(t.Context(), done.Receipt)
			h.must(err)
			asks("April was taken back:", append([]string{march}, c.open...)...)
			_, err = h.h.Recurring.PostDue(t.Context())
			h.must(err)
			asks("March is booked:", c.open...)
		})
	}
}
