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
			shown = append(shown, d.Month)
		}
	}
	slices.Sort(shown)
	shown = slices.Compact(shown)
	out, when := Road{Days: []time.Time{b.Today}}, clocks(b.planned)
	for _, k := range shown {
		out.Days = append(out.Days, lastOf(debts, when, k))
	}
	sums := make([]int64, len(out.Days))
	for i, d := range debts {
		part := RoadDebt{AccountID: d.ID, Name: d.Name, Left: []money.Money{b.amount(b.planned[i].InBase.Balance)}}
		for _, k := range shown {
			left := int64(0)
			if k <= len(d.Rows) {
				left = d.Rows[k-1].Left
			}
			part.Left = append(part.Left, b.amount(left))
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

// lastOf is the day of the last payment of a month, on the debts that are not gone before it.
func lastOf(debts []payoff.DebtOutcome, when []clock, month int) time.Time {
	var out time.Time
	for i, d := range debts {
		if day := when[i].at(month); day.After(out) && (d.Month == 0 || month <= d.Month) {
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
	when := clocks(b.planned)
	var out []DayAmount
	for _, k := range points(way.plan.Months, mostPoints) {
		point := DayAmount{Day: lastOf(way.plan.Debts, when, k), Amount: money.Zero(b.base)}
		for _, d := range way.plan.Debts {
			if k <= len(d.Rows) {
				var err error
				if point.Amount.Amount, err = money.Add(point.Amount.Amount, d.Rows[k-1].Left); err != nil {
					return nil, err
				}
			}
		}
		out = append(out, point)
	}
	return out, nil
}
