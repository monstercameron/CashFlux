// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// IncomeForBudgetsChecked resolves actual or configured budget income and
// reports FX failures instead of treating an incomplete total as zero.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func IncomeForBudgetsChecked(configuredMinor int64, txns []domain.Transaction, start, end time.Time, base string, rates currency.Rates) (int64, error) {
	if configuredMinor > 0 {
		return configuredMinor, nil
	}

	var total int64
	for _, t := range txns {
		if !t.CountsInReports() || !t.IsIncome() || t.IsMoneyBack() || !dateutil.InRange(t.Date, start, end) {
			continue
		}
		conv, err := currency.ConvertBetween(t.Amount.Amount, t.Amount.Currency, base, rates)
		if err != nil {
			return 0, fmt.Errorf("convert budget income transaction %q: %w", t.ID, err)
		}
		var addErr error
		total, addErr = money.Add(total, conv)
		if addErr != nil {
			return 0, fmt.Errorf("sum budget income: %w", addErr)
		}
	}
	return total, nil
}

// AveragedIncomeChecked resolves an averaged income basis and reports missing
// exchange rates and arithmetic overflow instead of treating incomplete income
// as a complete total.
func AveragedIncomeChecked(
	mode string,
	paycheckMinMinor, configuredMinor int64,
	sources IncomeSources,
	txns []domain.Transaction,
	monthStart time.Time,
	months int,
	base string,
	rates currency.Rates,
) (int64, error) {
	if months < 1 {
		months = 1
	}
	if mode == IncomeModeFixed {
		if configuredMinor > 0 {
			return configuredMinor, nil
		}
		return 0, nil
	}
	start := dateutil.AddMonths(monthStart, -months)
	total, err := ZeroBasedIncomeChecked(mode, paycheckMinMinor, configuredMinor, sources, txns, start, monthStart, base, rates)
	if err != nil {
		return 0, err
	}
	return average(total, months)
}

// average divides a sum by how many amounts it is made of, rounded once, an exact half away from zero.
func average(total int64, count int) (int64, error) {
	return money.MulDiv(total, 1, int64(count), money.RoundHalfAwayFromZero)
}

// ErrMissingIncomeCategories reports that a by-source income basis names no
// category that still exists, so the figure is unknown rather than zero.
var ErrMissingIncomeCategories = errors.New("chosen income categories no longer exist")

// MissingIncomeCategories returns chosen category IDs that do not exist in cats.
// When cats is empty it returns nil so callers without a category tree keep working.
func MissingIncomeCategories(cats []domain.Category, chosen []string) []string {
	if len(cats) == 0 || len(chosen) == 0 {
		return nil
	}
	present := make(map[string]bool, len(cats))
	for _, c := range cats {
		present[c.ID] = true
	}
	var missing []string
	for _, id := range chosen {
		id = strings.TrimSpace(id)
		if id == "" || present[id] || slices.Contains(missing, id) {
			continue
		}
		missing = append(missing, id)
	}
	return missing
}

func uniqueNonEmpty(ids []string) []string {
	var out []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || slices.Contains(out, id) {
			continue
		}
		out = append(out, id)
	}
	return out
}

// IncomeSources is the RESOLVED set of category ids a "by source" income basis
// counts: the categories the user ticked, plus every descendant of each.
//
// It is a type rather than a plain []string so the expansion cannot be skipped.
// It used to be one, and the raw ids were matched with an exact id test while
// every other tracked-category test in this package expanded descendants first
// (categorytree.DescendantsOfAll). The result was that ticking a parent income
// category — the obvious thing to do when your deposits are filed under
// "Salary > Employer A" — counted nothing at all, silently (C532).
type IncomeSources struct{ ids map[string]bool }

// NewIncomeSources resolves the chosen category ids against the category tree,
// including each chosen category's descendants. A nil or empty cats slice is
// allowed and yields the chosen ids alone, so callers that genuinely have no
// tree (tests, imports) still work.
func NewIncomeSources(cats []domain.Category, chosen []string) IncomeSources {
	if len(chosen) == 0 {
		return IncomeSources{}
	}
	ids := categorytree.DescendantsOfAll(cats, chosen)
	if len(ids) == 0 {
		// No tree to expand against — fall back to the chosen ids verbatim.
		ids = make(map[string]bool, len(chosen))
	}
	for _, id := range chosen {
		ids[id] = true
	}
	return IncomeSources{ids: ids}
}

// Empty reports whether no income source has been chosen yet.
func (s IncomeSources) Empty() bool { return len(s.ids) == 0 }

// Has reports whether income filed under categoryID counts toward the basis.
func (s IncomeSources) Has(categoryID string) bool { return s.ids[categoryID] }

// Zero-based income modes: how the "income to assign" figure is derived for a
// zero-based budget.
const (
	IncomeModeAll        = "all"        // every income deposit in the window (default)
	IncomeModePaychecks  = "paychecks"  // only deposits at/above the paycheck threshold (ignore side income)
	IncomeModeFixed      = "fixed"      // a configured monthly figure, regardless of actual deposits
	IncomeModeCategories = "categories" // only income in a chosen set of categories (pick sources by name)
)

// ZeroBasedIncomeChecked sums the selected income basis and fails if a relevant
// amount cannot be converted or if the total overflows.
func ZeroBasedIncomeChecked(
	mode string,
	paycheckMinMinor, configuredMinor int64,
	sources IncomeSources,
	txns []domain.Transaction,
	start, end time.Time,
	base string,
	rates currency.Rates,
) (int64, error) {
	if mode == IncomeModeFixed {
		if configuredMinor > 0 {
			return configuredMinor, nil
		}
		return 0, nil
	}
	if mode == IncomeModeCategories && sources.Empty() {
		return 0, nil
	}
	convert := func(amt money.Money) (int64, error) {
		converted, err := currency.ConvertBetween(amt.Amount, amt.Currency, base, rates)
		if err != nil {
			return 0, fmt.Errorf("convert income amount from %s to %s: %w", amt.Currency, base, err)
		}
		return converted, nil
	}
	add := func(total, amount int64) (int64, error) {
		value, err := money.Add(total, amount)
		if err != nil {
			return 0, fmt.Errorf("sum selected income: %w", err)
		}
		return value, nil
	}
	var total int64
	for _, txn := range txns {
		if !txn.IsIncome() || txn.IsMoneyBack() || !txn.CountsInReports() || !dateutil.InRange(txn.Date, start, end) {
			continue
		}
		txn = WholeIn(txn, rates, base)
		if mode == IncomeModeCategories && txn.HasSplits() {
			var allocated int64
			for _, split := range txn.Splits {
				converted, err := convert(split.Amount)
				if err != nil {
					return 0, fmt.Errorf("transaction %q split: %w", txn.ID, err)
				}
				allocated, err = add(allocated, converted)
				if err != nil {
					return 0, fmt.Errorf("transaction %q: %w", txn.ID, err)
				}
				if sources.Has(split.CategoryID) {
					total, err = add(total, converted)
					if err != nil {
						return 0, fmt.Errorf("transaction %q: %w", txn.ID, err)
					}
				}
			}
			whole, err := convert(txn.Amount)
			if err != nil {
				return 0, fmt.Errorf("transaction %q: %w", txn.ID, err)
			}
			remainder, err := money.Sub(whole, allocated)
			if err != nil {
				return 0, fmt.Errorf("subtract allocated income for transaction %q: %w", txn.ID, err)
			}
			if rest := remainder; rest > 0 && sources.Has(txn.CategoryID) {
				total, err = add(total, rest)
				if err != nil {
					return 0, fmt.Errorf("transaction %q: %w", txn.ID, err)
				}
			}
			continue
		}
		if mode == IncomeModeCategories && !sources.Has(txn.CategoryID) {
			continue
		}
		converted, err := convert(txn.Amount)
		if err != nil {
			return 0, fmt.Errorf("transaction %q: %w", txn.ID, err)
		}
		if mode == IncomeModePaychecks && paycheckMinMinor > 0 && converted < paycheckMinMinor {
			continue
		}
		total, err = add(total, converted)
		if err != nil {
			return 0, fmt.Errorf("transaction %q: %w", txn.ID, err)
		}
	}
	return total, nil
}
