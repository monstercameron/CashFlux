// SPDX-License-Identifier: MIT

package importdraft

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/importai"
	"github.com/monstercameron/CashFlux/internal/staging"
)

// StatementCheckStatus describes whether extracted statement rows reconcile to
// the document's opening and closing balances (#275).
type StatementCheckStatus string

const (
	StatementCheckMatched         StatementCheckStatus = "matched"
	StatementCheckDiscrepancy     StatementCheckStatus = "discrepancy"
	StatementCheckMissingBalances StatementCheckStatus = "missing_balances"
)

// StatementCheck is the pure, deterministic completeness check for a PDF
// statement extraction (#275).
type StatementCheck struct {
	Status             StatementCheckStatus
	ExpectedNetMinor   int64
	ExtractedNetMinor  int64
	DifferenceMinor    int64 // ExtractedNetMinor - ExpectedNetMinor
	InterestMinor      int64
	HasInterest        bool
	MatchesInterestGap bool
	MissingOpening     bool
	MissingClosing     bool
	Currency           string
}

// ReconcileStatementBalances compares the sum of extracted row amounts against
// the movement implied by the statement's opening and closing balances (#275).
//
// For liability (credit card) statements, opening and closing balances are
// printed as positive amounts owed (or negative for a credit balance), so an
// increase in balance owed from opening to closing is a negative net cardholder
// movement (opening - closing). For asset statements, an increase in balance is
// a positive net movement (closing - opening).
func ReconcileStatementBalances(rows []extract.Row, bal importai.StatementBalances, isLiability bool, cur string, units currency.Units) StatementCheck {
	dec := units.Decimals(cur)
	out := StatementCheck{Currency: cur}

	openMinor, openErr := staging.ParseAmount(strings.TrimSpace(bal.OpeningBalance), dec)
	closeMinor, closeErr := staging.ParseAmount(strings.TrimSpace(bal.ClosingBalance), dec)
	out.MissingOpening = strings.TrimSpace(bal.OpeningBalance) == "" || openErr != nil
	out.MissingClosing = strings.TrimSpace(bal.ClosingBalance) == "" || closeErr != nil

	if intStr := strings.TrimSpace(bal.InterestCharged); intStr != "" {
		if intMinor, err := staging.ParseAmount(intStr, dec); err == nil && intMinor != 0 {
			if intMinor < 0 {
				intMinor = -intMinor
			}
			out.InterestMinor = intMinor
			out.HasInterest = true
		}
	}

	var extracted int64
	for _, r := range rows {
		if amt, err := staging.ParseAmount(strings.TrimSpace(r.Amount), dec); err == nil {
			extracted += amt
		}
	}
	out.ExtractedNetMinor = extracted

	if out.MissingOpening || out.MissingClosing {
		out.Status = StatementCheckMissingBalances
		return out
	}

	if isLiability {
		// Card balance owed increased (e.g. 1000 -> 1142.50): net cardholder
		// activity is -142.50 (opening - closing).
		out.ExpectedNetMinor = openMinor - closeMinor
	} else {
		out.ExpectedNetMinor = closeMinor - openMinor
	}
	out.DifferenceMinor = out.ExtractedNetMinor - out.ExpectedNetMinor
	if out.DifferenceMinor == 0 {
		out.Status = StatementCheckMatched
		return out
	}
	out.Status = StatementCheckDiscrepancy
	if out.HasInterest {
		gap := out.DifferenceMinor
		if gap < 0 {
			gap = -gap
		}
		out.MatchesInterestGap = gap == out.InterestMinor
	}
	return out
}

// IsLikelyCardRepayment reports whether a positive cardholder-signed row on a
// liability (credit card) account looks like a payment toward the balance rather
// than a merchant refund or earned income (#276).
func IsLikelyCardRepayment(acc domain.Account, description string, statedMinor int64) bool {
	if !acc.IsLiability() || statedMinor <= 0 {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(description))
	if lower == "" {
		return false
	}
	// Exclude clear merchant refunds, returns, rebates, and rewards.
	for _, exclude := range []string{
		"refund", "return", "rebate", "cashback", "cash back",
		"reward", "reversal", "dispute", "merchant credit", "statement credit",
		"credit adjustment", "price adjustment",
	} {
		if strings.Contains(lower, exclude) {
			return false
		}
	}
	// Match explicit card repayment language.
	for _, cue := range []string{
		"payment", "principal", "autopay", "auto pay", "auto-pay",
		"online pmt", "card pmt", "ach pmt", "bill pay", "billpay",
		"epay", "e-pay", "thank you", "payoff", "pay off",
	} {
		if strings.Contains(lower, cue) {
			return true
		}
	}
	return false
}

// RowErrorForReview returns the row-level error to display in the import review
// table (#277). When no batch destination account has been chosen yet and the
// row itself did not specify an account, the repetitive "unknown account \"\""
// error is suppressed so the single batch-level account prompt carries it
// instead. An explicit invalid account embedded in row.AccountID is still shown.
func RowErrorForReview(row extract.Row, importAcctID string, staged, failed map[string]string) string {
	if msg := failed[row.ID]; msg != "" {
		return msg
	}
	msg := staged[row.ID]
	if msg == "" {
		return ""
	}
	if strings.TrimSpace(importAcctID) == "" && strings.TrimSpace(row.AccountID) == "" &&
		strings.Contains(msg, `unknown account ""`) {
		return ""
	}
	return msg
}
