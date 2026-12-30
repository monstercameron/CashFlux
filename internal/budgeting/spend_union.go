// SPDX-License-Identifier: MIT

package budgeting

import (
	"encoding/json"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// SpendUnion is an immutable set of ordered budget scopes. It counts a tagged
// parent once, or each selected split line once across overlapping categories.
// ContributionChecked remains authoritative for ownership and money rules.
type SpendUnion struct{ scopes []spendUnionScope }

type spendUnionScope struct {
	budget domain.Budget
	covers map[string]bool
}

// PrepareSpendUnion snapshots the fields used by contribution matching and shares
// descendant sets for identical tracked roots. Callers select eligible budgets;
// the preparation does not read a store or retain mutable caller-owned slices.
func PrepareSpendUnion(categories []domain.Category, budgets []domain.Budget) SpendUnion {
	u := SpendUnion{scopes: make([]spendUnionScope, 0, len(budgets))}
	closures := make(map[string]map[string]bool)
	for _, b := range budgets {
		b.CategoryIDs = append([]string(nil), b.CategoryIDs...)
		b.TrackedTags = append([]string(nil), b.TrackedTags...)
		encoded, _ := json.Marshal(b.TrackedCategoryIDs()) // string slices always encode
		key := string(encoded)
		covers, ok := closures[key]
		if !ok {
			covers = categorytree.DescendantsOfAll(categories, b.TrackedCategoryIDs())
			closures[key] = covers
		}
		u.scopes = append(u.scopes, spendUnionScope{budget: b, covers: covers})
	}
	return u
}

// PrepareSpendUnionWithCovers builds a SpendUnion from precomputed per-budget
// category-descendant cover maps (used by BuildAnnualGrid, #147).
func PrepareSpendUnionWithCovers(budgets []domain.Budget, covers map[string]map[string]bool) SpendUnion {
	u := SpendUnion{scopes: make([]spendUnionScope, 0, len(budgets))}
	for _, b := range budgets {
		b.CategoryIDs = append([]string(nil), b.CategoryIDs...)
		b.TrackedTags = append([]string(nil), b.TrackedTags...)
		cov := covers[b.ID]
		if len(cov) == 0 {
			cov = make(map[string]bool, len(b.TrackedCategoryIDs()))
			for _, id := range b.TrackedCategoryIDs() {
				cov[id] = true
			}
		}
		u.scopes = append(u.scopes, spendUnionScope{budget: b, covers: cov})
	}
	return u
}

// Contribution returns the selected signed spending in the transaction currency.
// It expects an already refund-netted transaction; dates and FX belong to the
// caller. Diagnostic order follows the input budget and split-line order.
func (u SpendUnion) Contribution(txn domain.Transaction) (money.Money, bool, []ViewIssue) {
	total, matched := money.Zero(txn.Amount.Currency), false
	issues, ok := u.shares(txn, func(_ string, amount money.Money) (err error) {
		total, err = total.Add(amount)
		matched = true
		return err
	})
	if !ok || !matched {
		return money.Money{}, false, issues
	}
	return total, true, issues
}

// AttributedContribution returns the same single-counted spending as
// Contribution, keyed by the winning budget ID for each matched transaction or
// split line (#167, #168). The sum of values across budget IDs equals
// Contribution(txn) exactly.
func (u SpendUnion) AttributedContribution(txn domain.Transaction) (map[string]money.Money, bool, []ViewIssue) {
	var byBudget map[string]money.Money
	issues, ok := u.shares(txn, func(budgetID string, amount money.Money) (err error) {
		if before, exists := byBudget[budgetID]; exists {
			if amount, err = before.Add(amount); err != nil {
				return err
			}
		}
		if byBudget == nil {
			byBudget = map[string]money.Money{}
		}
		byBudget[budgetID] = amount
		return nil
	})
	if !ok {
		return nil, false, issues
	}
	return byBudget, len(byBudget) > 0, issues
}

// shares gives take what a transaction counts for, once: all of it with the budget that counts it by a tag, or else each line
// with the first budget that has it, by a tag before a category. It is false when take fails.
func (u SpendUnion) shares(txn domain.Transaction, take func(budgetID string, amount money.Money) error) (issues []ViewIssue, ok bool) {
	tagged := func(b *domain.Budget) bool { return len(b.TrackedTags) > 0 && b.TracksAnyTag(txn.Tags) }
	whole := func(b *domain.Budget) bool { return tagged(b) && wholeByTag(*b, txn) }
	first := func(row domain.Transaction, has func(*domain.Budget) bool) (taken, ok bool) {
		for i := range u.scopes {
			scope := &u.scopes[i]
			if has != nil && !has(&scope.budget) || !ActiveOn(scope.budget, row.Date) {
				continue
			}
			amount, counts, err := ContributionChecked(scope.budget, row, func(id string) bool { return scope.covers[id] })
			if err != nil {
				issues = append(issues, ViewIssue{Operation: "evaluate selected-period budget spending", BudgetID: scope.budget.ID, Err: err})
				continue
			}
			if !counts {
				continue
			}
			if err := take(scope.budget.ID, amount); err != nil {
				issues = append(issues, ViewIssue{Operation: "sum selected-period split spending", BudgetID: scope.budget.ID, Err: err})
				return false, false
			}
			return true, true
		}
		return false, true
	}
	if len(txn.Tags) > 0 {
		if taken, ok := first(txn, whole); taken || !ok {
			return DeduplicateViewIssues(issues), ok
		}
	}
	if !txn.HasSplits() {
		_, ok = first(txn, nil)
		return DeduplicateViewIssues(issues), ok
	}
	for _, split := range txn.Splits {
		line := txn
		line.Splits = []domain.CategorySplit{split}
		taken, ok := false, true
		if len(txn.Tags) > 0 {
			taken, ok = first(line, tagged)
		}
		if ok && !taken {
			_, ok = first(line, nil)
		}
		if !ok {
			return DeduplicateViewIssues(issues), false
		}
	}
	return DeduplicateViewIssues(issues), true
}
