// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The page of a bill and the page of a transaction take the same matches apart, and leave the same household.
func TestUnmatchAndUnlinkAreAlike(t *testing.T) {
	due := today().AddDate(0, 0, -3)
	for name, c := range map[string]struct {
		day    time.Time
		count  int
		reopen bool
	}{
		"with a day":    {due, 1, true},
		"another day":   {due.AddDate(0, 0, -7), 1, true},
		"without a day": {time.Time{}, 2, true},
		"a wrong day":   {due.AddDate(0, 0, 7), 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			run := func(do func(*Host) (kernel.Receipt, error)) (links, bill string, notices int) {
				t.Helper()
				gym := domain.Recurring{ID: "gym", Label: "Gym", Amount: money.New(-3000, "USD"), Cadence: domain.CadenceWeekly, NextDue: due.AddDate(0, 0, 7), AccountID: "checking"}
				app := upkeepApp(t, gym)
				if err := app.Store().PutTransaction(domain.Transaction{ID: "paid", AccountID: "checking", Date: due, Payee: "Other", Desc: "Other", Amount: money.New(-3000, "USD")}); err != nil {
					t.Fatal(err)
				}
				for _, on := range []time.Time{due.AddDate(0, 0, -7), due} {
					if err := app.Store().PutTxnLink(domain.BillLink("gym", on, "paid", due)); err != nil {
						t.Fatal(err)
					}
				}
				host, err := New(app, Options{})
				if err != nil {
					t.Fatal(err)
				}
				receipt, err := do(host)
				if (err == nil) != (c.count > 0) {
					t.Fatalf("taken apart: %v, %v", receipt, err)
				}
				left := app.TxnLinks()
				if len(left) != 2-c.count {
					t.Errorf("%d matches are left", len(left))
				}
				raw, err := json.Marshal(left)
				if err != nil {
					t.Fatal(err)
				}
				var next time.Time
				for _, item := range app.Recurring() {
					next = item.NextDue
				}
				if c.reopen != next.Before(gym.NextDue) {
					t.Errorf("next is %s", next)
				}
				return string(raw), next.String(), len(receipt.Notices)
			}
			links, next, notices := run(func(h *Host) (kernel.Receipt, error) {
				return h.Recurring.Unmatch(t.Context(), recurring.Match{TransactionID: "paid", ItemID: "gym", Due: c.day})
			})
			alsoLinks, alsoNext, alsoNotices := run(func(h *Host) (kernel.Receipt, error) {
				d, err := h.Transactions.Transaction(t.Context(), "paid")
				if err != nil {
					t.Fatal(err)
				}
				return h.Transactions.Unlink(t.Context(), transactions.Link{Transaction: d.Ref, Kind: transactions.LinkBill, RecordID: "gym", Due: c.day})
			})
			if links != alsoLinks || next != alsoNext || notices != alsoNotices || (notices > 0) != (c.count > 1) {
				t.Errorf("the bill: %s %s %d\nthe transaction: %s %s %d", links, next, notices, alsoLinks, alsoNext, alsoNotices)
			}
		})
	}
}
