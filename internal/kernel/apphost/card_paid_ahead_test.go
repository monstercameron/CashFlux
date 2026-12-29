// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestATransferToACardPaysItsBillsHoweverOftenTheyCome looks at the day two months ahead before a workflow pays a card, and
// again once it has. The bills of the card ask for less then, so the page has to know that from the start.
func TestATransferToACardPaysItsBillsHoweverOftenTheyCome(t *testing.T) {
	for _, every := range []domain.RecurringCadence{domain.CadenceWeekly, domain.CadenceBiweekly, domain.CadenceSemimonthly, domain.CadenceMonthly} {
		for name, moved := range map[string]int64{"a part of a bill": 20_00, "more than a bill": 70_00} {
			t.Run(string(every)+", "+name, func(t *testing.T) { paidAhead(t, every, dollars(moved)) })
		}
	}
}

func paidAhead(t *testing.T, every domain.RecurringCadence, moved money.Money) {
	e := newBooks(t)
	e.now = e.now.AddDate(0, 0, -11)
	e.account("chk", "Checking", domain.TypeChecking, "USD", 1000_00)
	e.account("visa", "Visa", domain.TypeCreditCard, "USD", -9000_00)
	_, err := e.h.Recurring.Add(e.ctx, recurring.Draft{ID: "bill", Name: "Visa bill", Amount: dollars(-50_00), Cadence: every, NextDue: e.day(8),
		AccountID: "chk", CategoryID: "c-food", PaysAccountID: "visa"})
	e.ok(err)
	_, err = e.h.Workflows.Add(e.ctx, workflows.Draft{ID: "w", Name: "Pay the card", On: true, Start: workflows.Start{Kind: workflows.StartScheduled, Every: domain.CadenceYearly, FirstDay: e.day(6)},
		Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "chk", ToAccountID: "visa", Amount: &moved}}})
	e.ok(err)
	inJune := func() money.Money {
		d, err := e.h.Accounts.Details(e.ctx, "chk", 6)
		e.ok(err)
		for _, a := range d.Ahead {
			if a.Day.Equal(time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)) {
				return a.Amount
			}
		}
		t.Fatal("nothing is expected in June")
		return money.Money{}
	}
	expected := inJune()
	e.now = e.now.AddDate(0, 0, 2)
	e.runDue()
	if got := e.balance("chk"); got.Amount != 1000_00-moved.Amount {
		t.Fatalf("Checking holds %v after the transfer", got)
	}
	if got := inJune(); got != expected {
		t.Errorf("June 1 was expected to end with %v, and with %v once the card is paid", expected, got)
	}
}
