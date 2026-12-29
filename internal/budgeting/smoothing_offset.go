// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// SmoothingLandingItemsWithRates returns checked landing offsets in the
// budget's currency: what it counted of bills that are spread over months and that it puts money aside for. A
// payment of one that is somebody else's was not put aside here, so it counts as spent. Missing FX and overflow remain visible to the caller.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func SmoothingLandingItemsWithRates(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, start, end time.Time, rates currency.Rates) (int64, []CommittedItem, error) {
	return counterOf(budget, accounts).landing(recurrings, posted, Known{Accounts: accounts}, start, end, rates)
}

// SmoothingLandingItemsWithKnown is SmoothingLandingItemsWithRates with known bill matches and categories.
// A payment matched to a due day of a spread bill is offset in the period of the payment up to AmountOn(due),
// regardless of its day or amount; unmatched due days keep the tolerance fallback.
func SmoothingLandingItemsWithKnown(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time, rates currency.Rates) (int64, []CommittedItem, error) {
	return counterOf(budget, known.Accounts).landing(recurrings, posted, known, start, end, rates)
}

// SmoothingLandingTogether is SmoothingLandingItemsWithRates for several budgets looked at as one, in one
// currency. The CategoryIDs of a budget are all it tracks, and posted is what at least one of them counts.
func SmoothingLandingTogether(budgets []domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, start, end time.Time, code string, rates currency.Rates) (int64, error) {
	total, _, err := counterOfAny(budgets, accounts, code).landing(recurrings, posted, Known{Accounts: accounts}, start, end, rates)
	return total, err
}

func (one billCounter) landing(recurrings []domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time, rates currency.Rates) (int64, []CommittedItem, error) {
	code := normalizedLimit(one.budget, rates).Currency
	var total int64
	var items []CommittedItem
	for _, r := range recurrings {
		if !r.HasSpread() {
			continue
		}
		if !r.HasHistory() && !one.counts(r) {
			continue
		}
		billTotal, err := one.spreadLanding(r, posted, known, start, end, code, rates)
		if err != nil {
			return 0, nil, err
		}
		if billTotal <= 0 {
			continue
		}
		total, err = money.Add(total, billTotal)
		if err != nil {
			return 0, nil, fmt.Errorf("sum smoothed recurring %q: %w", r.ID, err)
		}
		items = append(items, CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: money.New(billTotal, code), Smoothed: true})
	}
	return total, items, nil
}

func (one billCounter) spreadLanding(r domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time, code string, rates currency.Rates) (int64, error) {
	var total int64
	seenDue := map[string]bool{}
	var catCovers map[string]bool
	hasCatCovers := false
	for _, t := range posted {
		if !dateutil.InRange(t.Date, start, end) || t.IsTransfer() || t.IsMoneyBack() {
			continue
		}
		ref, matched := known.Matched.ByTxn[t.ID]
		if !matched || ref.RecurringID != r.ID {
			continue
		}
		key := billmatch.Key(r.ID, ref.Due)
		if seenDue[key] {
			continue
		}
		seenDue[key] = true
		if !r.SpreadOn(ref.Due) || !one.counts(r.ForHistoryOn(ref.Due)) {
			continue
		}
		part, err := one.matchedSpreadOffset(r.ForHistoryOn(ref.Due), ref.Due, t, known.Categories, &catCovers, &hasCatCovers, code, rates)
		if err != nil {
			return 0, err
		}
		if part > 0 {
			if total, err = money.Add(total, part); err != nil {
				return 0, fmt.Errorf("sum smoothed recurring %q: %w", r.ID, err)
			}
		}
	}
	unmatchedDue := 0
	if end.After(start) {
		for _, payment := range r.Payments(start, end.Add(-1)) {
			if !r.SpreadOn(payment.Scheduled) || !one.counts(r.ForHistoryOn(payment.Scheduled)) {
				continue
			}
			key := billmatch.Key(r.ID, payment.Scheduled)
			if _, ok := known.Matched.ByDue[key]; !ok && !seenDue[key] {
				unmatchedDue++
			}
		}
	}
	if unmatchedDue == 0 {
		return total, nil
	}
	contributions, err := postedContributionsExcept(one.budget, posted, billForPeriod(r, start, end), start, end, rates, known.Matched.Taken)
	if err != nil {
		return 0, err
	}
	if len(contributions) > unmatchedDue {
		contributions = contributions[:unmatchedDue]
	}
	for _, amount := range contributions {
		part, err := rates.Convert(amount, code)
		if err != nil {
			return 0, fmt.Errorf("convert smoothed recurring %q: %w", r.ID, err)
		}
		if total, err = money.Add(total, part.Amount); err != nil {
			return 0, fmt.Errorf("sum smoothed recurring %q: %w", r.ID, err)
		}
	}
	return total, nil
}

func (one billCounter) matchedSpreadOffset(r domain.Recurring, due time.Time, t domain.Transaction, categories []domain.Category, catCovers *map[string]bool, hasCatCovers *bool, code string, rates currency.Rates) (int64, error) {
	amount, ok, err := one.spends(t)
	if err != nil {
		return 0, fmt.Errorf("match smoothed recurring %q: %w", r.ID, err)
	}
	if !ok || !amount.IsPositive() {
		return 0, nil
	}
	if t.HasSplits() {
		if !*hasCatCovers {
			*catCovers = categorytree.DescendantsOfAll(categories, []string{r.CategoryID})
			*hasCatCovers = true
		}
		billBudget := domain.Budget{CategoryID: r.CategoryID, Direction: one.budget.Direction, Scope: one.budget.Scope, OwnerID: one.budget.OwnerID}
		covers := *catCovers
		part, inCat, err := ContributionChecked(billBudget, t, func(id string) bool { return covers[id] })
		if err != nil {
			return 0, fmt.Errorf("match smoothed recurring %q split: %w", r.ID, err)
		}
		if !inCat || !part.IsPositive() {
			return 0, nil
		}
		if part.Currency == amount.Currency && part.Amount < amount.Amount {
			amount = part
		}
	}
	spent, err := rates.Convert(amount, code)
	if err != nil {
		return 0, fmt.Errorf("convert smoothed recurring %q: %w", r.ID, err)
	}
	asked, err := r.AmountOn(due).AbsChecked()
	if err == nil {
		asked, err = rates.Convert(asked, code)
	}
	if err != nil {
		return 0, fmt.Errorf("convert smoothed recurring %q due amount: %w", r.ID, err)
	}
	return min(spent.Amount, asked.Amount), nil
}

// countsAnyMatchedSpread reports whether any transfer matched to a due day of r inside [start, end)
// belonged to this budget on its due day.
func (one billCounter) countsAnyMatchedSpread(r domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time) bool {
	if len(known.Matched.ByTxn) == 0 {
		return false
	}
	for _, t := range posted {
		if !t.IsTransfer() || !t.Amount.IsNegative() || !t.CountsInReports() || !dateutil.InRange(t.Date, start, end) {
			continue
		}
		ref, matched := known.Matched.ByTxn[t.ID]
		if matched && ref.RecurringID == r.ID && one.counts(r.ForHistoryOn(ref.Due)) {
			return true
		}
	}
	return false
}

// spreadTransferExcess returns the portion of outgoing transfers matched to due days of spread bill r
// that exceeds what the bill asked for on those due days. Up to AmountOn(due) is paid from what was put aside.
func (one billCounter) spreadTransferExcess(r domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time, code string, rates currency.Rates) (int64, error) {
	if len(known.Matched.ByTxn) == 0 {
		return 0, nil
	}
	var total int64
	seenDue := map[string]bool{}
	for _, t := range posted {
		if !t.IsTransfer() || !t.Amount.IsNegative() || !t.CountsInReports() || !dateutil.InRange(t.Date, start, end) || !ownsTransactionScope(one.budget, t) {
			continue
		}
		ref, matched := known.Matched.ByTxn[t.ID]
		if !matched || ref.RecurringID != r.ID {
			continue
		}
		if r.HasHistory() && !one.counts(r.ForHistoryOn(ref.Due)) {
			continue
		}
		key := billmatch.Key(r.ID, ref.Due)
		if seenDue[key] {
			continue
		}
		seenDue[key] = true
		worth, err := transferWorth(t, posted, code, rates)
		if err == nil {
			worth, err = rates.Convert(worth, code)
		}
		if err != nil {
			return 0, fmt.Errorf("convert transfer-paid smoothed recurring %q: %w", r.ID, err)
		}
		add := worth.Amount
		if r.SpreadOn(ref.Due) {
			asked, err := r.AmountOn(ref.Due).AbsChecked()
			if err == nil {
				asked, err = rates.Convert(asked, code)
			}
			if err != nil {
				return 0, fmt.Errorf("convert smoothed recurring %q due amount: %w", r.ID, err)
			}
			add = max(worth.Amount-asked.Amount, 0)
		}
		if add > 0 {
			if total, err = money.Add(total, add); err != nil {
				return 0, fmt.Errorf("sum transfer-paid smoothed recurring %q: %w", r.ID, err)
			}
		}
	}
	return total, nil
}

// ApplySmoothingOffsetChecked takes a bill that was paid from what was set aside out of what a period spent, and
// preserves the evaluated cap. The bill has to be in Spent. What is left can be below zero, when more money came
// back in the period than was spent besides the bill. An error means that an amount cannot be held.
func ApplySmoothingOffsetChecked(st Status, offset int64, nearThreshold float64) (Status, error) {
	if offset <= 0 {
		return st, nil
	}
	adjustment := money.New(offset, st.Spent.Currency)
	spent, err := st.Spent.Sub(adjustment)
	if err != nil {
		return Status{}, fmt.Errorf("offset smoothed spend: %w", err)
	}
	remaining, err := st.Remaining.Add(adjustment)
	if err != nil {
		return Status{}, fmt.Errorf("offset smoothed remainder: %w", err)
	}
	st.Spent, st.Remaining = spent, remaining
	st.Percent = percent(spent, st.Limit)
	st.State = classifyDirected(st.Budget.Direction, spent, st.Limit, nearThreshold)
	return st, nil
}
