// SPDX-License-Identifier: MIT

package importdraft

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
)

// StatementReviewState summarizes one imported statement's review progress
// independently from balance reconciliation (#117).
type StatementReviewState struct {
	DocumentID         string
	AccountID          string
	Currency           string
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
	out := StatementReviewState{
		DocumentID:        doc.ID,
		AccountID:         account.ID,
		Currency:          account.Currency,
		HasOpeningBalance: hasOpening,
		OpeningMinor:      openingMinor,
		HasClosingBalance: hasClosing,
		ClosingMinor:      closingMinor,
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
		bal, err := ledger.BalanceThrough(account, allTxns, out.LastDate)
		if err == nil {
			out.HasLedgerClosing = true
			out.LedgerClosingMinor = bal.Amount
			if hasClosing {
				out.HasDifference = true
				out.DifferenceMinor = bal.Amount - closingMinor
			}
		}
	}
	return out
}
