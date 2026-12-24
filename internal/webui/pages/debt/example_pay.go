// SPDX-License-Identifier: MIT

package debt

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
)

// course is what paying leads to. left, paid and added are the amounts of each debt month by month;
// left starts with today.
type course struct {
	ends              bool
	last              int
	done              map[string]int
	left, paid, added map[string][]int64
	interest          int64
}

// pay runs a plan. With share, what a debt no longer needs goes to the next one.
func pay(in []record, extra int64, share bool) course {
	c := course{done: map[string]int{}, left: map[string][]int64{}, paid: map[string][]int64{}, added: map[string][]int64{}}
	owed := make([]int64, len(in))
	budget := extra
	for i, r := range in {
		owed[i], budget = r.owed, budget+r.minimum
		c.left[r.id] = []int64{r.owed}
	}
	for month := 1; month <= 1200 && len(c.done) < len(in); month++ {
		left := budget
		gone := make([]int64, len(in))
		put := func(i int, most int64) {
			paid := min(most, owed[i])
			owed[i] -= paid
			left -= paid
			gone[i] += paid
		}
		for i, r := range in {
			added := (owed[i]*r.rate + 60_000) / 120_000
			owed[i] += added
			c.interest += added
			c.added[r.id] = append(c.added[r.id], added)
			put(i, r.minimum)
		}
		for i, r := range in {
			if share {
				put(i, left)
			}
			c.left[r.id], c.paid[r.id] = append(c.left[r.id], owed[i]), append(c.paid[r.id], gone[i])
			if _, before := c.done[r.id]; owed[i] == 0 && !before {
				c.done[r.id], c.last = month, month
			}
		}
	}
	c.ends = len(c.done) == len(in)
	return c
}

// month is a day in the k-th month of payments.
func (e *example) month(k int) time.Time { return date(e.today.Year(), int(e.today.Month())+k, 15) }

func between(late, early int) debt.Span {
	return debt.Span{Years: max(late-early, 0) / 12, Months: max(late-early, 0) % 12}
}

// stop compares an extra amount with paying each debt by itself, and with the plan without it.
func (e *example) stop(in []record, extra int64) debt.Stop {
	with, without, alone := pay(in, extra, true), pay(in, 0, true), pay(in, 0, false)
	out := debt.Stop{Extra: usd(extra), Effect: debt.Same, Saves: usd(0), Less: usd(0), Road: e.road(in, with)}
	if !with.ends {
		out.Effect = debt.Still
		return out
	}
	out.Done = e.month(with.last)
	if out.Rescues = !without.ends; without.ends {
		out.Sooner, out.Less = between(without.last, with.last), usd(without.interest-with.interest)
	}
	switch {
	case !alone.ends:
		out.Effect = debt.Ends
		return out
	case alone.last > with.last:
		out.Effect, out.By = debt.Sooner, between(alone.last, with.last)
	case alone.interest > with.interest:
		out.Effect = debt.Cheaper
	}
	out.Saves = usd(alone.interest - with.interest)
	return out
}

// road lists the debts in the order in which they are gone.
func (e *example) road(in []record, how course) debt.Road {
	out := debt.Road{Days: []time.Time{e.today}}
	for k := 1; k <= how.last; k++ {
		out.Days = append(out.Days, e.month(k))
	}
	for k := range out.Days {
		sum := usd(0)
		for _, r := range in {
			if k < len(how.left[r.id]) {
				sum.Amount += how.left[r.id][k]
			}
		}
		out.Left = append(out.Left, sum)
		for _, r := range in {
			if how.done[r.id] != k || k == 0 {
				continue
			}
			d := debt.RoadDebt{AccountID: r.id, Name: r.name, Done: e.month(k)}
			for _, left := range how.left[r.id] {
				d.Left = append(d.Left, usd(left))
			}
			out.Debts = append(out.Debts, d)
		}
	}
	return out
}

// years folds the payments on one debt by calendar year.
func (e *example) years(r record, how course) []debt.Year {
	var out []debt.Year
	for k := 1; k <= how.done[r.id]; k++ {
		m := debt.Month{Day: e.month(k), Paid: r.amount(how.paid[r.id][k-1]), Interest: r.amount(how.added[r.id][k-1]), Left: r.amount(how.left[r.id][k])}
		if n := len(out); n == 0 || out[n-1].Year != m.Day.Year() {
			out = append(out, debt.Year{Year: m.Day.Year(), Paid: r.amount(0), Interest: r.amount(0)})
		}
		year := &out[len(out)-1]
		year.Paid = money.New(year.Paid.Amount+m.Paid.Amount, m.Paid.Currency)
		year.Interest = money.New(year.Interest.Amount+m.Interest.Amount, m.Paid.Currency)
		year.Left, year.Months = m.Left, append(year.Months, m)
	}
	return out
}
