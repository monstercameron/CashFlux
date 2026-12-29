// SPDX-License-Identifier: MIT

package budgeting

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// CountsBill reports whether a budget counts a bill: the bill is money out in a category of the budget, and it is
// somebody's whose payments the budget counts. A shared budget counts the bills of everybody, from any account. A
// budget of one person counts only bills that are theirs, as it counts only payments that are theirs: see
// bills.Whose. covers are the categories below those of the budget, and can be nil when its CategoryIDs are all it
// tracks. It says nothing about whether the bill still runs. It is the one answer for every page.
func CountsBill(b domain.Budget, bill domain.Recurring, accounts []domain.Account, covers map[string]bool) bool {
	return bill.Amount.IsNegative() && bill.CategoryID != "" && (b.TracksCategory(bill.CategoryID) || covers[bill.CategoryID]) &&
		OwnsBill(b, bill, accounts)
}

// CountsBillEver reports whether a budget counts a bill now or under any recorded earlier category or account.
func CountsBillEver(b domain.Budget, bill domain.Recurring, accounts []domain.Account, covers map[string]bool) bool {
	if CountsBill(b, bill, accounts, covers) {
		return true
	}
	if !bill.HasHistory() {
		return false
	}
	for _, past := range bill.PastCategories {
		if CountsBill(b, bill.ForHistoryOn(past.Until), accounts, covers) {
			return true
		}
	}
	for _, past := range bill.PastAccounts {
		if CountsBill(b, bill.ForHistoryOn(past.Until), accounts, covers) {
			return true
		}
	}
	return false
}

// BudgetsOfBill lists the budgets that count a bill, for every page that names one: those that hold money back for
// it on Budgets. What saves up or has no limit holds nothing back. The one that fits it best comes first: a person's
// own before a shared one, and one for exactly its category before one for a category above it.
func BudgetsOfBill(bill domain.Recurring, accounts []domain.Account, categories []domain.Category, budgets []domain.Budget) []domain.Budget {
	return bestFirst(bill.CategoryID, budgets, func(b domain.Budget) bool {
		return !b.TrackingOnly && CountsBill(b, bill, accounts, categorytree.DescendantsOfAll(categories, b.TrackedCategoryIDs()))
	})
}

// BudgetsOfSpending lists the budgets that count all that somebody spends in a category, in the order of
// BudgetsOfBill. For everybody's spending, without a member, a budget of one person has only a part of it.
func BudgetsOfSpending(categoryID, memberID string, categories []domain.Category, budgets []domain.Budget) []domain.Budget {
	return bestFirst(categoryID, budgets, func(b domain.Budget) bool {
		return (b.Scope != domain.ScopeIndividual || memberID != "" && b.OwnerID == memberID) &&
			(b.TracksCategory(categoryID) || categorytree.DescendantsOfAll(categories, b.TrackedCategoryIDs())[categoryID])
	})
}

func bestFirst(categoryID string, budgets []domain.Budget, counts func(domain.Budget) bool) []domain.Budget {
	var out []domain.Budget
	for _, b := range budgets {
		if categoryID != "" && !b.IsSaving() && counts(b) {
			out = append(out, b)
		}
	}
	rank := func(b domain.Budget) (place int) {
		if b.Scope != domain.ScopeIndividual {
			place += 2
		}
		if !b.TracksCategory(categoryID) {
			place++
		}
		return place
	}
	slices.SortFunc(out, func(a, b domain.Budget) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.ID, b.ID)) })
	return out
}

// OwnsBill is the part of CountsBill about people, whatever the category of the bill is.
func OwnsBill(b domain.Budget, bill domain.Recurring, accounts []domain.Account) bool {
	return b.Scope != domain.ScopeIndividual || ownsScope(b, billOwner(bill, accounts))
}

// OwnsGoal is OwnsBill for what a goal asks for in its category: a budget of one person counts only that of goals
// which are theirs.
func OwnsGoal(b domain.Budget, goal domain.Goal) bool { return ownsScope(b, goal.OwnerID) }

// billOwner returns the member whose bill it is, or empty for a bill of the household.
func billOwner(bill domain.Recurring, accounts []domain.Account) string {
	from, debtID := "", ""
	if account, ok := domain.AccountByID(accounts, bill.AccountID); ok {
		from = account.ID // one that is gone says as little as none
	} else if debt, ok := txnclassify.DebtPaidBy(bill, accounts); ok {
		debtID = debt.ID
	}
	account, _ := domain.AccountByID(accounts, bills.Whose(from, debtID))
	return account.SoloOwner()
}

// billCounter is a budget, or several looked at as one, with the bills that it counts.
type billCounter struct {
	budget domain.Budget
	counts func(domain.Recurring) bool
	// spends is what of an entry is in what was spent, in the currency of the entry.
	spends func(domain.Transaction) (money.Money, bool, error)
	// several names the budgets, when they are looked at as one: spends goes by them.
	several string
}

// counterOf returns a budget with its bills. The CategoryIDs of the budget are all it tracks.
func counterOf(b domain.Budget, accounts []domain.Account) billCounter {
	return billCounter{b, func(bill domain.Recurring) bool { return CountsBill(b, bill, accounts, nil) },
		func(t domain.Transaction) (money.Money, bool, error) { return ContributionChecked(b, t, nil) }, ""}
}

// counterOfAny returns budgets as one with the bills that at least one of them counts, in one currency.
func counterOfAny(budgets []domain.Budget, accounts []domain.Account, code string) billCounter {
	one := domain.Budget{Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Limit: money.Zero(code)}
	for _, b := range budgets {
		one.CategoryIDs = append(one.CategoryIDs, b.TrackedCategoryIDs()...)
	}
	return billCounter{one, func(bill domain.Recurring) bool {
		return slices.ContainsFunc(budgets, func(b domain.Budget) bool { return CountsBill(b, bill, accounts, nil) })
	}, spendsAny(budgets), fmt.Sprintf("%+v", budgets)}
}

// spendsAny is what of an entry at least one of the budgets counts. An entry that several count is in it once.
func spendsAny(budgets []domain.Budget) func(domain.Transaction) (money.Money, bool, error) {
	union := PrepareSpendUnionWithCovers(budgets, nil)
	return func(t domain.Transaction) (money.Money, bool, error) {
		amount, counts, issues := union.Contribution(t)
		if len(issues) > 0 {
			return money.Money{}, false, issues[0].Err
		}
		return amount, counts, nil
	}
}
