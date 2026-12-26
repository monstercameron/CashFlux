// SPDX-License-Identifier: MIT

// Package smoothing implements annual/quarterly bill smoothing (sinking-fund
// accrual) for recurring cash flows (XC3). A large yearly premium that lands in
// one budget period is really a small monthly cost of living; smoothing spreads
// it so the off periods accrue a virtual monthly set-aside and the landing period
// reads roughly on-pace instead of a large one-period blowout.
//
// The package is pure (no syscall/js): it computes the per-month accrual, detects
// which periods a bill lands in, and identifies the system-managed sinking-fund
// goal that holds the set-aside. Persistence, goal creation, and UI live in the
// layers above.
package smoothing

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// GoalCustomKey is the Goal.Custom entry that marks a goal as the system-managed
// sinking fund for a smoothed recurring. Its value is the owning recurring's ID.
// Readers use IsSmoothingGoal / SmoothingGoalFor rather than the raw key.
const GoalCustomKey = "smoothingRecurringID"

// SetAside returns what a budget puts aside from start up to but not including end for an amount
// that comes with a cadence: nearly the same every month, and by its days in a part of a month. Periods
// that follow each other add up to what is set aside in all of them, and a whole cycle to the amount,
// to the cent. It is zero for a cadence without months in between. See CashFlux.Budgets.saved and
// CashFlux.Smoothing.spanSetAside in formal/lean.
func SetAside(amount money.Money, c domain.RecurringCadence, start, end time.Time) (money.Money, error) {
	months := c.Months()
	if months < 2 || !end.After(start) || !beforeCalendarDay(start, end) {
		return money.Zero(amount.Currency), nil
	}
	if amount.Amount == 0 {
		return money.Zero(amount.Currency), nil
	}
	from, before, err := saved(amount.Amount, months, start)
	if err != nil {
		return money.Money{}, err
	}
	to, after, err := saved(amount.Amount, months, end)
	if err != nil {
		return money.Money{}, err
	}
	total, err := combineCycles(amount.Amount, to-from, before, after)
	if err != nil {
		return money.Money{}, err
	}
	return money.New(total, amount.Currency), nil
}

// beforeCalendarDay reports whether start's calendar date strictly precedes end's.
func beforeCalendarDay(start, end time.Time) bool {
	sy, sm, sd := start.Date()
	ey, em, ed := end.Date()
	if sy != ey {
		return sy < ey
	}
	if sm != em {
		return sm < em
	}
	return sd < ed
}

// combineCycles computes cycles*amount + (after - before) without false int64 overflow when
// cycles > 0 and (after - before) opposes the sign of amount. See CashFlux.Smoothing.combineCycles.
func combineCycles(amount, cycles, before, after int64) (int64, error) {
	var diff int64
	switch {
	case cycles > 0 && ((amount > 0 && after < before) || (amount < 0 && after > before)):
		cycles--
		diff = (amount - before) + after
	default:
		var err error
		diff, err = money.Sub(after, before)
		if err != nil {
			return 0, err
		}
	}
	whole, err := money.Mul(amount, cycles)
	if err != nil {
		return 0, err
	}
	return money.Add(whole, diff)
}

// saved returns how many whole cycles lie before a day, and how much of the amount the current one
// has put aside by then.
func saved(minor int64, months int, day time.Time) (cycle int64, part int64, err error) {
	inMonth := int64(time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day())
	month := int64(day.Year())*12 + int64(day.Month()) - 1
	m := int64(months)
	cycle = month / m
	rem := month % m
	if rem < 0 {
		rem += m
		cycle--
	}
	part, err = money.MulDiv(minor, rem*inMonth+int64(day.Day()-1), m*inMonth, money.RoundHalfAwayFromZero)
	return cycle, part, err
}

// OccurrencesIn returns the days on which the recurring's payments are due within the half-open
// window [start, end), ordered ascending, on either side of NextDue. A degenerate
// or empty window returns nil.
func OccurrencesIn(r domain.Recurring, start, end time.Time) []time.Time {
	if !end.After(start) {
		return nil
	}
	var out []time.Time
	for _, payment := range r.Payments(start, end.Add(-1)) {
		out = append(out, payment.Day)
	}
	return out
}

// NextFrom returns the first due date on or after a day, or the zero time when the recurring has none.
func NextFrom(r domain.Recurring, day time.Time) time.Time {
	if days := OccurrencesIn(r, day, day.AddDate(1, 0, 1)); len(days) > 0 {
		return days[0]
	}
	return time.Time{}
}

// LandsIn reports whether a smoothed recurring's bill lands within [start, end) —
// the "landing period" whose posted spend the accrued fund offsets. Non-smoothed
// recurrings never land (they are not smoothed at all).
func LandsIn(r domain.Recurring, start, end time.Time) bool {
	if !r.Smooths() {
		return false
	}
	return len(OccurrencesIn(r, start, end)) > 0
}

// IsSmoothingGoal reports whether a goal is a system-managed sinking fund created
// for a smoothed recurring (it carries the GoalCustomKey marker).
func IsSmoothingGoal(g domain.Goal) bool {
	if g.Custom == nil {
		return false
	}
	v, ok := g.Custom[GoalCustomKey]
	if !ok {
		return false
	}
	s, ok := v.(string)
	return ok && s != ""
}

// SmoothingRecurringID returns the recurring ID a system-managed sinking-fund goal
// belongs to, or "" when the goal is not a smoothing goal.
func SmoothingRecurringID(g domain.Goal) string {
	if g.Custom == nil {
		return ""
	}
	if s, ok := g.Custom[GoalCustomKey].(string); ok {
		return s
	}
	return ""
}

// SmoothingGoalFor returns the system-managed sinking-fund goal owned by
// recurringID, and true when one exists among goals.
func SmoothingGoalFor(goals []domain.Goal, recurringID string) (domain.Goal, bool) {
	for _, g := range goals {
		if SmoothingRecurringID(g) == recurringID {
			return g, true
		}
	}
	return domain.Goal{}, false
}
