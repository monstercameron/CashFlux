//go:build !js || !wasm

// SPDX-License-Identifier: MIT

package websync_test

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

var (
	madeAt   = regexp.MustCompile(`"createdAt": "[^"]*"`)
	ofAView  = regexp.MustCompile(`(?m)^.*"cashflux:saved-txn-views".*$`)
	timeless = func(books string) string { return ofAView.ReplaceAllString(madeAt.ReplaceAllString(books, ""), "") }
)

// One device removes a bill or a budget while the other one, which has not heard of it, still uses it. Both end with the
// same books. Undoing the removal from Activity, on either device, right away or a month later, gives the books of
// somebody who never removed it, and putting it back gives those after the removal. Only a view that the other device saved
// for it stays without it: sync had put that in order, not the removal.
func TestARemovalIsUndoneAfterASync(t *testing.T) {
	due := func(ctx context.Context, d *reviewDevice) time.Time {
		form, err := d.host.Recurring.Form(ctx, leavingID)
		d.must("form of the bill", err)
		return form.NextDue
	}
	pay := func(ctx context.Context, d *reviewDevice) {
		day := due(ctx, d)
		_, err := d.host.Recurring.Pay(ctx, recurring.Payment{ID: leavingID, Due: day, Amount: usd(5000), AccountID: "chk"})
		d.must("pay the bill", err)
	}
	buy := func(ctx context.Context, d *reviewDevice) { d.pay(ctx, "bought", "c1", 5000) }
	link := func(ctx context.Context, d *reviewDevice) {
		refs, err := d.host.Transactions.Refs(ctx, []string{"bought"})
		d.must("refs", err)
		_, err = d.host.Transactions.Link(ctx, transactions.Link{Transaction: refs[0], Kind: transactions.LinkBill, RecordID: leavingID, Due: due(ctx, d)})
		d.must("link the payment", err)
	}
	removeBill := func(ctx context.Context, d *reviewDevice) {
		_, err := d.host.Recurring.Remove(ctx, leavingID)
		d.must("remove the bill", err)
	}
	removeBudget := func(ctx context.Context, d *reviewDevice) {
		stamp, err := stampOf(ctx, d.host, kernel.Budgets, leavingID)
		d.must("stamp", err)
		_, err = d.host.Budgets.Remove(ctx, leavingID, stamp)
		d.must("remove the budget", err)
	}
	view := func(of transactions.View) func(context.Context, *reviewDevice) {
		return func(ctx context.Context, d *reviewDevice) {
			_, err := d.host.Transactions.SaveView(ctx, "of-it", "Of it", of)
			d.must("save a view", err)
		}
	}
	for _, tt := range []struct {
		name, table   string
		first         func(context.Context, *reviewDevice) // before, on one device
		remove, other func(context.Context, *reviewDevice)
	}{
		{"a bill without a payment, and the other device links one", "recurring", buy, removeBill, link},
		{"a bill that was paid, and the other device links another payment", "recurring", func(ctx context.Context, d *reviewDevice) { buy(ctx, d); pay(ctx, d) }, removeBill, link},
		{"a bill that was paid, and the other device saves a view of it", "recurring", pay, removeBill, view(transactions.View{BillID: leavingID})},
		{"a budget, and the other device saves a view of it", "budgets", nil, removeBudget, view(transactions.View{BudgetID: leavingID})},
	} {
		for _, removerFirst := range []bool{true, false} {
			for _, days := range []int{0, 31} {
				name := tt.name + map[bool]string{true: ", remover first", false: ", other first"}[removerFirst] + map[int]string{0: "", 31: ", a month later"}[days]
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					ctx := t.Context()
					devs := reviewCluster(t, ctx, "gone", seedNames(t, tt.table))
					a, b := devs[0], devs[1]
					if tt.first != nil {
						tt.first(ctx, a)
						reviewSettleAll(ctx, a, b)
					}
					base, err := a.app.ExportJSON()
					a.must("export", err)
					one := wrapReviewDevice(t, bootR2Device(t, ctx, newR2ServerWay(t, false), "one", r2BootOpts{setPasscode: true}))
					one.must("import", one.app.ImportJSON(base))
					tt.other(ctx, one)
					never := booksText(t, one.data())

					a.rec.list = nil
					tt.remove(ctx, a)
					gone := a.rec.list[0].EntryID
					tt.other(ctx, b)
					order := []*reviewDevice{a, b}
					if !removerFirst {
						order = []*reviewDevice{b, a}
					}
					for i := range 4 {
						if d := order[i%2]; d.sync(ctx) == settings.SyncConflict {
							d.must("combine", d.combine(ctx))
						}
					}
					assertReviewSame(t, a, b)
					after := booksText(t, a.data())
					if hidden(a.data(), tt.table, leavingID) == nil {
						t.Fatal("the books do not have what the months that are over count")
					}
					assertNowhere(t, ctx, "a", a, tt.table, leavingID)
					assertNowhere(t, ctx, "b", b, tt.table, leavingID)
					for _, d := range []*reviewDevice{a, b} {
						d.app.SetClock(func() time.Time { return testNow().AddDate(0, 0, days) })
					}
					for i, want := range []string{never, after, never} {
						d := devs[i%2]
						d.undo(ctx, gone)
						reviewSettleAll(ctx, d, devs[(i+1)%2])
						assertReviewSame(t, a, b)
						if got, want := timeless(booksText(t, d.data())), timeless(want); got != want {
							t.Fatalf("%s: %s", []string{"undone", "put back", "undone again"}[i], firstDifference(want, got))
						}
					}
				})
			}
		}
	}
}
