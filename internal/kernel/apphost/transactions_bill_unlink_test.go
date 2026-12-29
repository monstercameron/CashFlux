// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestAPaymentTakenOffABillStaysOff checks that unlinking a payment from one due date of a weekly bill keeps the
// app from linking it by itself to another due date of the same bill when another payment is added, while another
// bill can still take it and linking by hand to the other date still works.
func TestAPaymentTakenOffABillStaysOff(t *testing.T) {
	forty, five := money.New(40_00, "USD"), money.New(5_00, "USD")
	for _, back := range []int{1, 2} {
		r := newTxnRun(t, 5, 1, map[string]int{})
		today := dateutil.CalendarDayUTC(r.h.Kernel.Today())
		payDay := today.AddDate(0, 0, -back)
		_, err := r.h.Transactions.Add(r.ctx, transactions.Draft{
			ID: "pay", AccountID: "chk", Amount: &forty, CategoryID: "c-food", Payee: "Shop", Day: payDay,
		})
		r.ok(err)
		d, err := r.h.Transactions.Transaction(r.ctx, "pay")
		r.ok(err)
		var linked *transactions.Belongs
		for i := range d.Belongs {
			if d.Belongs[i].Kind == transactions.LinkBill && d.Belongs[i].RecordID == "bill" {
				linked = &d.Belongs[i]
				break
			}
		}
		if linked == nil {
			t.Fatalf("paid %s: expected initial bill link", payDay.Format("2006-01-02"))
		}
		otherDue := linked.Due.AddDate(0, 0, -7)
		_, err = r.h.Transactions.Unlink(r.ctx, transactions.Link{
			Transaction: d.Ref, Kind: linked.Kind, RecordID: linked.RecordID, Due: linked.Due,
		})
		r.ok(err)
		_, err = r.h.Transactions.Add(r.ctx, transactions.Draft{
			ID: "cafe", AccountID: "chk", Amount: &five, CategoryID: "c-food", Payee: "Cafe", Day: today,
		})
		r.ok(err)
		after, err := r.h.Transactions.Transaction(r.ctx, "pay")
		r.ok(err)
		for _, b := range after.Belongs {
			if b.Kind == transactions.LinkBill && b.RecordID == "bill" {
				t.Fatalf("paid %s: payment returned to bill %s due %s after adding unrelated entry",
					payDay.Format("2006-01-02"), b.RecordID, b.Due.Format("2006-01-02"))
			}
		}
		// Linking by hand to the other due date stays possible.
		_, err = r.h.Transactions.Link(r.ctx, transactions.Link{
			Transaction: after.Ref, Kind: transactions.LinkBill, RecordID: "bill", Due: otherDue,
		})
		r.ok(err)
		manual, err := r.h.Transactions.Transaction(r.ctx, "pay")
		r.ok(err)
		foundManual := false
		for _, b := range manual.Belongs {
			if b.Kind == transactions.LinkBill && b.RecordID == "bill" && b.Due.Equal(otherDue) {
				foundManual = true
			}
		}
		if !foundManual {
			t.Fatalf("paid %s: manual link to %s did not stick: %+v", payDay.Format("2006-01-02"), otherDue.Format("2006-01-02"), manual.Belongs)
		}
	}

	// Another bill may still match the payment taken off the first bill.
	r := newTxnRun(t, 5, 1, map[string]int{})
	today := dateutil.CalendarDayUTC(r.h.Kernel.Today())
	payDay := today.AddDate(0, 0, -1)
	_, err := r.h.Transactions.Add(r.ctx, transactions.Draft{
		ID: "pay", AccountID: "chk", Amount: &forty, CategoryID: "c-food", Payee: "Shop", Day: payDay,
	})
	r.ok(err)
	d, err := r.h.Transactions.Transaction(r.ctx, "pay")
	r.ok(err)
	var linked *transactions.Belongs
	for i := range d.Belongs {
		if d.Belongs[i].Kind == transactions.LinkBill && d.Belongs[i].RecordID == "bill" {
			linked = &d.Belongs[i]
		}
	}
	if linked == nil {
		t.Fatalf("expected initial bill link")
	}
	_, err = r.h.Transactions.Unlink(r.ctx, transactions.Link{
		Transaction: d.Ref, Kind: linked.Kind, RecordID: linked.RecordID, Due: linked.Due,
	})
	r.ok(err)
	_, err = r.h.Recurring.Add(r.ctx, recurring.Draft{
		ID: "other-bill", Name: "Shop", Amount: dollars(-40_00), Cadence: domain.CadenceWeekly, NextDue: today.AddDate(0, 0, 2), AccountID: "chk", CategoryID: "c-food", PaysNoDebt: true,
	})
	r.ok(err)
	other, err := r.h.Transactions.Transaction(r.ctx, "pay")
	r.ok(err)
	var gotOther bool
	for _, b := range other.Belongs {
		if b.Kind == transactions.LinkBill && b.RecordID == "other-bill" {
			gotOther = true
		}
	}
	if !gotOther {
		t.Fatalf("expected another bill to still match unlinked payment, got %+v", other.Belongs)
	}
}
