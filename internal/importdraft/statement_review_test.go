// SPDX-License-Identifier: MIT

package importdraft

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBuildStatementReviewTracksRowsSeparatelyFromBalanceDifference(t *testing.T) {
	acct := domain.Account{
		ID:             "chk",
		Name:           "Checking",
		Class:          domain.ClassAsset,
		Currency:       "USD",
		OpeningBalance: money.New(100000, "USD"), // $1,000.00
	}
	// One row has a purchase date in the prior month (Feb 28) posted on the March statement.
	t1 := domain.Transaction{ID: "t1", AccountID: "chk", SourceDocID: "doc-1", Date: time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC), Amount: money.New(-5000, "USD"), CategoryID: "c-food", Reviewed: true}
	t2 := domain.Transaction{ID: "t2", AccountID: "chk", SourceDocID: "doc-1", Date: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(-2000, "USD"), CategoryID: "", Reviewed: false}
	doc := domain.Document{ID: "doc-1", AccountID: "chk", RowsLinked: true}

	// Ledger closing = $1,000 - $50 - $20 = $930.00. Statement closing = $925.00 -> $5.00 diff.
	st := BuildStatementReview(doc, acct, []domain.Transaction{t1, t2}, true, 100000, true, 92500)
	if st.TotalRows != 2 || st.ReviewedRows != 1 || st.AllRowsReviewed {
		t.Fatalf("progress = %d/%d all=%v, want 1/2 false", st.ReviewedRows, st.TotalRows, st.AllRowsReviewed)
	}
	if st.NextUnresolvedID != "t2" {
		t.Fatalf("NextUnresolvedID = %q, want t2", st.NextUnresolvedID)
	}
	if !st.HasDifference || st.DifferenceMinor != 500 {
		t.Fatalf("difference = %v/%d, want true/500 ($5.00)", st.HasDifference, st.DifferenceMinor)
	}

	// Mark t2 reviewed: AllRowsReviewed becomes true while the $5 difference remains visible!
	t2.Reviewed = true
	stDone := BuildStatementReview(doc, acct, []domain.Transaction{t1, t2}, false, 0, true, 92500)
	if !stDone.AllRowsReviewed || stDone.NextUnresolvedID != "" {
		t.Fatalf("expected AllRowsReviewed=true and no next unresolved, got %+v", stDone)
	}
	if stDone.HasOpeningBalance {
		t.Fatal("missing opening balance must remain marked unavailable")
	}
	if !stDone.HasDifference || stDone.DifferenceMinor != 500 {
		t.Fatalf("difference after all rows reviewed = %v/%d, want true/500", stDone.HasDifference, stDone.DifferenceMinor)
	}
}
