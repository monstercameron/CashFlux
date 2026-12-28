// SPDX-License-Identifier: MIT

package budgeting

import (
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// UnbudgetedCategory is one expense category with spend in the period that no budget
// tracks. Amount is the period expense in the budget base currency; Name is the display
// label (empty for uncategorized spend, which the UI renders as "Uncategorized").
type UnbudgetedCategory struct {
	CategoryID string
	Name       string
	Amount     money.Money
	// FromGoals is the part of Amount that a goal paid for.
	FromGoals money.Money
}

// Coverage tells which spending some budgets count. A savings budget counts none, and a personal
// one only its owner's.
type Coverage []coverage

type coverage struct {
	budget     domain.Budget
	categories map[string]bool
}

// CoverageOf returns the coverage of budgets.
func CoverageOf(budgets []domain.Budget, cats []domain.Category) Coverage {
	var out Coverage
	for _, b := range budgets {
		if !b.IsSaving() {
			out = append(out, coverage{b, categorytree.DescendantsOfAll(cats, b.TrackedCategoryIDs())})
		}
	}
	return out
}

// Counts reports whether a budget counts a transaction, or one part of a split one.
func (c Coverage) Counts(t domain.Transaction, part *domain.CategorySplit) bool {
	for _, scope := range c {
		b := scope.budget
		if !ActiveOn(b, t.Date) {
			continue
		}
		line := domain.CategorySplit{CategoryID: t.CategoryID}
		if part != nil {
			line = *part
		}
		if CountsLine(b, t, line, domain.Account{}, scope.categories) {
			return true
		}
	}
	return false
}

// CountsLine reports whether a spending budget counts a line of a transaction, whatever its day: the one line of a
// transaction that is not split has its category and no member. A tag takes the whole transaction or none of it, as
// in ContributionChecked. account is that of the transaction; a ledger that went through WithAccountOwners needs none.
func CountsLine(b domain.Budget, t domain.Transaction, line domain.CategorySplit, account domain.Account, covers map[string]bool) bool {
	if b.TracksAnyTag(t.Tags) {
		line = domain.CategorySplit{}
	} else if !b.TracksCategory(line.CategoryID) && !covers[line.CategoryID] {
		return false
	}
	return b.Scope != domain.ScopeIndividual || t.LineBelongsTo(line, account, b.OwnerID)
}

// BelongsTo reports whether a transaction, or one part of a split one, is a member's, by the rule for the budgets of
// one person. Without a member everything is. t knows the owner of its account, see WithAccountOwners.
func BelongsTo(memberID string, t domain.Transaction, part *domain.CategorySplit) bool {
	line := domain.CategorySplit{}
	if part != nil {
		line = *part
	}
	return memberID == "" || t.LineBelongsTo(line, domain.Account{}, memberID)
}

// Unbudgeted is the BG11 catch-all: every expense in [start, end) that falls in a category
// no budget covers, so /budgets can show a synthetic "Unbudgeted: $X this month" row that
// expands to the per-category breakdown. Total is the sum of Categories' amounts.
type Unbudgeted struct {
	Total      money.Money
	Categories []UnbudgetedCategory
}

// CoveredCategories returns the set of category ids covered by ANY budget's tracked tree —
// each budget's tracked categories plus their descendants (categorytree.DescendantsOfAll).
// It is the union used to decide what counts as "unbudgeted", and reusing the descendants
// machinery keeps sub-category tracking from being double-counted as a gap.
func CoveredCategories(budgets []domain.Budget, cats []domain.Category) map[string]bool {
	covered := make(map[string]bool)
	for _, b := range budgets {
		for id := range categorytree.DescendantsOfAll(cats, b.TrackedCategoryIDs()) {
			covered[id] = true
		}
	}
	return covered
}

// ComputeUnbudgeted sums reportable period expense in every category and tag NO budget
// covers, in base currency. It honours split lines, tracked tags, report exclusions, and
// XC2 refund netting. Overlapping budget scopes can mean budget totals overlap, so this
// catch-all is not guaranteed to partition total spending with budget rows. Uncategorized spend (empty CategoryID) is reported
// as one row with an empty CategoryID. Categories are sorted by amount, largest first, then
// by id; categories that net to zero or below are omitted.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func ComputeUnbudgeted(budgets []domain.Budget, cats []domain.Category, all NettedLedger, start, end time.Time, rates currency.Rates) (Unbudgeted, error) {
	return ComputeUnbudgetedOf("", budgets, cats, all, start, end, rates)
}

// ComputeUnbudgetedOf is ComputeUnbudgeted for what belongs to one member, see BelongsTo. budgets are those of
// everybody: what one of them counts is budgeted.
func ComputeUnbudgetedOf(memberID string, budgets []domain.Budget, cats []domain.Category, all NettedLedger, start, end time.Time, rates currency.Rates) (Unbudgeted, error) {
	counts := CoverageOf(budgets, cats).Counts
	covered := func(t domain.Transaction, part *domain.CategorySplit) bool {
		return !BelongsTo(memberID, t, part) || counts(t, part)
	}
	nameByID := make(map[string]string, len(cats))
	for _, c := range cats {
		nameByID[c.ID] = c.Name
	}

	byCat, funded := make(map[string]money.Money), make(map[string]money.Money)
	add := func(t domain.Transaction, categoryID string, amt money.Money) error {
		contribution, err := expenseContribution(amt)
		if err != nil {
			return err
		}
		conv, err := rates.Convert(contribution, rates.Base)
		if err != nil {
			return err
		}
		sums := []map[string]money.Money{byCat}
		if strings.TrimSpace(t.GoalID) != "" {
			sums = append(sums, funded)
		}
		for _, sum := range sums {
			current := sum[categoryID]
			if current.Currency == "" {
				current = money.Zero(rates.Base)
			}
			if sum[categoryID], err = current.Add(conv); err != nil {
				return err
			}
		}
		return nil
	}

	for _, t := range all {
		if !t.CountsInReports() || (!t.IsExpense() && !t.IsMoneyBack()) || !dateutil.InRange(t.Date, start, end) {
			continue
		}
		t = WholeIn(t, rates, rates.Base)
		if t.HasSplits() {
			linesByCategory := make(map[string][]money.Money)
			for _, s := range t.Splits {
				if covered(t, &s) {
					continue
				}
				linesByCategory[s.CategoryID] = append(linesByCategory[s.CategoryID], s.Amount)
			}
			for categoryID, lines := range linesByCategory {
				net, err := signedLineTotal(lines)
				if err != nil {
					return Unbudgeted{}, err
				}
				if err := add(t, categoryID, net); err != nil {
					return Unbudgeted{}, err
				}
			}
			continue
		}
		if covered(t, nil) {
			continue
		}
		if err := add(t, t.CategoryID, t.Amount); err != nil {
			return Unbudgeted{}, err
		}
	}

	out := Unbudgeted{Total: money.Zero(rates.Base)}
	for id, amount := range byCat {
		if amount.Amount == 0 {
			continue
		}
		out.Categories = append(out.Categories, UnbudgetedCategory{
			CategoryID: id, Name: nameByID[id], Amount: amount, FromGoals: money.New(funded[id].Amount, rates.Base),
		})
		var err error
		out.Total, err = out.Total.Add(amount)
		if err != nil {
			return Unbudgeted{}, err
		}
	}
	sort.SliceStable(out.Categories, func(i, j int) bool {
		if out.Categories[i].Amount.Amount != out.Categories[j].Amount.Amount {
			return out.Categories[i].Amount.Amount > out.Categories[j].Amount.Amount
		}
		return out.Categories[i].CategoryID < out.Categories[j].CategoryID
	})
	return out, nil
}
