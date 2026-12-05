// SPDX-License-Identifier: MIT

package txnclassify

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLinkReciprocalTransferPairsCountsMovedOnceAndClearsUnpaired(t *testing.T) {
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Currency: "USD"},
		{ID: "card", Name: "Card", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD"},
	}
	outLeg := domain.Transaction{
		ID: "t-chk", AccountID: "chk", TransferAccountID: "card",
		Date: pairDay, Amount: money.New(-10000, "USD"),
	}
	// On a positive-owed card, a $100 payment is booked as -10000 (reducing debt).
	inLeg := domain.Transaction{
		ID: "t-card", AccountID: "card", TransferAccountID: "chk",
		Date: pairDay, Amount: money.New(-10000, "USD"),
	}
	seq := 0
	nextID := func() string { seq++; return fmt.Sprintf("grp-%d", seq) }

	// Case 1: both legs classified together in one bulk write.
	linked := LinkReciprocalTransferPairs([]domain.Transaction{outLeg, inLeg}, nil, accounts, nextID)
	if len(linked) != 2 {
		t.Fatalf("len(linked) = %d, want 2", len(linked))
	}
	if linked[0].TransferGroupID == "" || linked[0].TransferGroupID != linked[1].TransferGroupID {
		t.Fatalf("expected shared TransferGroupID, got %q and %q", linked[0].TransferGroupID, linked[1].TransferGroupID)
	}
	sum := SummarizeVisibleTransfersWithAccounts(linked, accounts)
	if sum.UnpairedRows != 0 || len(sum.Pairs) != 1 {
		t.Fatalf("summary = %+v, want 1 confirmed pair and 0 unpaired rows", sum)
	}
	counted := 0
	for _, c := range sum.CountedRows {
		if c {
			counted++
		}
	}
	if counted != 1 {
		t.Fatalf("counted rows = %d, want 1 (moved once, not twice)", counted)
	}

	// Case 2: second leg classified later while first leg is already in ledger.
	linkedSecond := LinkReciprocalTransferPairs([]domain.Transaction{inLeg}, []domain.Transaction{outLeg}, accounts, nextID)
	if len(linkedSecond) != 2 {
		t.Fatalf("expected existing counterpart to be updated atomically, got %d rows", len(linkedSecond))
	}
	if linkedSecond[0].TransferGroupID == "" || linkedSecond[0].TransferGroupID != linkedSecond[1].TransferGroupID {
		t.Fatalf("expected existing counterpart to share TransferGroupID, got %+v", linkedSecond)
	}
}
