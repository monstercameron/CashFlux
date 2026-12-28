// SPDX-License-Identifier: MIT

package household

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/memberrole"
)

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "household.splitPayment", Tables: []string{kernel.Transactions.Table()}, Run: followSplitPayments},
	}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{
		kernel.Keep("household.oneSplit", []string{kernel.SharedExpenses.Table()}, oneSplit),
		kernel.KeepOnUndo("household.people", []string{kernel.Members.Table()}, names, owned),
	}
}

// followSplitPayments keeps shared costs consistent when a linked payment is deleted or edited.
// Deleting a payment unlinks its shared cost (so settled debts are not silently rewritten) and tells
// the person; editing its amount, currency, day, or transfer status leaves the shared cost as saved
// and tells the person to update it on Household if needed.
func followSplitPayments(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	deleted := make(map[string]bool)
	changed := make(map[string]bool)
	for _, d := range deltas {
		switch {
		case d.Before == nil:
		case d.After == nil:
			deleted[d.ID] = true
		case paymentAffectsSplit(*d.Before, *d.After):
			changed[d.ID] = true
		}
	}
	if len(deleted)+len(changed) == 0 {
		return nil
	}
	unlinked, err := ForgetPayments(tx, deleted)
	if err != nil {
		return err
	}
	if unlinked {
		tx.Notify(NoticePaymentDeleted)
	}
	costs, err := kernel.List(tx, kernel.SharedExpenses)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(costs, func(c domain.SharedExpense) bool { return changed[c.TransactionID] }) {
		tx.Notify(NoticePaymentChanged)
	}
	return nil
}

func paymentAffectsSplit(before, after domain.Transaction) bool {
	return before.Amount != after.Amount ||
		!dateutil.CalendarDayUTC(before.Date).Equal(dateutil.CalendarDayUTC(after.Date)) ||
		before.IsTransfer() != after.IsTransfer()
}

// The sentences of what would be wrong after a change that no form made, such as an Undo.
const (
	RuleOneSplit = "household.rule.oneSplit" // the names of two shared costs for one payment
	RuleName     = "household.rule.name"     // the name that two people have
	RuleOwner    = "household.rule.owner"    // the name of the one who would be an owner again
)

// oneSplit refuses any command that links a second shared cost to a payment. Two devices can each have
// split the same one before they synced. Those costs can still be edited, so that somebody can put it right.
var oneSplit = kernel.Twins(kernel.SharedExpenses, func(a, b domain.SharedExpense) bool {
	return a.TransactionID != "" && a.TransactionID == b.TransactionID
}, func(a, b domain.SharedExpense) kernel.Problem {
	return kernel.Problem{Field: "transactionId", Code: RuleOneSplit, Args: []any{a.Desc, b.Desc}}
})

// sameName reports whether two people cannot be told apart.
func sameName(a, b domain.Member) bool {
	name := strings.TrimSpace(a.Name)
	return name != "" && strings.EqualFold(name, strings.TrimSpace(b.Name))
}

var names = kernel.Twins(kernel.Members, sameName, func(a, _ domain.Member) kernel.Problem {
	return kernel.Problem{Field: "name", Code: RuleName, Args: []any{a.Name}}
})

// owned finds a household in which somebody whose role is another one would be the owner, because nobody
// else is.
func owned(r kernel.Reader, _ kernel.Touched) ([]kernel.Breach, error) {
	members, err := kernel.List(r, kernel.Members)
	if err != nil || len(members) == 0 || memberrole.Owned(members) {
		return nil, err
	}
	breach := kernel.Breach{Problem: kernel.Problem{Field: "role", Code: RuleOwner}, Same: "nobody"}
	for _, m := range members {
		breach.Records = append(breach.Records, kernel.RefOf(kernel.Members, m.ID))
		if m.ID == memberrole.Default(members) {
			breach.Problem.Args = []any{m.Name}
		}
	}
	return []kernel.Breach{breach}, nil
}
