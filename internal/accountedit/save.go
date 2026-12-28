// SPDX-License-Identifier: MIT

package accountedit

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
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
	Workflows    []workflow.Workflow
	Rules        []rules.Rule
	Templates    []domain.TxnTemplate
	RoundUps     []MonthlyRoundUp
}

// MonthlyRoundUp is the workflow that rounds purchases up once a month. It is kept with the preferences.
type MonthlyRoundUp struct {
	// AccountID is where the purchases are, and StepMinor what they are rounded up to in its currency.
	AccountID string
	StepMinor int64
}

// Booked reports whether a transaction is booked on the account.
func (h Holders) Booked(accountID string) bool {
	return slices.ContainsFunc(h.Transactions, func(t domain.Transaction) bool { return t.AccountID == accountID })
}

// HasSales reports whether any realized sale is recorded on the account.
func (h Holders) HasSales(accountID string) bool {
	return slices.ContainsFunc(h.Sales, func(v domain.RealizedSale) bool { return v.AccountID == accountID })
}

// Hold reports whether any record would mean something else if the account changed its currency: a plain number
// that is read in it, an amount that was given for it, or a limit for its entries. It is the only list of them. What
// names an account and does not hold it is in the test of the kernel's accounts, with the reason.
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
		}) ||
		slices.ContainsFunc(h.Workflows, func(w workflow.Workflow) bool { return movesFrom(w, accountID) }) ||
		slices.ContainsFunc(h.Rules, func(r rules.Rule) bool { return limits(r, accountID) }) ||
		slices.ContainsFunc(h.Templates, func(v domain.TxnTemplate) bool { return v.AccountID == accountID && v.AmountMinor != 0 }) ||
		slices.ContainsFunc(h.RoundUps, func(v MonthlyRoundUp) bool { return v.AccountID == accountID && v.StepMinor != 0 })
}

// movesFrom reports whether a workflow moves a set amount out of an account, on or off. It is a number in the currency
// of that account. Where it goes, it is converted.
func movesFrom(w workflow.Workflow, accountID string) bool {
	return slices.ContainsFunc(w.Actions, func(a workflow.Action) bool {
		return a.TransferFromAccountID == accountID && (a.TransferAmount != 0 || a.Step != 0)
	})
}

// limits reports whether a rule is about amounts of just this account. In another currency it would never fit again.
func limits(r rules.Rule, accountID string) bool {
	return slices.ContainsFunc(r.Conditions, func(c rules.RuleCondition) bool {
		return c.Field == rules.ConditionFieldAccount && c.Op == rules.ConditionOpIs && strings.TrimSpace(c.Value) == accountID
	}) && slices.ContainsFunc(r.Conditions, func(c rules.RuleCondition) bool {
		return c.Field == rules.ConditionFieldAmount || c.Field == rules.ConditionFieldLegacySignedAmount
	})
}
