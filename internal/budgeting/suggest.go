// SPDX-License-Identifier: MIT

package budgeting

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// SuggestLimit proposes a monthly budget limit for a category from recent
// history: the average monthly spend in that category over the trailing `months`
// full months ending before the current month (the current partial month is
// excluded so it doesn't understate the figure). Amounts convert to the base
// currency; transfers and income are excluded.
//
// The average is taken over the span from the oldest month with spend through the
// most recent — so a brand-new category (one month of data) isn't diluted by
// empty leading months, while genuine zero-spend months within that span still
// count (they pull the average down, as a budget should reflect). Returns 0 when
// the category is empty, months is non-positive, or there's no spend to learn
// from.
// It looks at complete periods before now, so nothing that is dated after today is in it.
func SuggestLimit(categoryID string, txns NettedLedger, now time.Time, months int, rates currency.Rates) (int64, error) {
	if categoryID == "" {
		return 0, nil
	}
	return SuggestLimitIn(map[string]bool{categoryID: true}, txns, now, months, rates)
}

// SuggestLimitIn is SuggestLimit over a SET of categories — a budget's whole
// scope (its tracked categories plus their descendants) rather than one
// category id.
//
// The scoped form exists because the single-category form disagreed with the
// budget it was suggesting a limit for (C586). Copying a parent-category budget
// offered an average computed from charges booked directly to the parent, while
// the card beside it showed spend rolled up from every sub-category — two
// numbers for one budget, neither wrong on its own terms.
//
// It is also split-aware, as every category-side consumer must be (see the split
// contract in domain/category_split.go): a receipt split across categories
// contributes each line to its own category, never the whole amount to the
// transaction's category.
// It looks at complete periods before now, so nothing that is dated after today is in it.
func SuggestLimitIn(covers map[string]bool, txns NettedLedger, now time.Time, months int, rates currency.Rates) (int64, error) {
	if len(covers) == 0 || months <= 0 {
		return 0, nil
	}

	curStart := dateutil.MonthStart(now)
	monthSums := make([]int64, months+1)
	for k := 1; k <= months; k++ {
		ms, me := dateutil.AddMonths(curStart, -k), dateutil.AddMonths(curStart, -(k-1))
		for _, txn := range txns {
			if (!txn.IsExpense() && !txn.IsMoneyBack()) || !txn.CountsInReports() || !dateutil.InRange(txn.Date, ms, me) {
				continue
			}
			amount, ok, err := scopedSpend(txn, covers, rates)
			if err != nil {
				return 0, err
			}
			if ok {
				monthSums[k], err = money.Add(monthSums[k], amount)
				if err != nil {
					return 0, err
				}
			}
		}
	}
	oldest := 0
	var total int64
	for k := 1; k <= months; k++ {
		var err error
		total, err = money.Add(total, monthSums[k])
		if err != nil {
			return 0, err
		}
		if monthSums[k] > 0 {
			oldest = k
		}
	}
	if oldest == 0 || total <= 0 {
		return 0, nil
	}
	return average(total, oldest)
}

// scopedSpend returns the part of a transaction that falls inside covers, in the
// rate table's base currency. A split transaction contributes only its covered
// lines; an unsplit one contributes in full when its own category is covered.
func scopedSpend(t domain.Transaction, covers map[string]bool, rates currency.Rates) (int64, bool, error) {
	amount, ok, err := ContributionChecked(domain.Budget{}, WholeIn(t, rates, rates.Base), func(id string) bool { return covers[id] })
	if err != nil || !ok {
		return 0, ok, err
	}
	converted, err := rates.Convert(amount, rates.Base)
	return converted.Amount, true, err
}
