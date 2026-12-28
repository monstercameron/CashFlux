// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/notify"
)

// told runs a check, and returns how many alerts about bills it raised and which of them are listed.
func (u *undoing) told() (raised int, listed []notifications.Alert) {
	u.t.Helper()
	found, err := u.h.Notifications.Check(u.ctx)
	u.ok(err)
	for _, a := range found.New {
		if a.RuleID == notify.RuleBillDue {
			raised++
		}
	}
	page, err := u.h.Notifications.Page(u.ctx, notifications.Lens{})
	u.ok(err)
	for _, entry := range page.Entries {
		for _, a := range entry.Alerts {
			if a.RuleID == notify.RuleBillDue {
				listed = append(listed, a)
			}
		}
	}
	return raised, listed
}

// The alert about a bill goes when the bill is paid. Undoing the payment brings the bill back, and with it
// what was done with its alert.
func TestUndoingAPaymentKeepsWhatWasDoneWithItsAlert(t *testing.T) {
	for name, tc := range map[string]struct {
		do           func(*undoing, string) error
		listed, read bool
	}{
		"dismissed": {do: func(u *undoing, id string) error { _, err := u.h.Notifications.Dismiss(u.ctx, id); return err }},
		"read":      {do: func(u *undoing, id string) error { _, err := u.h.Notifications.SetRead(u.ctx, true, id); return err }, listed: true, read: true},
		"put off":   {do: func(u *undoing, id string) error { _, err := u.h.Notifications.Snooze(u.ctx, 3, id); return err }},
	} {
		t.Run(name, func(t *testing.T) {
			u := newUndoing(t)
			u.done(u.h.Recurring.Add(u.ctx, recurring.Draft{ID: "rent", Name: "Rent", Amount: dollars(-900_00), Cadence: domain.CadenceMonthly, NextDue: aprilDay(17), AccountID: "a", CategoryID: "c-food"}))
			raised, listed := u.told()
			if raised != 1 || len(listed) != 1 {
				t.Fatalf("raised %d, listed %+v", raised, listed)
			}
			u.ok(tc.do(u, listed[0].ID))
			u.told()

			paid := func() kernel.Receipt {
				payment, err := u.h.Recurring.Pay(u.ctx, recurring.Payment{ID: "rent", Due: aprilDay(17)})
				r := u.done(payment.Receipt, err)
				if raised, listed := u.told(); raised+len(listed) != 0 {
					t.Fatalf("paid, and raised %d, listed %+v", raised, listed)
				}
				return r
			}
			same := func(when string) {
				t.Helper()
				raised, listed := u.told()
				if raised != 0 || (len(listed) == 1) != tc.listed || tc.listed && listed[0].Read != tc.read {
					t.Errorf("%s: raised %d, listed %+v", when, raised, listed)
				}
			}
			r := paid()
			u.done(u.h.Kernel.Undo(u.ctx, r))
			same("undone right after")
			if got := u.undo(paid().EntryID); got != "" {
				t.Fatalf("not undone: %s", got)
			}
			same("undone from Activity")

			// Another due date is another alert.
			paid()
			u.now = u.now.AddDate(0, 0, 30)
			if raised, _ := u.told(); raised != 1 {
				t.Errorf("the bill of the next month raised %d alerts", raised)
			}
		})
	}
}
