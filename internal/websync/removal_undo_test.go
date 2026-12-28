// SPDX-License-Identifier: MIT

package websync_test

import (
	"context"
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Whatever names a record, and whichever command removes it: the removal can be undone and put back, right away and
// from Activity, and the books are the same to the letter each time. Some removals leave a name behind on purpose, such
// as that of a holding in a dividend, or of a person in an old cost. That must not stand in the way.
func TestEveryRemovalIsUndoneAndPutBack(t *testing.T) {
	held := kernel.Holdings.Table()
	dividend := names(held, kernel.Transactions, "holdingId", func(id string) domain.Transaction {
		out := namedPayment(id)
		out.AccountID, out.CategoryID, out.Amount = "sav", "", usd(500)
		return out
	}, func(v *domain.Transaction, id string) { v.HoldingID = id })
	// A person can leave once nobody owes anybody, and the old cost and its payment go on saying who it was.
	settled := naming{to: kernel.Members.Table(), field: "a cost that is settled", put: func(tx *kernel.Tx, recordID, id string) error {
		cost := namedCost(recordID)
		cost.PayerID, cost.Shares = id, []domain.SharedExpenseShare{{MemberID: "third", Amount: usd(500)}}
		if err := kernel.Put(tx, kernel.SharedExpenses, cost); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Settlements, domain.Settlement{ID: recordID, FromID: "third", ToID: id, Amount: usd(500), Date: reviewDay(1), CreatedAt: reviewDay(1)})
	}}
	sellAll := func(ctx context.Context, h *apphost.Host) error {
		now, err := h.Investments.Holding(ctx, leavingID)
		if err == nil {
			_, err = h.Investments.Sell(ctx, investments.Order{ID: "sale", HoldingID: leavingID, Day: reviewDay(1), Shares: now.Shares, Received: usd(900), Stamp: now.Stamp})
		}
		return err
	}
	all := append(namings(), dividend, settled)
	for _, r := range append(removals(),
		removal{name: "a holding", table: held, remove: func(ctx context.Context, h *apphost.Host) error {
			_, err := h.Investments.Remove(ctx, leavingID)
			return err
		}},
		removal{name: "a holding that is sold", table: held, remove: sellAll},
		removal{name: "a sale", table: held, remove: func(ctx context.Context, h *apphost.Host) error {
			if err := sellAll(ctx, h); err != nil {
				return err
			}
			_, err := h.Investments.TakeBack(ctx, "sale")
			return err
		}},
	) {
		tried := 0
		for _, n := range all {
			if n.to != r.table {
				continue
			}
			t.Run(r.name+" in "+n.field, func(t *testing.T) {
				if removeAndUndo(t, r, n) {
					tried++
				}
			})
		}
		if tried == 0 && !r.alone {
			t.Errorf("%s was refused each time", r.name)
		}
	}
}

// removeAndUndo reports whether the removal went through. One that is refused changes nothing.
func removeAndUndo(t *testing.T, r removal, n naming) bool {
	ctx := t.Context()
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	app, err := appstate.New(io.Discard, false)
	must("open", err)
	must("import", app.ImportJSON(seedNames(t, r.table)))
	var last kernel.Receipt
	h, err := apphost.New(app, apphost.Options{Observers: []kernel.Observer{lastReceipt{&last}}})
	must("host", err)
	do := func(plan func(tx *kernel.Tx) error) {
		t.Helper()
		_, err := h.Kernel.Do(ctx, kernel.Command{Name: "test.names", Needs: kernel.ManageMembers, Plan: plan})
		must("name it", err)
	}
	if r.table == kernel.Holdings.Table() {
		do(func(tx *kernel.Tx) error {
			account, err := kernel.Require(tx, kernel.Accounts, "sav")
			if err != nil {
				return err
			}
			account.Type = domain.TypeInvestment
			if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Holdings, domain.Holding{ID: leavingID, AccountID: "sav", Name: "Fund", Shares: 2, CostBasisMinor: 700, HoldingDetails: domain.HoldingDetails{Currency: "USD"}})
		})
	}
	do(func(tx *kernel.Tx) error { return n.put(tx, "names-it", leavingID) })
	books := func() string {
		t.Helper()
		raw, err := app.ExportJSON()
		must("export", err)
		ds, err := store.Import(raw)
		must("read", err)
		return booksText(t, ds)
	}
	same := func(what, want string) {
		t.Helper()
		if got := books(); got != want {
			t.Errorf("%s: %s", what, firstDifference(want, got))
		}
	}
	before := books()
	if err := r.remove(ctx, h); err != nil {
		same("refused", before)
		t.Logf("refused: %v", err)
		return false
	}
	removal := last
	after := books()
	if r.name == "a sale" { // what is undone is only that it was taken back
		undone, err := h.Kernel.Undo(ctx, removal)
		must("undo", err)
		_, err = h.Kernel.Undo(ctx, undone)
		must("put back", err)
		same("put back", after)
		return true
	}
	undone, err := h.Kernel.Undo(ctx, removal)
	must("undo", err)
	same("undone", before)
	_, err = h.Kernel.Undo(ctx, undone)
	must("put back", err)
	same("put back", after)
	for _, want := range []string{before, after} {
		_, err := h.Kernel.Reverse(ctx, removal.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil })
		must("from Activity", err)
		same("from Activity", want)
	}
	return true
}

type lastReceipt struct{ to *kernel.Receipt }

func (l lastReceipt) Committed(_ context.Context, receipt kernel.Receipt) { *l.to = receipt }
