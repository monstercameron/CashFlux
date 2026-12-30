// SPDX-License-Identifier: MIT

package apphost_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/notify"
)

// An alert about a payment says what the payment is now while it is recent. One that was right stays.
func TestAlertsFollowARecentPayment(t *testing.T) {
	setup := func(t *testing.T) (*c52Env, func() map[string]int64, func(string, int64), func(string, int64)) {
		e := newC52Env(t, time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC))
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		e.addAccount("a-chk", "Checking", domain.TypeChecking, "USD", 5000_00, "", false)
		e.addCategory("c-shop", "Shopping", categories.Spending)
		e.addCategory("c-sal", "Salary", categories.Income)
		e.addTxn(transactions.Draft{ID: "big", AccountID: "a-chk", CategoryID: "c-shop", Day: c52Day(2026, 3, 18), Amount: c52Money(800_00, "USD"), Payee: "Big Store"})
		e.addTxn(transactions.Draft{ID: "pay", AccountID: "a-chk", CategoryID: "c-sal", Day: c52Day(2026, 3, 19), Amount: c52Money(3000_00, "USD"), ComesIn: true, Payee: "Acme"})
		told := func() map[string]int64 {
			t.Helper()
			_, err := e.host.Notifications.Check(e.ctx)
			must(err)
			out := map[string]int64{}
			for _, tab := range []notifications.Tab{notifications.NeedsYou, notifications.Watching} {
				page, err := e.host.Notifications.Page(e.ctx, notifications.Lens{Tab: tab})
				must(err)
				for _, entry := range page.Entries {
					for _, a := range entry.Alerts {
						if notify.Lasting(a.RuleID) {
							out[a.About.ID] = a.Amount.Amount
						}
					}
				}
			}
			return out
		}
		refund := func(of string, minor int64) {
			t.Helper()
			id := "back-" + of
			e.addTxn(transactions.Draft{ID: id, AccountID: "a-chk", CategoryID: "c-shop", Day: c52Day(2026, 3, 19), Amount: c52Money(minor, "USD"), ComesIn: true, MoneyBack: true, Payee: "Big Store"})
			form, err := e.host.Transactions.Form(e.ctx, of, transactions.Seed{})
			must(err)
			_, err = e.host.Transactions.Link(e.ctx, transactions.Link{Transaction: transactions.Ref{ID: of, Stamp: form.Edit.Stamp}, Kind: transactions.LinkRefund, RecordID: id})
			must(err)
		}
		correct := func(id string, minor int64) {
			t.Helper()
			form, err := e.host.Transactions.Form(e.ctx, id, transactions.Seed{})
			must(err)
			draft := form.Edit.Draft
			draft.Amount = c52Money(minor, "USD")
			_, err = e.host.Transactions.Edit(e.ctx, transactions.Edit{Draft: draft, Stamp: form.Edit.Stamp})
			must(err)
		}
		if got := told(); len(got) != 2 || got["big"] != 800_00 || got["pay"] != 3000_00 {
			t.Fatalf("told %v at first", got)
		}
		return e, told, refund, correct
	}
	t.Run("a refund changes it", func(t *testing.T) {
		_, told, refund, _ := setup(t)
		refund("big", 200_00)
		if got := told(); got["big"] != 600_00 {
			t.Errorf("told %v, want 600.00 for the purchase", got)
		}
	})
	t.Run("a refund and a correction end it", func(t *testing.T) {
		_, told, refund, correct := setup(t)
		refund("big", 600_00)
		correct("pay", 50_00)
		if got := told(); len(got) != 0 {
			t.Errorf("told %v of payments that are small now", got)
		}
		correct("pay", 3000_00)
		if got := told(); got["pay"] != 3000_00 {
			t.Errorf("told %v after the pay was put right again", got)
		}
	})
	t.Run("an old one stays until its payment is deleted", func(t *testing.T) {
		e, told, refund, _ := setup(t)
		e.now = e.now.AddDate(0, 0, 45)
		refund("big", 600_00)
		if got := told(); got["big"] != 800_00 || got["pay"] != 3000_00 {
			t.Errorf("told %v, want both as they were", got)
		}
		form, err := e.host.Transactions.Form(e.ctx, "pay", transactions.Seed{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.host.Transactions.Remove(e.ctx, []transactions.Ref{{ID: "pay", Stamp: form.Edit.Stamp}}); err != nil {
			t.Fatal(err)
		}
		if got := told(); len(got) != 1 {
			t.Errorf("told %v, want only the purchase", got)
		}
	})
}
