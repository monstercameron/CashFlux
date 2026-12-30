// SPDX-License-Identifier: MIT

package notifications_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
)

// The rent is recorded on Bills, and what a card asks for is paid by a transfer to the card.
func TestAnAlertSaysWhatPaysItsBill(t *testing.T) {
	f, n := household(t)
	due := f.Today().AddDate(0, 0, 2)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "visa", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		Currency: "USD", OpeningBalance: usd(-50000), DueDayOfMonth: due.Day(), MinPayment: usd(5000)})
	check(t, n)
	toDebt := map[string]bool{}
	for _, group := range board(t, n, notifications.View{}).Groups {
		for _, entry := range group.Entries {
			for _, a := range entry.Alerts {
				if a.Kind == notifications.BillDue {
					toDebt[a.Action.ID] = a.Action.ToDebt
				} else if a.Action.ToDebt {
					t.Errorf("%s is no bill, but a transfer to a debt settles it", a.ID)
				}
			}
		}
	}
	if len(toDebt) != 2 || toDebt["recurring:rent"] || !toDebt["visa"] {
		t.Errorf("a transfer to a debt pays %v, want only the Visa", toDebt)
	}
}
