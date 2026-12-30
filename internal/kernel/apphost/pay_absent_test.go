// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/notify"
)

// absentPay is what Bills, Home and Notifications say about pay that has not come in.
func (u *undoing) absentPay() (bills, home, alerts string) {
	u.t.Helper()
	page, err := u.h.Recurring.Page(u.ctx, recurring.View{SkipReview: true})
	u.ok(err)
	bills = fmt.Sprintf("%d, %v", len(page.Absent), page.AbsentTotal.Amount)
	board, err := u.h.Dashboard.Page(u.ctx, dashboard.View{})
	u.ok(err)
	home = "nothing"
	for _, need := range board.Needs {
		if need.Kind == dashboard.NeedIncome {
			home = fmt.Sprintf("%d, %v", need.Count, need.Amount)
		}
	}
	_, err = u.h.Notifications.Check(u.ctx)
	u.ok(err)
	list, err := u.h.Notifications.Page(u.ctx, notifications.Lens{})
	u.ok(err)
	alerts = "nothing"
	for _, entry := range list.Entries {
		for _, a := range entry.Alerts {
			if a.RuleID == notify.RulePayAbsent {
				if alerts != "nothing" {
					u.t.Errorf("two alerts about pay")
				}
				alerts = a.Title.String() + " / " + a.Body.String()
			}
		}
	}
	return bills, home, alerts
}

// It is April 15. Pay of $2,150.00 was due on March 6 and 20 and on April 3, and nothing came. The three pages said
// nothing about it. Each way out settles one of the days on all of them, and Undo brings it back.
func TestPayThatDidNotComeIsSaidOnEveryPage(t *testing.T) {
	u := newUndoing(t)
	march := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	u.now = march(1).Add(12 * time.Hour)
	u.done(u.h.Recurring.Add(u.ctx, recurring.Draft{ID: "job", Name: "Paycheck", Amount: dollars(2150_00), Cadence: domain.CadenceBiweekly, NextDue: march(6), AccountID: "a", CategoryID: "c-pay"}))
	u.now = aprilDay(15).Add(18 * time.Hour)
	is := func(when, bills, home, alerts string) {
		t.Helper()
		if b, h, a := u.absentPay(); b != bills || h != home || a != alerts {
			t.Errorf("%s:\n  Bills %s\n  Home %s\n  Notifications %s", when, b, h, a)
		}
	}
	three := []string{"3, 645000 USD", "3, 645000 USD", "3 payments to you have not come in yet / $6,450.00 together."}
	two := []string{"2, 430000 USD", "2, 430000 USD", "2 payments to you have not come in yet / $4,300.00 together."}
	one := []string{"1, 215000 USD", "1, 215000 USD", "Paycheck has not come in yet / You expected $2,150.00 40 days ago."}
	is("none came", three[0], three[1], three[2])

	came := dollars(2100_00)
	entered := u.done(u.h.Transactions.Add(u.ctx, transactions.Draft{ID: "t-pay", Amount: &came, ComesIn: true, AccountID: "a", Day: aprilDay(6), CategoryID: "c-pay", Payee: "ACME INC"}))
	is("the last one was entered as a transaction", two[0], two[1], two[2])

	skipped := u.done(u.h.Recurring.Skip(u.ctx, "job", march(20)))
	is("one did not come", one[0], one[1], one[2])

	paid, err := u.h.Recurring.Pay(u.ctx, recurring.Payment{ID: "job", Due: march(6)})
	arrived := u.done(paid.Receipt, err)
	is("one has arrived", "0, 0 USD", "nothing", "nothing")

	for _, back := range []struct {
		receipt kernel.Receipt
		want    []string
	}{{arrived, one}, {skipped, two}, {entered, three}} {
		u.done(u.h.Kernel.Undo(u.ctx, back.receipt))
		is("undone", back.want[0], back.want[1], back.want[2])
	}
}
