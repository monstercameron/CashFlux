// SPDX-License-Identifier: MIT

package accounts

import "github.com/monstercameron/CashFlux/internal/money"

// AfterReason says why finishing a reconciliation changes today's balance.
type AfterReason string

// The reasons why finishing a reconciliation can change today's balance.
const (
	// AfterUnchanged means today's balance stays the same or no statement is compared.
	AfterUnchanged AfterReason = ""
	// AfterOpen means unticked payments on or before the statement day leave a different balance today.
	AfterOpen AfterReason = "open"
	// AfterReplaced means finishing removes an earlier provisional balance correction.
	AfterReplaced AfterReason = "replaced"
	// AfterInterest means booking the statement adjustment recalculates later booked loan interest.
	AfterInterest AfterReason = "interest"
)

// AfterEffect describes how finishing a reconciliation changes today's balance, or stays zero when unchanged.
type AfterEffect struct {
	Standing       Standing
	Reason         AfterReason
	Open           int
	InterestMonths int
}

// ReadyToFinish reports that the statement already matches with no unticked transactions on or before
// its day and no ticked rows kept as corrections that need review.
func (r Reconciliation) ReadyToFinish() bool {
	return r.Matches && len(r.Open) == 0 && !(r.KeepingCorrections && len(r.Ticked) > 0)
}

// AfterFinish describes how FinishReconciliation changes today's balance when the statement matches.
func (r Reconciliation) AfterFinish() AfterEffect { return r.afterEffect(r.After, true, 0) }

// AfterAdjusting describes how AdjustToStatement followed by FinishReconciliation changes today's balance.
func (r Reconciliation) AfterAdjusting() AfterEffect {
	return r.afterEffect(r.AfterAdjust, true, r.AdjustInterestMonths)
}

// AfterAccepting describes how finishing with an unexplained difference changes today's balance.
// Because no adjustment is booked, unticked payments do not explain a balance change.
func (r Reconciliation) AfterAccepting() AfterEffect { return r.afterEffect(r.After, false, 0) }

func (r Reconciliation) afterEffect(after money.Money, withOpen bool, interestMonths int) AfterEffect {
	if !r.Compared || after == r.Today {
		return AfterEffect{}
	}
	stand := ledgerStanding(after, r.Debt)
	if withOpen && len(r.Open) > 0 {
		return AfterEffect{Standing: stand, Reason: AfterOpen, Open: len(r.Open)}
	}
	if r.ReplacingCorrections {
		return AfterEffect{Standing: stand, Reason: AfterReplaced}
	}
	if interestMonths > 0 && r.Debt {
		return AfterEffect{Standing: stand, Reason: AfterInterest, InterestMonths: interestMonths}
	}
	return AfterEffect{}
}

// ledgerStanding reads a ledger-signed balance (where debt owed is negative) into a Standing.
func ledgerStanding(balance money.Money, debt bool) Standing {
	switch {
	case debt && balance.IsPositive():
		return Standing{Kind: InFavor, Amount: balance}
	case debt:
		return Standing{Kind: Owes, Amount: absMoney(balance)}
	case balance.IsNegative():
		return Standing{Kind: BelowZero, Amount: absMoney(balance)}
	default:
		return Standing{Kind: Holds, Amount: balance}
	}
}
