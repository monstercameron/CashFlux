// SPDX-License-Identifier: MIT

package goalplan

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalinterest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// Saver is a goal that gets an amount every month. Amounts are minor units of its currency.
type Saver struct {
	Have, Target int64
	// First is what it still gets in the first month, which may have begun, and Monthly what it gets
	// in every later one. Neither is below zero.
	First, Monthly int64
	// Due and Bills are what others bring in the first month and in every later one, for example the
	// bill of a loan. That comes first, and out of nothing that Left has. Neither is below zero.
	Due, Bills int64
	// With are the savers before this one that pay for the same thing, for example the same loan.
	// What they get this one has as well, and it wants only the rest of its amount.
	With []int
	// Convert turns an amount of saver from into this saver's currency. When nil, both share a currency.
	Convert func(from int, amount int64) (int64, error)
	// Wait is in how many months from the first one on it gets only what others bring. The month after them
	// brings Monthly.
	Wait int
	// Growth is the interest of one month. It is added at the start of every month but the first, as
	// in goalinterest.Project, which formal/lean/CashFlux/SavingGrowth.lean proves.
	Growth money.Rate
	// DebtAPR is the yearly interest rate in percent on a linked debt payoff goal. When positive,
	// each month after the first charges a twelfth of it on the remaining debt balance, matching
	// payoff.Amortize.
	DebtAPR float64
	// DebtLater are the rates that take over from DebtAPR.
	DebtLater []DebtRate
	// DebtBalance is the total remaining principal on the linked debt at the start of the path, in
	// minor units of the saver's currency. When positive and greater than Target-Have (a partial
	// payoff goal), monthly debt interest is charged on the full remaining debt rather than only on
	// the goal's remaining target. When zero, interest is charged on Target-Have (a full payoff goal).
	DebtBalance int64
}

// pays is what the saver wants in a month, the first of which is zero.
func (s Saver) pays(month int, lacks int64) int64 {
	switch {
	case month < s.Wait:
		return 0
	case month == 0:
		return min(s.First, lacks)
	}
	return min(s.Monthly, lacks)
}

// comes is what others bring in a month, the first of which is zero.
func (s Saver) comes(month int, lacks int64) int64 {
	if month == 0 {
		return min(s.Due, lacks)
	}
	return min(s.Bills, lacks)
}

// grown is a balance at the start of a month, with the interest of the month before.
func grown(have int64, growth money.Rate) (int64, error) {
	interest, err := growth.Of(max(have, 0), money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, err
	}
	return money.Add(have, interest)
}

// Least returns the least amount that, set aside every month, makes Path reach the target within some
// months, of which there is at least one. It is what a goal with a day asks for, so what is asked for
// and the month it leads to cannot disagree. formal/lean/CashFlux/GoalAsk.lean proves that no smaller
// amount is enough, and that a larger one is.
//
// The first amount is set aside now and the last one months-1 months from now, the last month that
// begins before the goal's day. What is there grows between them, so have grows for months-1 months
// and the last amount not at all. The formula for equal payments at the end of each month lets have
// grow for one month more and comes out lower; docs/adr/0002-money.md has an example.
func Least(have, target, months int64, growth money.Rate) (int64, error) {
	missing, err := money.Sub(target, have)
	if err != nil || missing <= 0 {
		return 0, err
	}
	high, err := money.CeilDiv(missing, months) // enough without any interest
	if err != nil || growth.Sign() <= 0 {
		return high, err
	}
	// after is the balance when all months have passed. More than fits is more than any target.
	after := func(each int64) int64 {
		balance, err := money.Add(have, each)
		for month := int64(1); month < months && err == nil; month++ {
			if balance, err = grown(balance, growth); err == nil {
				balance, err = money.Add(balance, each)
			}
		}
		if err != nil {
			return math.MaxInt64
		}
		return balance
	}
	low, atLow, atHigh := int64(0), after(0), after(high)
	if atLow >= target {
		return 0, nil // the interest is enough
	}
	// low is too little and high is enough. The balance grows with the amount almost in a straight line,
	// so the first tries go to where that line meets the target.
	for tries := 0; high-low > 1; tries++ {
		try := low + (high-low)/2
		if tries < 8 {
			if step, err := money.MulDiv(high-low, target-atLow, atHigh-atLow, money.RoundCeiling); err == nil {
				try = min(max(low+step, low+1), high-1)
			}
		}
		if at := after(try); at < target {
			low, atLow = try, at
		} else {
			high, atHigh = try, at
		}
	}
	return high, nil
}

// DebtMonthlyRate converts a yearly debt APR in percent into the exact monthly interest rate
// (APR / 12), matching payoff.Amortize and ADR 0002 rule 13. Non-positive rates return zero.
func DebtMonthlyRate(aprPercent float64) (money.Rate, error) {
	yearly, err := money.Percent(aprPercent)
	if err != nil {
		return money.Rate{}, fmt.Errorf("goalplan: debt rate: %w", err)
	}
	if yearly.Sign() <= 0 {
		return money.Rate{}, nil
	}
	twelve, _ := money.NewRate(12, 1)
	rate, err := yearly.Div(twelve)
	if err != nil {
		return money.Rate{}, fmt.Errorf("goalplan: debt rate: %w", err)
	}
	return rate, nil
}

// DebtRate is a yearly rate of a debt in percent that holds from a month on, counted from the first month of
// a path, which is 0 and bears no interest.
type DebtRate struct {
	Month int
	APR   float64 // float: the rate as the account stores it, read as a decimal number
}

// DebtRates returns the rate of a debt in a month, and those that begin in the months after it. A month is
// charged the rate of the day on which the debt is paid in it, as its schedule is.
func DebtRates(debt domain.Account, month time.Time) (now DebtRate, later []DebtRate, known bool) {
	first := dateutil.CalendarDayUTC(month)
	day := debt.DueDayOfMonth
	if day <= 0 {
		day = first.Day()
	}
	first = dateutil.MonthStart(first)
	apr, known := debt.RateAPROn(month)
	now = DebtRate{APR: apr}
	if !known {
		return now, nil, false
	}
	var from []time.Time
	for _, change := range debt.RateHistory {
		if on := dateutil.CalendarDayUTC(change.From); on.After(dateutil.CalendarDayUTC(month)) {
			from = append(from, on)
		}
	}
	slices.SortFunc(from, time.Time.Compare)
	for _, on := range from {
		after := max(1, (on.Year()-first.Year())*12+int(on.Month()-first.Month()))
		if payoff.PaymentDate(first, day, after).Before(on) {
			after++
		}
		if next, _ := debt.RateAPROn(payoff.PaymentDate(first, day, after)); next != apr {
			apr = next
			later = append(later, DebtRate{Month: after, APR: next})
		}
	}
	return now, later, true
}

// LeastDebt returns the least monthly payment that reduces a debt of balance owed by missing (to
// owed - missing) within months payments, matching Path to the minor unit. The first payment is
// made now, and each of the remaining months-1 months charges debtRate on the full remaining debt
// balance (rounded half away from zero) before that month's payment. later are the rates that take over from
// debtRate, by month.
// formal/lean/CashFlux/DebtGoal.lean proves that LeastDebt reaches the target in time and that no
// smaller payment does.
func LeastDebt(owed, missing, months int64, debtRate money.Rate, later ...DebtRate) (int64, error) {
	if missing <= 0 {
		return 0, nil
	}
	if debtRate.Sign() < 0 {
		return 0, goalinterest.ErrInvalid
	}
	flat, err := money.CeilDiv(missing, months)
	if err != nil || debtRate.Sign() == 0 && len(later) == 0 || months == 1 {
		return flat, err
	}
	rates, err := debtRatesFrom(debtRate, later)
	if err != nil {
		return 0, err
	}
	owed = max(owed, missing)
	floor := owed - missing
	reaches := func(each int64) bool {
		bal := owed - each
		if bal <= floor {
			return true
		}
		for month := int64(1); month < months; month++ {
			interest, err := rates.in(int(month)).Of(bal, money.RoundHalfAwayFromZero)
			if err != nil || interest >= each && rates.settled(int(month)) {
				return false
			}
			if bal, err = money.Add(bal, interest-each); err != nil {
				return false
			}
			if bal <= floor {
				return true
			}
		}
		return false
	}
	low, high := flat-1, missing
	for high-low > 1 {
		try := low + (high-low)/2
		if reaches(try) {
			high = try
		} else {
			low = try
		}
	}
	return high, nil
}

// Path returns the balance at the end of each month, up to the one in which the target is reached.
// The last payment is only what is still missing. reached is false when that takes longer than a
// hundred years; the balances up to then are not returned.
func Path(s Saver) (balances []int64, reached bool, err error) {
	paths, err := Paths([]Saver{s}, nil)
	if err != nil || paths[0] == nil {
		return nil, false, err
	}
	return paths[0], true, nil
}

// Paths plays several savers together. left is what there is for them each month, given to the
// first ones first, each up to what it gets, so that what one no longer needs goes to the next. With
// nil everyone gets all of it. Entry i holds the balances of saver i as in Path, and is nil when it
// does not get there within a hundred years.
func Paths(savers []Saver, left *Left) ([][]int64, error) {
	st, err := newPathState(savers)
	if err != nil {
		return nil, err
	}
	for month := 0; month <= goalinterest.MaxMonths && st.open > 0; month++ {
		wants, moves, err := st.prepare(month)
		if err != nil {
			return nil, err
		}
		if st.open == 0 {
			break
		}
		gets, err := left.give(wants, month, &st.sharing)
		if err != nil {
			return nil, err
		}
		moreMoves, err := st.apply(gets)
		if err != nil {
			return nil, err
		}
		if month > 0 && !moves && !moreMoves {
			break
		}
	}
	for i := range st.paths {
		if !st.reached[i] {
			st.paths[i] = nil
		}
	}
	return st.paths, nil
}

type pathState struct {
	savers []Saver
	// debtRates are nil for a saver that pays off no debt, or one that never bears interest.
	debtRates []debtRates
	paths     [][]int64
	have      []int64
	owed      []int64
	debtFloor []int64
	done      []bool
	reached   []bool
	hopeless  []bool
	open      int
	// wants and sharing are used again every month: a path can take a hundred years, and a trial of a
	// goal plays dozens of them.
	wants   []int64
	sharing sharing
}

// sharing holds the lists of one Left.Give: what is wanted and what is given, in the household's currency,
// and what each gets.
type sharing struct{ values, given, gets []int64 }

func newPathState(savers []Saver) (*pathState, error) {
	rates, err := debtRatesOf(savers)
	if err != nil {
		return nil, err
	}
	n := len(savers)
	st := &pathState{
		savers:    savers,
		debtRates: rates,
		paths:     make([][]int64, n),
		have:      make([]int64, n),
		owed:      make([]int64, n),
		debtFloor: make([]int64, n),
		done:      make([]bool, n),
		reached:   make([]bool, n),
		hopeless:  make([]bool, n),
		open:      n,
		wants:     make([]int64, n),
	}
	for i, s := range savers {
		if s.First < 0 || s.Monthly < 0 || s.Due < 0 || s.Bills < 0 || s.DebtBalance < 0 || s.Growth.Sign() < 0 {
			return nil, goalinterest.ErrInvalid
		}
		st.have[i] = s.Have
		if rates[i] != nil {
			lacks0, err := money.Sub(s.Target, s.Have)
			if err != nil {
				return nil, err
			}
			lacks0 = max(lacks0, 0)
			st.owed[i] = max(s.DebtBalance, lacks0)
			st.debtFloor[i] = st.owed[i] - lacks0
		}
	}
	return st, nil
}

// prepare begins a month and returns what each saver wants in it, in a list that is good until the next.
func (st *pathState) prepare(month int) (wants []int64, moves bool, err error) {
	wants = st.wants
	clear(wants)
	for i, s := range st.savers {
		if st.done[i] {
			continue
		}
		if st.hopeless[i] {
			wants[i] = s.pays(month, math.MaxInt64)
			already, err := withSum(s, wants)
			if err != nil {
				return nil, false, err
			}
			wants[i] = max(wants[i]-already, 0)
			continue
		}
		if month > 0 {
			moved, ok, err := st.step(i, month)
			if err != nil {
				return nil, false, err
			}
			if !ok {
				st.hopeless[i] = true
				st.paths[i] = nil
				st.open--
				wants[i] = s.pays(month, math.MaxInt64)
				already, err := withSum(s, wants)
				if err != nil {
					return nil, false, err
				}
				wants[i] = max(wants[i]-already, 0)
				continue
			}
			moves = moves || moved
		}
		var lacks int64
		if st.debtRates[i] != nil {
			if st.have[i] < s.Target {
				lacks = max(st.owed[i]-st.debtFloor[i], 0)
			}
		} else {
			lacks, err = money.Sub(s.Target, st.have[i])
			if err != nil {
				return nil, false, fmt.Errorf("goalplan: month %d: %w", month, err)
			}
			lacks = max(lacks, 0)
		}
		brought := s.comes(month, lacks)
		st.have[i] += brought // never above the target
		if st.debtRates[i] != nil {
			st.owed[i] = max(st.owed[i]-brought, 0)
		}
		moves = moves || brought > 0
		wants[i] = s.pays(month, lacks-brought)
		already, err := withSum(s, wants)
		if err != nil {
			return nil, false, err
		}
		wants[i] = max(wants[i]-already, 0)
	}
	return wants, moves, nil
}

func (st *pathState) step(i, month int) (moved, ok bool, err error) {
	s := st.savers[i]
	if st.debtRates[i] != nil {
		interest, intErr := st.debtRates[i].in(month).Of(st.owed[i], money.RoundHalfAwayFromZero)
		if intErr != nil {
			return false, false, nil
		}
		if len(s.With) == 0 && month >= s.Wait && st.debtRates[i].settled(month) {
			if cap, capErr := money.Add(s.Bills, s.Monthly); capErr == nil && interest >= cap {
				return false, false, nil
			}
		}
		nextOwed, addErr := money.Add(st.owed[i], interest)
		if addErr != nil {
			return false, false, nil
		}
		nextHave, subErr := money.Sub(st.have[i], interest)
		if subErr != nil {
			return false, false, nil
		}
		if _, subErr = money.Sub(s.Target, nextHave); subErr != nil {
			return false, false, nil
		}
		st.owed[i], st.have[i] = nextOwed, nextHave
		return interest > 0, true, nil
	}
	now, err := grown(st.have[i], s.Growth)
	if err != nil {
		return false, false, fmt.Errorf("goalplan: month %d: %w", month, err)
	}
	moved = now > st.have[i]
	st.have[i] = now
	return moved, true, nil
}

func (st *pathState) apply(gets []int64) (bool, error) {
	moves := false
	for i, s := range st.savers {
		if st.done[i] || st.hopeless[i] {
			continue
		}
		moves = moves || gets[i] > 0
		st.have[i] += gets[i] // never above the target, or nothing was added
		got, err := withSum(s, gets)
		if err != nil {
			return false, err
		}
		st.have[i] += min(got, max(s.Target-st.have[i], 0))
		moves = moves || got > 0
		if st.debtRates[i] != nil {
			st.owed[i] = max(st.owed[i]-gets[i]-got, 0)
			st.paths[i] = append(st.paths[i], max(st.have[i], 0))
		} else {
			st.paths[i] = append(st.paths[i], st.have[i])
		}
		if st.have[i] >= s.Target {
			st.reached[i] = true
			st.done[i] = true
			st.open--
		}
	}
	return moves, nil
}

// debtRates are the monthly rates of a debt, each from its month on, in order. The first is that of month 0.
type debtRates []struct {
	month int
	rate  money.Rate
}

// in is the rate of a month.
func (r debtRates) in(month int) money.Rate {
	out := r[0].rate
	for _, step := range r[1:] {
		if step.month <= month {
			out = step.rate
		}
	}
	return out
}

// settled reports whether the rate changes no more after a month.
func (r debtRates) settled(month int) bool { return r[len(r)-1].month <= month }

// debtRatesFrom puts the rates that begin later after the one of now.
func debtRatesFrom(now money.Rate, later []DebtRate) (debtRates, error) {
	out := make(debtRates, 1, 1+len(later))
	out[0].rate = now
	for _, step := range later {
		rate, err := DebtMonthlyRate(step.APR)
		if err != nil {
			return nil, err
		}
		out = append(out, struct {
			month int
			rate  money.Rate
		}{step.Month, rate})
	}
	return out, nil
}

// debtRatesOf converts the rates of each saver's debt into monthly ones, matching payoff.Amortize.
func debtRatesOf(savers []Saver) ([]debtRates, error) {
	out := make([]debtRates, len(savers))
	for i, s := range savers {
		if s.DebtAPR <= 0 && len(s.DebtLater) == 0 {
			continue
		}
		now, err := DebtMonthlyRate(s.DebtAPR)
		if err != nil {
			return nil, err
		}
		if out[i], err = debtRatesFrom(now, s.DebtLater); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// withSum converts and adds what earlier savers for the same debt want or get, in s's currency.
func withSum(s Saver, amounts []int64) (int64, error) {
	var total int64
	for _, j := range s.With {
		part := amounts[j]
		if part <= 0 {
			continue
		}
		if s.Convert != nil {
			var err error
			if part, err = s.Convert(j, part); err != nil {
				return 0, err
			}
		}
		if part > 0 {
			var err error
			if total, err = money.Add(total, part); err != nil {
				return 0, err
			}
		}
	}
	return total, nil
}

// Left is what is left in a month for goals of different currencies.
type Left struct {
	// First is what the first month still has, and Amount what every later one has, in the
	// household's currency.
	First, Amount int64
	// Value returns what an amount of saver i is worth in the household's currency, and Part how
	// much of saver i that value buys, never more than was asked for.
	Value func(i int, amount int64) (int64, error)
	Part  func(i int, value int64) (int64, error)
}

func (l *Left) give(wants []int64, month int, in *sharing) ([]int64, error) {
	if l == nil {
		return wants, nil
	}
	if month == 0 {
		return l.share(l.First, wants, in)
	}
	return l.share(l.Amount, wants, in)
}

// Give shares out what there is in the household's currency. Entry i is what saver i gets of what it
// wants, both in its own currency.
func (l *Left) Give(there int64, wants []int64) ([]int64, error) {
	return l.share(there, wants, &sharing{})
}

// share is Give with lists to use. What it returns is good until they are used again.
func (l *Left) share(there int64, wants []int64, in *sharing) ([]int64, error) {
	in.values, in.gets = append(in.values[:0], wants...), append(in.gets[:0], wants...)
	for i, want := range wants {
		if want == 0 {
			continue
		}
		var err error
		if in.values[i], err = l.Value(i, want); err != nil {
			return nil, err
		}
	}
	in.given = Give(in.given[:0], there, in.values)
	for i, given := range in.given {
		if given >= in.values[i] {
			continue
		}
		part, err := l.Part(i, given)
		if err != nil {
			return nil, err
		}
		in.gets[i] = min(max(part, 0), wants[i])
	}
	return in.gets, nil
}
