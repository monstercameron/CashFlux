// SPDX-License-Identifier: MIT

package debt

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// growing is how many months are shown of a plan that never ends.
const growing = 120

// road is what is left of each debt, month by month, at an extra and in an order.
func (b *books) road(extra int64, by payoff.Strategy, after ending) (Road, error) {
	debts, months := after.plan.Debts, after.plan.Months
	if !after.ends {
		var err error
		// A debt may grow beyond any amount within ten years. Then the picture ends before that.
		for months = growing; ; months /= 2 {
			if debts, err = payoff.Months(b.debts(), extra, by, months); err == nil {
				break
			}
			if months <= 2 {
				return Road{}, err
			}
		}
	}
	shown := points(months, mostPoints-1)
	for _, d := range debts {
		if d.Month > 0 {
			shown = append(shown, d.Starts+d.Month)
		}
	}
	slices.Sort(shown)
	shown = slices.Compact(shown)
	out, when := Road{Days: []time.Time{b.Today}}, b.clocks()
	shown = slices.DeleteFunc(shown, func(k int) bool { return b.early(debts, when, k) })
	for _, k := range shown {
		out.Days = append(out.Days, lastOf(debts, when, k))
	}
	sums := make([]int64, len(out.Days))
	for i, d := range debts {
		part := RoadDebt{AccountID: d.ID, Name: d.Name, Left: []money.Money{b.amount(b.planned[i].InBase.Balance)}}
		for _, k := range shown {
			part.Left = append(part.Left, b.amount(b.leftOf(d, i, k)))
		}
		if d.Month > 0 {
			part.Done = when[i].at(d.Month)
		}
		for at, left := range part.Left {
			var err error
			if sums[at], err = money.Add(sums[at], left.Amount); err != nil {
				return Road{}, err
			}
		}
		out.Debts = append(out.Debts, part)
	}
	for _, sum := range sums {
		out.Left = append(out.Left, b.amount(sum))
	}
	slices.SortStableFunc(out.Debts, func(x, y RoadDebt) int {
		if x.Done.IsZero() != y.Done.IsZero() {
			return cmp.Compare(y.Done.Unix(), x.Done.Unix())
		}
		return x.Done.Compare(y.Done)
	})
	return out, nil
}

// leftOf is what is left of the i-th debt after a month of the plan: all of it before its first payment.
func (b *books) leftOf(d payoff.DebtOutcome, i, month int) int64 {
	switch at := month - d.Starts; {
	case at <= 0:
		return b.planned[i].InBase.Balance
	case at <= len(d.Rows):
		return d.Rows[at-1].Left
	default:
		return 0
	}
}

// early reports whether a month in which debts still wait has no day after today of its own. That is the month of a
// payment that is late: the picture has it with the month after it.
func (b *books) early(debts []payoff.DebtOutcome, when []clock, month int) bool {
	waits := slices.ContainsFunc(debts, func(d payoff.DebtOutcome) bool { return month <= d.Starts })
	return waits && !lastOf(debts, when, month).After(b.Today)
}

// lastOf is the day of the last payment of a month of the plan, on the debts that have begun and are not gone before it.
func lastOf(debts []payoff.DebtOutcome, when []clock, month int) time.Time {
	var out time.Time
	for i, d := range debts {
		at := month - d.Starts
		if day := when[i].at(at); at > 0 && day.After(out) && (d.Month == 0 || at <= d.Month) {
			out = day
		}
	}
	return out
}

// points are the months to show of a plan: every one, or evenly fewer of a long one and always the last.
func points(months, most int) []int {
	step := max(1, (months+most-1)/most)
	var out []int
	for k := months; k > 0; k -= step {
		out = append(out, k)
	}
	slices.Reverse(out)
	return out
}

// ahead is what is left in all after the months of a way of paying that ends.
func (b *books) ahead(way ending) ([]DayAmount, error) {
	if !way.ends {
		return nil, nil
	}
	when := b.clocks()
	var out []DayAmount
	for _, k := range points(way.plan.Months, mostPoints) {
		if b.early(way.plan.Debts, when, k) {
			continue
		}
		point := DayAmount{Day: lastOf(way.plan.Debts, when, k), Amount: money.Zero(b.base)}
		for i, d := range way.plan.Debts {
			var err error
			if point.Amount.Amount, err = money.Add(point.Amount.Amount, b.leftOf(d, i, k)); err != nil {
				return nil, err
			}
		}
		out = append(out, point)
	}
	return out, nil
}
