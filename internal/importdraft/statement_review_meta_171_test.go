// SPDX-License-Identifier: MIT

package importdraft

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBuildStatementReviewWithMetaUsesClosingAsOfDate171(t *testing.T) {
	acct := domain.Account{
		ID:             "a1",
		Name:           "Joint Checking",
		Currency:       "USD",
		OpeningBalance: money.New(100000, "USD"),
	}
	doc := domain.Document{ID: "doc-1", AccountID: "a1"}
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "a1", SourceDocID: "doc-1", Date: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(-3200, "USD")},
		{ID: "t2", AccountID: "a1", SourceDocID: "doc-1", Date: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC), Amount: money.New(-1200, "USD")},
		{ID: "t3", AccountID: "a1", SourceDocID: "doc-1", Date: time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC), Amount: money.New(500, "USD")},
		// Another transaction on Nov 25 (between last imported purchase Nov 19 and closing Nov 30).
		{ID: "t4", AccountID: "a1", Date: time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC), Amount: money.New(-1000, "USD")},
	}
	meta := StatementMeta{
		StatementStart: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		StatementEnd:   time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		HasClosing:     true,
		ClosingMinor:   96100,
		ClosingAsOf:    time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
	}
	rev := BuildStatementReviewWithMeta(doc, acct, txns, meta)
	if !rev.HasClosingBalance || rev.ClosingMinor != 96100 {
		t.Fatalf("closing = has:%v minor:%d, want true/96100", rev.HasClosingBalance, rev.ClosingMinor)
	}
	// Ledger balance through Nov 30 = 1000 - 32 - 12 + 5 - 10 = $951.00; diff vs $961.00 = -$10.00.
	if !rev.HasLedgerClosing || rev.LedgerClosingMinor != 95100 || !rev.HasDifference || rev.DifferenceMinor != -1000 {
		t.Fatalf("ledger=%d diff=%d hasDiff=%v, want 95100/-1000/true", rev.LedgerClosingMinor, rev.DifferenceMinor, rev.HasDifference)
	}
	if rev.StatementEnd.Day() != 30 || rev.LastDate.Day() != 19 {
		t.Fatalf("dates = stmtEnd:%v lastTxn:%v, want Nov 30 / Nov 19", rev.StatementEnd, rev.LastDate)
	}
}
