// SPDX-License-Identifier: MIT

package recurring

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Input is the immutable household snapshot and the date context of the tile.
type Input struct {
	Recurring              []domain.Recurring
	Budgets                []domain.Budget
	Categories             []domain.Category
	Accounts               []domain.Account
	BaseCurrency, MemberID string
	Rates                  map[string]money.Rate
	TwoDecimals            currency.Units
	Now, Start, End        time.Time
}

// Category is an unbudgeted category's total and the seed for Budget this.
type Category struct {
	Amount                   string
	CategoryID, CategoryName string
	Monthly                  money.Money
	LimitMajor               string
	CanBudget                bool
}

// ExcludedBill is an active recurring bill excluded from base-currency totals,
// retaining its own amount and currency so the person can still see it.
type ExcludedBill struct {
	Label       string
	Amount      money.Money
	Currency    string
	MissingRate bool
}

// Model is a checked, scoped summary. A missing FX rate excludes the named bill;
// an overflowing aggregate fails the entire summary rather than showing a part.
type Model struct {
	Base                                            string
	Covered                                         []domain.Recurring
	Categories                                      map[string]string
	Unbudgeted                                      []Category
	Excluded                                        []string
	ExcludedBills                                   []ExcludedBill
	MissingCurrencies                               []string
	CoveredMonthly, UnbudgetedMonthly, TotalMonthly money.Money
	Count                                           int
	Visible                                         bool
}

// Coverage includes descendants of each tracked category in the member's
// spending budgets. Savings targets measure money set aside, not spending
// coverage for recurring bills (#132).
func Coverage(budgets []domain.Budget, categories []domain.Category, memberID string) map[string]bool {
	roots := make([]string, 0)
	for _, budget := range budgets {
		if budget.IsSaving() {
			continue
		}
		if memberID != "" && budget.Scope == domain.ScopeIndividual && budget.OwnerID != memberID {
			continue
		}
		roots = append(roots, budget.TrackedCategoryIDs()...)
	}
	return categorytree.DescendantsOfAll(categories, roots)
}

// InMemberLens retains shared, group-owned and accountless bills in member views.
// A linked account that cannot be found is hidden in a member view.
func InMemberLens(r domain.Recurring, memberID string, accounts []domain.Account) bool {
	if memberID == "" || r.AccountID == "" {
		return true
	}
	for _, account := range accounts {
		if account.ID == r.AccountID {
			return account.Scope != domain.ScopeIndividual || account.OwnerID == memberID || account.OwnerID == domain.GroupOwnerID
		}
	}
	return false
}

// ExcludedLabel trims a bill's label, falling back to the caller's localized text.
func ExcludedLabel(r domain.Recurring, unnamed string) string {
	if label := strings.TrimSpace(r.Label); label != "" {
		return label
	}
	return unnamed
}

// Build filters active outflows, sorts stably by native monthly magnitude, then
// partitions them by budget coverage and converts each bill before aggregation.
// Equal category totals use category ID as a deterministic tie-breaker.
func Build(in Input, uncategorized, unnamed string) (Model, error) {
	base := in.BaseCurrency
	if base == "" {
		base = "USD"
	}
	out := Model{Base: base, Categories: make(map[string]string, len(in.Categories))}
	for _, c := range in.Categories {
		out.Categories[c.ID] = c.Name
	}
	recs := make([]domain.Recurring, 0, len(in.Recurring))
	for _, r := range in.Recurring {
		if r.Active() && r.Amount.IsNegative() && InMemberLens(r, in.MemberID, in.Accounts) {
			recs = append(recs, r)
		}
	}
	sort.SliceStable(recs, func(i, j int) bool { return monthlyMagnitude(recs[i]) > monthlyMagnitude(recs[j]) })
	out.Visible = len(recs) > 0
	covered := Coverage(in.Budgets, in.Categories, in.MemberID)
	byCategory := make(map[string]int64)
	byCategoryYearly := make(map[string]int64)
	catAllYearly := make(map[string]bool)
	var coveredTotal, unbudgetedTotal int64
	var coveredYearly, unbudgetedYearly int64
	coveredAllYearly, unbudgetedAllYearly := true, true
	rates := currency.Rates{Base: base, Rates: in.Rates, TwoDecimals: in.TwoDecimals}
	recordExcluded := func(r domain.Recurring, err error) {
		label := ExcludedLabel(r, unnamed)
		missingRate := errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
		code := normalize(r.Amount.Currency)
		out.Excluded = append(out.Excluded, label)
		out.ExcludedBills = append(out.ExcludedBills, ExcludedBill{
			Label: label, Amount: r.Amount, Currency: code, MissingRate: missingRate,
		})
		if missingRate && code != "" {
			out.MissingCurrencies = append(out.MissingCurrencies, code)
		}
	}
	for _, r := range recs {
		var amount, yearly int64
		hasYear := false
		if y, yErr := YearlyBase(r, base, rates); yErr == nil {
			yearly = y
			hasYear = true
			var mErr error
			amount, mErr = money.MulDiv(y, 1, 12, money.RoundHalfAwayFromZero)
			if mErr != nil {
				recordExcluded(r, mErr)
				continue
			}
		} else {
			var err error
			amount, err = MonthlyBase(r, base, rates)
			if err != nil {
				recordExcluded(r, err)
				continue
			}
		}
		out.Count++
		var err error
		if covered[r.CategoryID] {
			out.Covered = append(out.Covered, r)
			coveredTotal, err = money.Add(coveredTotal, amount)
			if hasYear && coveredAllYearly {
				var yErr error
				coveredYearly, yErr = money.Add(coveredYearly, yearly)
				if yErr != nil {
					coveredAllYearly = false
				}
			} else {
				coveredAllYearly = false
			}
		} else {
			if _, seen := catAllYearly[r.CategoryID]; !seen {
				catAllYearly[r.CategoryID] = true
			}
			byCategory[r.CategoryID], err = money.Add(byCategory[r.CategoryID], amount)
			if err == nil {
				unbudgetedTotal, err = money.Add(unbudgetedTotal, amount)
			}
			if hasYear && catAllYearly[r.CategoryID] {
				var yErr error
				byCategoryYearly[r.CategoryID], yErr = money.Add(byCategoryYearly[r.CategoryID], yearly)
				if yErr != nil {
					catAllYearly[r.CategoryID] = false
				}
			} else {
				catAllYearly[r.CategoryID] = false
			}
			if hasYear && unbudgetedAllYearly {
				var yErr error
				unbudgetedYearly, yErr = money.Add(unbudgetedYearly, yearly)
				if yErr != nil {
					unbudgetedAllYearly = false
				}
			} else {
				unbudgetedAllYearly = false
			}
		}
		if err != nil {
			return Model{}, fmt.Errorf("recurring section total: %w", err)
		}
	}
	if coveredAllYearly {
		if m, err := money.MulDiv(coveredYearly, 1, 12, money.RoundHalfAwayFromZero); err == nil {
			coveredTotal = m
		}
	}
	if unbudgetedAllYearly {
		if m, err := money.MulDiv(unbudgetedYearly, 1, 12, money.RoundHalfAwayFromZero); err == nil {
			unbudgetedTotal = m
		}
	}
	total, err := money.Add(coveredTotal, unbudgetedTotal)
	if err != nil {
		return Model{}, fmt.Errorf("recurring total: %w", err)
	}
	if coveredAllYearly && unbudgetedAllYearly {
		if totalYearly, yErr := money.Add(coveredYearly, unbudgetedYearly); yErr == nil {
			if m, mErr := money.MulDiv(totalYearly, 1, 12, money.RoundHalfAwayFromZero); mErr == nil {
				total = m
			}
		}
	}
	for id, allY := range catAllYearly {
		if allY {
			if m, err := money.MulDiv(byCategoryYearly[id], 1, 12, money.RoundHalfAwayFromZero); err == nil {
				byCategory[id] = m
			}
		}
	}
	out.CoveredMonthly = money.New(coveredTotal, base)
	out.UnbudgetedMonthly = money.New(unbudgetedTotal, base)
	out.TotalMonthly = money.New(total, base)
	out.Unbudgeted = categoryRows(byCategory, out.Categories, base, uncategorized, in.TwoDecimals)
	sort.Strings(out.Excluded)
	sort.SliceStable(out.ExcludedBills, func(i, j int) bool { return out.ExcludedBills[i].Label < out.ExcludedBills[j].Label })
	slices.Sort(out.MissingCurrencies)
	out.MissingCurrencies = slices.Compact(out.MissingCurrencies)
	return out, nil
}

func categoryRows(amounts map[string]int64, names map[string]string, base, fallback string, units currency.Units) []Category {
	ids := make([]string, 0, len(amounts))
	for id := range amounts {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if amounts[ids[i]] == amounts[ids[j]] {
			return ids[i] < ids[j]
		}
		return amounts[ids[i]] > amounts[ids[j]]
	})
	rows := make([]Category, 0, len(ids))
	for _, id := range ids {
		name := names[id]
		if name == "" {
			name = fallback
		}
		rows = append(rows, Category{CategoryID: id, CategoryName: name,
			Monthly: money.New(amounts[id], base), Amount: units.Format(money.New(amounts[id], base)), LimitMajor: money.FormatMinor(amounts[id], units.Decimals(base)), CanBudget: id != ""})
	}
	return rows
}
