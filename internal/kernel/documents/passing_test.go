// SPDX-License-Identifier: MIT

package documents

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The files of both accounts have their side of a transfer. When one is taken back, the other side stays
// and is what its own file says.
func TestTheOtherSideStaysWithItsOwnFile(t *testing.T) {
	for _, moved := range []bool{false, true} {
		h := newHome(t)
		h.typed("pay", on(time.June, 14), "PAY", 2000_00)
		r := h.read("from", "checking", "06/15/2026,TO SAVINGS,-200.00\n06/14/2026,PAY,2000.00\n")
		h.decide("from", Decision{Kind: Transfer, AccountID: "savings"}, r.Lines.New[0].ID)
		h.add("from")
		r = h.read("to", "savings", "06/16/2026,FROM CHECKING,200.00\n")
		for _, q := range r.Questions {
			if q.Open {
				h.ok(h.s.Answer(t.Context(), "to", q.Kind, SignMinus))
			}
		}
		h.decide("to", Decision{Kind: Same}, r.Lines.Need[0].ID)
		h.add("to")
		other := h.details("to").Lines.Here[0].TransactionID
		if moved {
			h.change(other, func(x *domain.Transaction) { x.Note = "for the holidays" })
		}
		h.ok(h.s.TakeBack(t.Context(), "from", ChangedRemove))
		all := kerneltest.All(t, h.Fixture, kernel.Transactions)
		all = slices.DeleteFunc(all, func(x domain.Transaction) bool { return x.ID == "pay" })
		if len(all) != 1 || all[0].ID != other || all[0].IsTransfer() || all[0].Amount.Amount != 200_00 || all[0].SourceDocID != "to" {
			t.Fatalf("got %+v", all)
		}
		if !moved && (all[0].Desc != "FROM CHECKING" || all[0].Payee != "" || !all[0].Date.Equal(on(time.June, 16))) {
			t.Errorf("it is not what the file says: %+v", all[0])
		}
		if moved && all[0].Note == "" {
			t.Errorf("what a person wrote is gone: %+v", all[0])
		}
		if d := h.details("to"); d.Counts != (Counts{Lines: 1, New: 1}) || !moved && d.Changed != 0 {
			t.Errorf("got %+v", d.Row)
		}
		h.ok(h.s.TakeBack(t.Context(), "to", ChangedRemove))
		h.want("checking 06-14 PAY 2000.00")
	}
}
