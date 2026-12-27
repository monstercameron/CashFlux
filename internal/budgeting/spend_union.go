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
	var issues []ViewIssue
	contribute := func(scope spendUnionScope, row domain.Transaction) (money.Money, bool) {
		if !ActiveOn(scope.budget, row.Date) {
			return money.Money{}, false
		}
		amount, ok, err := ContributionChecked(scope.budget, row, func(id string) bool { return scope.covers[id] })
		if err != nil {
			issues = append(issues, ViewIssue{Operation: "evaluate selected-period budget spending", BudgetID: scope.budget.ID, Err: err})
			return money.Money{}, false
		}
		return amount, ok
	}
	for _, scope := range u.scopes {
		if scope.budget.TracksAnyTag(txn.Tags) {
			if amount, ok := contribute(scope, txn); ok {
				return amount, true, DeduplicateViewIssues(issues)
			}
		}
	}
	if !txn.HasSplits() {
		for _, scope := range u.scopes {
			if amount, ok := contribute(scope, txn); ok {
				return amount, true, DeduplicateViewIssues(issues)
			}
		}
		return money.Money{}, false, DeduplicateViewIssues(issues)
	}
	total := money.Zero(txn.Amount.Currency)
	matched := false
	for _, split := range txn.Splits {
		line := txn
		line.Splits = []domain.CategorySplit{split}
		for _, scope := range u.scopes {
			if amount, ok := contribute(scope, line); ok {
				var err error
				total, err = total.Add(amount)
				if err != nil {
					issues = append(issues, ViewIssue{Operation: "sum selected-period split spending", Err: err})
					return money.Money{}, false, DeduplicateViewIssues(issues)
				}
				matched = true
				break
			}
		}
	}
	return total, matched, DeduplicateViewIssues(issues)
}

// AttributedContribution returns the same single-counted spending as
// Contribution, keyed by the winning budget ID for each matched transaction or
// split line (#167, #168). The sum of values across budget IDs equals
// Contribution(txn) exactly.
func (u SpendUnion) AttributedContribution(txn domain.Transaction) (map[string]money.Money, bool, []ViewIssue) {
	var issues []ViewIssue
	contribute := func(scope spendUnionScope, row domain.Transaction) (money.Money, bool) {
		if !ActiveOn(scope.budget, row.Date) {
			return money.Money{}, false
		}
		amount, ok, err := ContributionChecked(scope.budget, row, func(id string) bool { return scope.covers[id] })
		if err != nil {
			issues = append(issues, ViewIssue{Operation: "evaluate selected-period budget spending", BudgetID: scope.budget.ID, Err: err})
			return money.Money{}, false
		}
		return amount, ok
	}
	for _, scope := range u.scopes {
		if scope.budget.TracksAnyTag(txn.Tags) {
			if amount, ok := contribute(scope, txn); ok {
				return map[string]money.Money{scope.budget.ID: amount}, true, DeduplicateViewIssues(issues)
			}
		}
	}
	if !txn.HasSplits() {
		for _, scope := range u.scopes {
			if amount, ok := contribute(scope, txn); ok {
				return map[string]money.Money{scope.budget.ID: amount}, true, DeduplicateViewIssues(issues)
			}
		}
		return nil, false, DeduplicateViewIssues(issues)
	}
	byBudget := make(map[string]money.Money)
	matched := false
	for _, split := range txn.Splits {
		line := txn
		line.Splits = []domain.CategorySplit{split}
		for _, scope := range u.scopes {
			if amount, ok := contribute(scope, line); ok {
				if prev, exists := byBudget[scope.budget.ID]; exists {
					sum, err := prev.Add(amount)
					if err != nil {
						issues = append(issues, ViewIssue{Operation: "sum selected-period split spending", BudgetID: scope.budget.ID, Err: err})
						return nil, false, DeduplicateViewIssues(issues)
					}
					byBudget[scope.budget.ID] = sum
				} else {
					byBudget[scope.budget.ID] = amount
				}
				matched = true
				break
			}
		}
	}
	return byBudget, matched, DeduplicateViewIssues(issues)
}
