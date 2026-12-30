// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestPass5Sync_F2_DeleteManualMatchedPaymentAfterCancel verifies two-device websync reaches
// !hasPayment && isCancelled and releases the entire $600 set-aside fund ($0 stuck on both devices).
func TestPass5Sync_F2_DeleteManualMatchedPaymentAfterCancel(t *testing.T) {
	ctx := t.Context()
	ptr := func(m money.Money) *money.Money { return &m }
	a, b, ha, hb, clock := f10SetupTwoDevices(t, ctx, "pass5-f2-seq", f10Day(1, 2).Add(12*time.Hour))
	if _, err := ha.Budgets.Add(ctx, budgets.Draft{
		ID: "food", Name: "Food", CategoryIDs: []string{"food"}, OwnerID: budgets.Shared,
		Period: budgets.Monthly, Amount: f10USD(5000_00), Day: f10Day(1, 1),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Kernel.Do(ctx, kernel.Command{Name: "test.bill", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Recurring, domain.Recurring{
			ID: "ins", Label: "Insurance", Amount: f10USD(-600_00), Cadence: domain.CadenceYearly,
			NextDue: f10Day(2, 28), AccountID: "chk", CategoryID: "food",
			SmoothIntoBudgets: true, CreatedAt: f10Day(1, 2),
		})
	}}); err != nil {
		t.Fatal(err)
	}
	// Feb 28: enter manual $600 payment -> auto-matched to ins|2026-02-28 via TxnLinkBillMatch.
	*clock = f10Day(2, 28).Add(12 * time.Hour)
	if _, err := ha.Transactions.Add(ctx, transactions.Draft{
		ID: "man-pay", AccountID: "chk", CategoryID: "food", Day: f10Day(2, 28),
		Amount: ptr(f10USD(600_00)), Payee: "Insurance",
	}); err != nil {
		t.Fatal(err)
	}
	f10SyncBoth(t, ctx, a, b)

	// Mar 5: Device B cancels Insurance and syncs to Device A.
	*clock = f10Day(3, 5).Add(12 * time.Hour)
	if _, err := hb.Recurring.Cancel(ctx, "Insurance"); err != nil {
		t.Fatal(err)
	}
	f10SyncBoth(t, ctx, b, a)

	// Mar 6: Device A deletes the manual matched payment and syncs to Device B.
	*clock = f10Day(3, 6).Add(12 * time.Hour)
	refs, err := ha.Transactions.Refs(ctx, []string{"man-pay"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Transactions.Remove(ctx, refs); err != nil {
		t.Fatal(err)
	}
	f10SyncBoth(t, ctx, a, b)

	// May 3: verify BOTH devices reached !hasPayment && isCancelled with $0 stuck.
	*clock = f10Day(5, 3).Add(12 * time.Hour)
	reached := 0
	for label, h := range map[string]*apphost.Host{"A": ha, "B": hb} {
		txns, err := kernel.Query(ctx, h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
			return kernel.List(r, kernel.Transactions)
		})
		if err != nil {
			t.Fatal(err)
		}
		cancels, err := kernel.Query(ctx, h.Kernel, func(r kernel.Reader) ([]domain.SubscriptionCancellation, error) {
			return kernel.List(r, kernel.Cancellations)
		})
		if err != nil {
			t.Fatal(err)
		}
		hasPayment := len(txns) == 2
		isCancelled := len(cancels) == 1
		if hasPayment || !isCancelled {
			t.Fatalf("Device %s: expected !hasPayment && isCancelled, got hasPayment=%v isCancelled=%v (txns=%d cancels=%d)",
				label, hasPayment, isCancelled, len(txns), len(cancels))
		}
		reached++
		var total int64
		for _, m := range []time.Month{1, 2, 3, 4} {
			first := f10Day(m, 1)
			last := first.AddDate(0, 1, -1)
			pg, err := h.Budgets.Page(ctx, budgets.View{From: first, To: last})
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range pg.Budgets {
				if l.ID == "food" {
					total += l.Spent.Amount + l.SetAside.Amount + l.PaidByTransfer.Amount
				}
			}
		}
		t.Logf("Device %s: hasPayment=%v isCancelled=%v total=%d", label, hasPayment, isCancelled, total)
		if total != 0 {
			t.Errorf("Device %s: ORPHANED FUND! payment deleted + bill cancelled left %d cents stuck (want 0)", label, total)
		}
	}
	if reached != 2 {
		t.Fatalf("reached=%d, want 2", reached)
	}
}
