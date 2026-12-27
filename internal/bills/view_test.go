// SPDX-License-Identifier: MIT

package bills

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestViewOfBills(t *testing.T) {
	visa := domain.Account{ID: "visa", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD"}
	accounts := []domain.Account{{ID: "mine"}, {ID: "theirs"}, visa}
	item := func(id, from, pays string) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, Amount: money.New(-100, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), AccountID: from, PaysAccountID: pays}
	}
	items := []domain.Recurring{item("rent", "", ""), item("from-mine", "mine", "visa"), item("from-theirs", "theirs", ""), item("their-debt", "", "visa"), item("from-gone", "gone", "")}
	view := ViewOf(accounts, items, func(id string) bool { return id == "mine" })
	for name, c := range map[string]struct {
		bill Bill
		want bool
	}{
		"nobody's":                         {Bill{AccountID: RecurringBill("rent")}, true},
		"from my account for their debt":   {Bill{AccountID: RecurringBill("from-mine")}, true},
		"from their account":               {Bill{AccountID: RecurringBill("from-theirs")}, false},
		"for their debt without account":   {Bill{AccountID: RecurringBill("their-debt")}, false},
		"from an account that is gone":     {Bill{AccountID: RecurringBill("from-gone")}, true},
		"their debt itself":                {Bill{AccountID: "visa"}, false},
		"in the place of their debt's own": {Bill{AccountID: RecurringBill("rent"), AnchorAccountID: "visa"}, false},
	} {
		if got := view.Bill(c.bill); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
		if got := len(view.Of([]Bill{c.bill})) == 1; got != c.want {
			t.Errorf("%s, in a list: %v", name, got)
		}
		if !ViewOf(accounts, items, nil).Bill(c.bill) {
			t.Errorf("%s is not in the view of everybody", name)
		}
	}
}
