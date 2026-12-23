// SPDX-License-Identifier: MIT

package appstate

import (
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditview"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// The kernel's rules area keeps the rules. What is left here asks the same deciding function for
// entry, import and workflows, which the kernel does not do yet.

// RuleFiler decides what the household's rules do with a transaction. Build one per pass over the
// transactions; it does not follow later changes.
func (a *App) RuleFiler() *ruleapply.Filer {
	return ruleapply.New(ruleapply.Household{
		Rules: a.Rules(), Categories: a.Categories(), Accounts: a.Accounts(), Members: a.Members(),
		Names: a.PayeeAliases(), Currency: a.Settings().BaseCurrency,
	})
}

// AutoCategorizeTransaction fills in a new transaction as the household's rules decide.
func (a *App) AutoCategorizeTransaction(t domain.Transaction) domain.Transaction {
	t, _ = a.RuleFiler().File(t)
	return t
}

// ApplyRules lets every rule go over the past transactions, in one step, and returns how many it
// changed. Transfers and what somebody has reviewed or split stay as they are.
func (a *App) ApplyRules() (int, error) {
	if err := a.roleGuard(); err != nil {
		return 0, err
	}
	filer := a.RuleFiler()
	var changed []domain.Transaction
	for _, t := range a.Transactions() {
		if t, ok := filer.Refile(t, ruleapply.Replace, ""); ok {
			changed = append(changed, t)
		}
	}
	auditview.SetSessionActor(auditview.ActorRule) // the trail tells a rule's work from a person's
	defer func() { auditview.CaptureNow(); auditview.SetSessionActor("") }()
	if err := a.PutTransactionsAtomic(changed); err != nil {
		return 0, fmt.Errorf("apply rules: %w", err)
	}
	a.log.Info("applied rules to existing transactions", "updated", len(changed))
	return len(changed), nil
}

// NextRuleOrder returns the place after every rule there is. Only PutTransactionWithRule needs it.
func (a *App) NextRuleOrder() int {
	next := 0
	for _, r := range a.Rules() {
		next = max(next, r.Order+1)
	}
	return next
}

// validateRule rejects a rule that has no id, no way to match, or no action.
func validateRule(r rules.Rule) error {
	if r.ID == "" {
		return fmt.Errorf("appstate: rule needs an id")
	}
	if strings.TrimSpace(r.Match) == "" && len(r.Conditions) == 0 {
		return fmt.Errorf("appstate: rule needs a match phrase or a condition")
	}
	if r.SetCategoryID == "" && r.SetBillAccountID == "" && strings.TrimSpace(r.RenameDesc) == "" && len(r.SetTags) == 0 {
		return fmt.Errorf("appstate: rule needs at least one action")
	}
	return nil
}
