// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// C680: the pair has to be findable by IDENTITY, not by resemblance. Every test
// here is a case where resemblance fails and identity does not.

func TestCreateTransferPairGivesBothLegsOneGroupID(t *testing.T) {
	a, outLeg, inLeg := seedTransferPair(t)
	_ = a
	if outLeg.TransferGroupID == "" {
		t.Fatal("out leg carries no group id")
	}
	if outLeg.TransferGroupID != inLeg.TransferGroupID {
		t.Errorf("group ids differ: %q vs %q", outLeg.TransferGroupID, inLeg.TransferGroupID)
	}
}

// The C629 case, now solved by identity rather than by passing the pre-edit copy:
// an edited amount stops the legs looking reciprocal, and the group id does not care.
func TestGroupIDSurvivesAnAmountEdit(t *testing.T) {
	a, outLeg, inLeg := seedTransferPair(t)

	edited := outLeg
	edited.Amount = money.New(-12000, "USD")
	if err := a.PutTransactionWithTransferPair(outLeg, edited); err != nil {
		t.Fatalf("edit: %v", err)
	}
	gotOut, _ := legByID(a, outLeg.ID)
	gotIn, _ := legByID(a, inLeg.ID)
	if gotOut.TransferGroupID == "" || gotOut.TransferGroupID != gotIn.TransferGroupID {
		t.Errorf("group ids after edit: out=%q in=%q — the relationship was lost",
			gotOut.TransferGroupID, gotIn.TransferGroupID)
	}
	// And the amounts still mirror, which is what the id exists to keep possible.
	if gotIn.Amount.Amount != 12000 {
		t.Errorf("in leg = %d, want 12000", gotIn.Amount.Amount)
	}
}
