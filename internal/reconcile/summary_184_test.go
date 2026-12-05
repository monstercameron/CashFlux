package reconcile

import "testing"

func TestSummarizeStatementMatchSeparatesOutstandingFromGap184(t *testing.T) {
	// Cleared balance $26,705.50 matches statement $26,705.50 while 16
	// outstanding items lift working balance to $29,854.70.
	got := SummarizeStatementMatch(2670550, 2670550, 2985470, 16)
	if !got.Reconciled {
		t.Fatal("expected Reconciled=true when cleared matches statement")
	}
	if got.ClearedGapMinor != 0 {
		t.Fatalf("expected ClearedGapMinor=0, got %d", got.ClearedGapMinor)
	}
	if got.UnclearedMinor != 314920 {
		t.Fatalf("expected UnclearedMinor=314920, got %d", got.UnclearedMinor)
	}
	if got.UnclearedCount != 16 {
		t.Fatalf("expected UnclearedCount=16, got %d", got.UnclearedCount)
	}

	// Genuine discrepancy: statement is $25.00 higher than cleared balance.
	unmatched := SummarizeStatementMatch(12500, 10000, 14000, 2)
	if unmatched.Reconciled {
		t.Fatal("expected Reconciled=false when statement differs from cleared")
	}
	if unmatched.ClearedGapMinor != 2500 {
		t.Fatalf("expected ClearedGapMinor=2500, got %d", unmatched.ClearedGapMinor)
	}
}
