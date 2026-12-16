// SPDX-License-Identifier: MIT

package contradict

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// TestTransferIndexPoolsMatchWholeLedger proves the index is invisible to
// transferpair: for every transfer leg, Declared and For over the narrowed
// pools return exactly what they return over the whole ledger. The ledger adds
// legs whose only counterpart is a plain same-amount row on the other account,
// so For's heuristic match path (not just Unmatched) is exercised.
func TestTransferIndexPoolsMatchWholeLedger(t *testing.T) {
	d := syntheticTransfers(36, 3)
	at := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	extra := []domain.Transaction{
		{ID: "x-out", AccountID: "chk", TransferAccountID: "sav", Amount: money.New(-12345, "USD"), Date: at, Desc: "to savings"},
		{ID: "x-in", AccountID: "sav", Amount: money.New(12345, "USD"), Date: at.AddDate(0, 0, 1), Desc: "deposit"},
		{ID: "y-out", AccountID: "chk", TransferAccountID: "card", Amount: money.New(-777, "USD"), Date: at, Desc: "card payment x9012"},
		{ID: "y-in", AccountID: "card", Amount: money.New(777, "USD"), Date: at.AddDate(0, 0, 2), Desc: "payment"},
		{ID: "y-in2", AccountID: "card", Amount: money.New(777, "USD"), Date: at.AddDate(0, 0, 3), Desc: "payment"},
		{ID: "z-zero", AccountID: "chk", TransferAccountID: "sav", Amount: money.New(0, "USD"), Date: at, Desc: "zero"},
	}
	d.Transactions = append(d.Transactions, extra...)

	idx := newTransferIndex(d.Transactions)
	legs, matched := 0, 0
	for _, leg := range d.Transactions {
		if !leg.IsTransfer() {
			continue
		}
		legs++
		wantPartner, wantOK := transferpair.Declared(leg, d.Transactions)
		gotPartner, gotOK := transferpair.Declared(leg, idx.declaredPool(leg))
		if wantOK != gotOK || !reflect.DeepEqual(wantPartner, gotPartner) {
			t.Fatalf("Declared(%s) differs over the index pool", leg.ID)
		}
		want := transferpair.For(leg, d.Transactions, d.Accounts)
		got := transferpair.For(leg, idx.matchPool(leg), d.Accounts)
		if !reflect.DeepEqual(want, got) {
			t.Fatalf("For(%s) differs over the index pool:\nwant %+v\n got %+v", leg.ID, want, got)
		}
		if want.Confidence != transferpair.Unmatched && leg.TransferGroupID == "" {
			matched++
		}
	}
	if legs == 0 || matched == 0 {
		t.Fatalf("fixture must reach For's heuristic matches (legs=%d, ungrouped matched=%d)", legs, matched)
	}
}
