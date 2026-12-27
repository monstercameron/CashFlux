// SPDX-License-Identifier: MIT

package accountedit

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// SignChanged reports whether next would read the amounts already booked on the account the other
// way round: as something owned instead of owed, or with the sign of a debt turned.
func SignChanged(prior, next domain.Account) bool {
	if prior.Class != next.Class {
		return true
	}
	return next.IsLiability() && KeepSign(prior, next).LiabilitySign != prior.WithLiabilitySign().LiabilitySign
}

// KeepSign returns next with the sign convention its debt already had, so correcting the opening
// balance never turns the debt around. A new debt gets its convention from the opening balance.
func KeepSign(prior, next domain.Account) domain.Account {
	if next.IsLiability() && next.LiabilitySign == "" && prior.IsLiability() {
		next.LiabilitySign = prior.WithLiabilitySign().LiabilitySign
	}
	return next.WithLiabilitySign()
}

// Holders are the records that carry money in the currency of an account without naming it.
type Holders struct {
	Transactions []domain.Transaction
	Holdings     []domain.Holding
	Sales        []domain.RealizedSale
	Recurring    []domain.Recurring
	Goals        []domain.Goal
	Earmarks     []domain.Earmark
	DebtPayments []domain.DebtPaymentLink
	Sweeps       []domain.SweepRule
}

// Booked reports whether a transaction is booked on the account.
func (h Holders) Booked(accountID string) bool {
	return slices.ContainsFunc(h.Transactions, func(t domain.Transaction) bool { return t.AccountID == accountID })
}

// HasSales reports whether any realized sale is recorded on the account.
func (h Holders) HasSales(accountID string) bool {
	return slices.ContainsFunc(h.Sales, func(v domain.RealizedSale) bool { return v.AccountID == accountID })
}

// Hold reports whether any record would mean something else if the account changed its currency.
func (h Holders) Hold(accountID string) bool {
	return h.Booked(accountID) ||
		slices.ContainsFunc(h.Holdings, func(v domain.Holding) bool { return v.AccountID == accountID }) ||
		h.HasSales(accountID) ||
		slices.ContainsFunc(h.Recurring, func(v domain.Recurring) bool { return v.AccountID == accountID }) ||
		slices.ContainsFunc(h.Earmarks, func(v domain.Earmark) bool { return v.DestinationID == accountID || v.FromID == accountID }) ||
		slices.ContainsFunc(h.DebtPayments, func(v domain.DebtPaymentLink) bool { return v.DebtAccountID == accountID }) ||
		slices.ContainsFunc(h.Sweeps, func(v domain.SweepRule) bool {
			return v.SourceAccountID == accountID || v.DestAccountID == accountID
		}) ||
		slices.ContainsFunc(h.Goals, func(g domain.Goal) bool {
			return slices.ContainsFunc(g.Allocations, func(v domain.GoalAllocation) bool { return v.AccountID == accountID })
		})
}
