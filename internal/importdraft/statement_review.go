// SPDX-License-Identifier: MIT

package importdraft

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
)

// StatementMeta carries optional statement-level dates and balances parsed from
// the source file (such as OFX DTSTART/DTEND/LEDGERBAL, #171).
type StatementMeta struct {
	StatementStart time.Time `json:"statementStart,omitempty"`
	StatementEnd   time.Time `json:"statementEnd,omitempty"`
	HasOpening     bool      `json:"hasOpening,omitempty"`
	OpeningMinor   int64     `json:"openingMinor,omitempty"`
	HasClosing     bool      `json:"hasClosing,omitempty"`
	ClosingMinor   int64     `json:"closingMinor,omitempty"`
	ClosingAsOf    time.Time `json:"closingAsOf,omitempty"`
}

// StatementReviewState summarizes one imported statement's review progress
// independently from balance reconciliation (#117, #171).
type StatementReviewState struct {
	DocumentID         string
	AccountID          string
	Currency           string
	StatementStart     time.Time
	StatementEnd       time.Time
	ClosingAsOf        time.Time
	FirstDate          time.Time
	LastDate           time.Time
	TotalRows          int
	ReviewedRows       int
	UnresolvedIDs      []string
	NextUnresolvedID   string
	AllRowsReviewed    bool
	HasOpeningBalance  bool
	OpeningMinor       int64
	HasClosingBalance  bool
	ClosingMinor       int64
	HasLedgerClosing   bool
	LedgerClosingMinor int64
	HasDifference      bool
	DifferenceMinor    int64
}

// BuildStatementReview scopes the review queue to the exact transactions
// imported by doc (regardless of whether their purchase dates fall outside the
// statement month), tracks row review decisions separately from balance
// reconciliation, and identifies the next unresolved row to resume at (#117).
func BuildStatementReview(
	doc domain.Document,
	account domain.Account,
	allTxns []domain.Transaction,
	hasOpening bool, openingMinor int64,
	hasClosing bool, closingMinor int64,
) StatementReviewState {
	return BuildStatementReviewWithMeta(doc, account, allTxns, StatementMeta{
		HasOpening:   hasOpening,
		OpeningMinor: openingMinor,
		HasClosing:   hasClosing,
		ClosingMinor: closingMinor,
	})
}

// BuildStatementReviewWithMeta evaluates one imported statement using its
// explicit statement window and closing balance as-of date when supplied (#171).
func BuildStatementReviewWithMeta(
	doc domain.Document,
	account domain.Account,
	allTxns []domain.Transaction,
	meta StatementMeta,
) StatementReviewState {
	out := StatementReviewState{
		DocumentID:        doc.ID,
		AccountID:         account.ID,
		Currency:          account.Currency,
		StatementStart:    meta.StatementStart,
		StatementEnd:      meta.StatementEnd,
		ClosingAsOf:       meta.ClosingAsOf,
		HasOpeningBalance: meta.HasOpening,
		OpeningMinor:      meta.OpeningMinor,
		HasClosingBalance: meta.HasClosing,
		ClosingMinor:      meta.ClosingMinor,
	}
	for _, tx := range allTxns {
		if doc.ID == "" || tx.SourceDocID != doc.ID {
			continue
		}
		if account.ID != "" && tx.AccountID != account.ID {
			continue
		}
		out.TotalRows++
		if out.FirstDate.IsZero() || tx.Date.Before(out.FirstDate) {
			out.FirstDate = tx.Date
		}
		if out.LastDate.IsZero() || tx.Date.After(out.LastDate) {
			out.LastDate = tx.Date
		}
		resolved := tx.Reviewed || tx.IsTransfer() || tx.CategoryID != "" || !tx.CountsInReports()
		if resolved {
			out.ReviewedRows++
		} else {
			out.UnresolvedIDs = append(out.UnresolvedIDs, tx.ID)
		}
	}
	if len(out.UnresolvedIDs) > 0 {
		out.NextUnresolvedID = out.UnresolvedIDs[0]
	}
	out.AllRowsReviewed = out.TotalRows > 0 && len(out.UnresolvedIDs) == 0

	if account.ID != "" {
		// Compare the account ledger at the explicit closing/statement end date
		// when provided, falling back to the latest imported transaction date (#171).
		asOf := meta.ClosingAsOf
		if asOf.IsZero() {
			asOf = meta.StatementEnd
		}
		if asOf.IsZero() {
			asOf = out.LastDate
		}
		bal, err := ledger.BalanceThrough(account, allTxns, asOf)
		if err == nil {
			out.HasLedgerClosing = true
			out.LedgerClosingMinor = bal.Amount
			if meta.HasClosing {
				out.HasDifference = true
				out.DifferenceMinor = bal.Amount - meta.ClosingMinor
			}
		}
	}
	return out
}
