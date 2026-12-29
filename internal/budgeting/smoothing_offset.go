// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

// SmoothingLandingItemsWithRates returns checked landing offsets in the
// budget's currency: what it counted of bills that are spread over months and that it puts money aside for. A
// payment of one that is somebody else's was not put aside here, so it counts as spent. Missing FX and overflow remain visible to the caller.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func SmoothingLandingItemsWithRates(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, start, end time.Time, rates currency.Rates) (int64, []CommittedItem, error) {
	return counterOf(budget, accounts).landing(recurrings, posted, Known{Accounts: accounts}, start, end, rates)
}

// SmoothingLandingItemsWithKnown is SmoothingLandingItemsWithRates with known bill matches and categories. A payment for a
// due day is offset in its own period by what the bill asked for on that day, whichever day and amount it has: what it is
// more is spent, and what it is less is free again. What became free because a bill stopped is in it too, see CommittedItem.Freed.
// The sum is below zero when more was paid in advance than will be put aside.
func SmoothingLandingItemsWithKnown(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time, rates currency.Rates) (int64, []CommittedItem, error) {
	return counterOf(budget, known.Accounts).landing(recurrings, posted, known, start, end, rates)
}

// SmoothingLandingTogether is SmoothingLandingItemsWithRates for several budgets looked at as one, in one
// currency. The CategoryIDs of a budget are all it tracks, and posted is what at least one of them counts.
func SmoothingLandingTogether(budgets []domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, accounts []domain.Account, start, end time.Time, code string, rates currency.Rates) (int64, error) {
	total, _, err := counterOfAny(budgets, accounts, code).landing(recurrings, posted, Known{Accounts: accounts}, start, end, rates)
	return total, err
}

func (one billCounter) landing(recurrings []domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time, rates currency.Rates) (total int64, items []CommittedItem, err error) {
	code := normalizedLimit(one.budget, rates).Currency
	var payments map[string][]spreadPayment
	for _, r := range recurrings {
		if !r.EverSpread() || !one.countsEver(r) {
			continue
		}
		if payments == nil {
			payments = spreadPayments(posted, known, start, end)
		}
		fund, err := known.fundOf(r, end, code, rates)
		if err != nil {
			return 0, nil, err
		}
		paid, err := one.paidFromFund(r, fund, payments[r.ID], posted, known, start, end, code, rates)
		if err != nil {
			return 0, nil, fmt.Errorf("smoothed recurring %q: %w", r.ID, err)
		}
		counted, err := fund.In(start, end, one.counts)
		if err != nil {
			return 0, nil, fmt.Errorf("smoothed recurring %q: %w", r.ID, err)
		}
		for _, item := range []CommittedItem{
			{RecurringID: r.ID, Label: r.Label, Amount: money.New(paid, code), Smoothed: true},
			{RecurringID: r.ID, Label: r.Label, Amount: money.New(counted.Freed, code), Smoothed: true, Freed: true},
		} {
			if item.Amount.IsZero() {
				continue
			}
			if total, err = money.Add(total, item.Amount.Amount); err != nil {
				return 0, nil, fmt.Errorf("sum smoothed recurring %q: %w", r.ID, err)
			}
			items = append(items, item)
		}
	}
	return total, items, nil
}

// countsEver reports whether the budget counts a bill as it is, or as it was in one of its versions.
func (one billCounter) countsEver(r domain.Recurring) bool {
	return one.counts(r) || slices.ContainsFunc(r.History, func(v domain.BillVersion) bool { return one.counts(r.As(v)) })
}

// fundOf returns what is put aside for a bill, in one currency, at least until a day.
func (k Known) fundOf(r domain.Recurring, until time.Time, code string, rates currency.Rates) (smoothing.Fund, error) {
	key := ""
	if k.trails != nil {
		key = fmt.Sprintf("%s\n%s\n%d", r.ID, code, smoothing.Horizon(until).Year())
		if fund, ok := k.trails.funds[key]; ok {
			return fund, nil
		}
	}
	fund, err := smoothing.FundOf(r, until, func(asked money.Money) (int64, error) {
		size, err := asked.AbsChecked()
		if err == nil {
			size, err = rates.Convert(size, code)
		}
		return size.Amount, err
	})
	if err == nil && k.trails != nil {
		if k.trails.funds == nil {
			k.trails.funds = map[string]smoothing.Fund{}
		}
		k.trails.funds[key] = fund
	}
	return fund, err
}

// spreadPayment is a payment that is known to be for a due day of a bill.
type spreadPayment struct {
	domain.Transaction
	due time.Time
}

// spreadPayments returns the payments from start to before end that are known to be for a due day, by bill. A second one for
// the same day is none: it is spent like any other.
func spreadPayments(posted []domain.Transaction, known Known, start, end time.Time) map[string][]spreadPayment {
	out := map[string][]spreadPayment{}
	if len(known.Matched.ByTxn) == 0 {
		return out
	}
	seen := map[string]bool{}
	for _, t := range posted {
		ref, matched := known.Matched.ByTxn[t.ID]
		if !matched || !dateutil.InRange(t.Date, start, end) || t.IsMoneyBack() || t.IsTransfer() && (!t.Amount.IsNegative() || !t.CountsInReports()) {
			continue
		}
		if key := billmatch.Key(ref.RecurringID, ref.Due); !seen[key] {
			seen[key] = true
			out[ref.RecurringID] = append(out[ref.RecurringID], spreadPayment{t, ref.Due})
		}
	}
	return out
}

// paidFromFund adds up what the payments of a bill took from what was put aside for it: what was asked for on the due day of
// each one, whether it was more or less than that. Of a transfer, which is not in what was spent, it has only what was less.
func (one billCounter) paidFromFund(r domain.Recurring, fund smoothing.Fund, payments []spreadPayment, posted []domain.Transaction, known Known, start, end time.Time, code string, rates currency.Rates) (total int64, err error) {
	taken := map[time.Time]bool{}
	for _, t := range payments {
		taken[dateutil.CalendarDayUTC(t.due)] = true
		asked, was, ok, err := fund.Asked(t.due)
		if err != nil {
			return 0, err
		}
		if !ok || !one.counts(was) {
			continue
		}
		if t.IsTransfer() {
			if !ownsTransactionScope(one.budget, t.Transaction) {
				continue
			}
			worth, err := worthIn(t.Transaction, posted, code, rates)
			if err != nil {
				return 0, err
			}
			asked = max(asked-worth, 0)
		} else if counts, err := one.spendsOn(was, t.Transaction, known.Categories); err != nil {
			return 0, err
		} else if !counts {
			continue
		}
		if total, err = money.Add(total, asked); err != nil {
			return 0, err
		}
	}
	open := slices.DeleteFunc(fund.Due(start, end), func(due time.Time) bool {
		_, was, _, _ := fund.Asked(due)
		_, matched := known.Matched.ByDue[billmatch.Key(r.ID, due)]
		return matched || taken[due] || !one.counts(was)
	})
	if len(open) == 0 {
		return total, nil
	}
	found, err := postedContributionsExcept(one.budget, posted, r.ForHistoryOn(open[0]), start, end, rates, known.Matched.Taken)
	if err != nil {
		return 0, err
	}
	for i, amount := range found[:min(len(found), len(open))] {
		part, err := rates.Convert(amount, code)
		if err == nil && (len(r.History) > 0 || !r.FirstDue.IsZero()) {
			part.Amount, _, _, err = fund.Asked(open[i])
		}
		if err == nil {
			total, err = money.Add(total, part.Amount)
		}
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}

// worthIn returns what an outgoing transfer is worth in one currency.
func worthIn(t domain.Transaction, posted []domain.Transaction, code string, rates currency.Rates) (int64, error) {
	worth, err := transferWorth(t, posted, code, rates)
	if err == nil {
		worth, err = rates.Convert(worth, code)
	}
	return worth.Amount, err
}

// spendsOn reports whether what the budget counts of a payment is, at least in part, in the category of the bill.
func (one billCounter) spendsOn(r domain.Recurring, t domain.Transaction, categories []domain.Category) (bool, error) {
	amount, ok, err := one.spends(t)
	if err != nil || !ok || !amount.IsPositive() || !t.HasSplits() {
		return ok && err == nil && amount.IsPositive(), err
	}
	covers := categorytree.DescendantsOfAll(categories, []string{r.CategoryID})
	inBill := domain.Budget{CategoryID: r.CategoryID, Direction: one.budget.Direction, Scope: one.budget.Scope, OwnerID: one.budget.OwnerID}
	part, ok, err := ContributionChecked(inBill, t, func(id string) bool { return covers[id] })
	return ok && err == nil && part.IsPositive(), err
}

// transfersOfSpread adds up what transfers paid for a bill beyond what was put aside for the due days that they are for.
func (one billCounter) transfersOfSpread(fund smoothing.Fund, payments []spreadPayment, posted []domain.Transaction, start, end time.Time, code string, rates currency.Rates) (paid, fromFund int64, err error) {
	for _, t := range payments {
		if !t.IsTransfer() || !dateutil.InRange(t.Date, start, end) || !ownsTransactionScope(one.budget, t.Transaction) {
			continue
		}
		asked, was, ok, err := fund.Asked(t.due)
		if err != nil {
			return 0, 0, err
		}
		if !ok {
			asked = 0
		}
		if !one.counts(was) {
			continue
		}
		worth, err := worthIn(t.Transaction, posted, code, rates)
		if err == nil {
			paid, err = money.Add(paid, worth)
		}
		if err == nil {
			fromFund, err = money.Add(fromFund, min(worth, asked))
		}
		if err != nil {
			return 0, 0, err
		}
	}
	return paid, fromFund, nil
}

// ApplySmoothingOffsetChecked takes a bill that was paid from what was set aside out of what a period spent, and
// preserves the evaluated cap. The bill has to be in Spent. What is left can be below zero, when more money came
// back in the period than was spent besides the bill, and the offset is below zero when something counts as spent
// that is no payment of these days. An error means that an amount cannot be held.
func ApplySmoothingOffsetChecked(st Status, offset int64, nearThreshold float64) (Status, error) {
	if offset == 0 {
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
