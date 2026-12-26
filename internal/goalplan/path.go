// SPDX-License-Identifier: MIT

package goalplan

import (
	"fmt"
	"math"
	"slices"

	"github.com/monstercameron/CashFlux/internal/goalinterest"
	"github.com/monstercameron/CashFlux/internal/money"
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
	// each month after the first charges a twelfth of it on the remaining balance (Target - Have),
	// matching payoff.Amortize.
	DebtAPR float64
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
	paths := make([][]int64, len(savers))
	have := make([]int64, len(savers))
	done := make([]bool, len(savers))
	debtRates, err := debtRatesOf(savers)
	if err != nil {
		return nil, err
	}
	open := len(savers)
	for i, s := range savers {
		if s.First < 0 || s.Monthly < 0 || s.Due < 0 || s.Bills < 0 || s.Growth.Sign() < 0 {
			return nil, goalinterest.ErrInvalid
		}
		have[i] = s.Have
	}
	for month := 0; month <= goalinterest.MaxMonths && open > 0; month++ {
		wants := make([]int64, len(savers))
		moves := false
		for i, s := range savers {
			if done[i] {
				continue
			}
			if month > 0 {
				var ok, moved bool
				have[i], moved, ok, err = stepBalance(have[i], s, debtRates[i], month)
				if err != nil {
					return nil, err
				}
				if !ok {
					done[i] = true
					open--
					continue
				}
				moves = moves || moved
			}
			lacks, err := money.Sub(s.Target, have[i])
			if err != nil {
				return nil, fmt.Errorf("goalplan: month %d: %w", month, err)
			}
			lacks = max(lacks, 0)
			brought := s.comes(month, lacks)
			have[i] += brought // never above the target
			moves = moves || brought > 0
			wants[i] = s.pays(month, lacks-brought)
			already, err := withSum(s, wants)
			if err != nil {
				return nil, err
			}
			wants[i] = max(wants[i]-already, 0)
		}
		gets, err := left.give(wants, month)
		if err != nil {
			return nil, err
		}
		for i := range savers {
			if done[i] {
				continue
			}
			moves = moves || gets[i] > 0
			have[i] += gets[i] // never above the target, or nothing was added
			got, err := withSum(savers[i], gets)
			if err != nil {
				return nil, err
			}
			have[i] += min(got, max(savers[i].Target-have[i], 0))
			moves = moves || got > 0
			paths[i] = append(paths[i], have[i])
			if have[i] >= savers[i].Target {
				done[i] = true
				open--
			}
		}
		if month > 0 && !moves {
			break
		}
	}
	for i := range paths {
		if !done[i] {
			paths[i] = nil
		}
	}
	return paths, nil
}

// debtRatesOf converts each saver's DebtAPR into a monthly rate matching payoff.Amortize.
func debtRatesOf(savers []Saver) ([]money.Rate, error) {
	rates := make([]money.Rate, len(savers))
	twelve, _ := money.NewRate(12, 1)
	for i, s := range savers {
		if s.DebtAPR <= 0 {
			continue
		}
		yearly, err := money.Percent(s.DebtAPR)
		if err != nil {
			return nil, fmt.Errorf("goalplan: debt rate: %w", err)
		}
		if rates[i], err = yearly.Div(twelve); err != nil {
			return nil, fmt.Errorf("goalplan: debt rate: %w", err)
		}
	}
	return rates, nil
}

// stepBalance applies one month's debt interest (on Target-have) or saving growth (on have).
// ok is false when debt interest overflows int64, meaning the debt cannot be paid off.
func stepBalance(have int64, s Saver, debtRate money.Rate, month int) (next int64, moved, ok bool, err error) {
	if debtRate.Sign() > 0 {
		owed, subErr := money.Sub(s.Target, have)
		if subErr != nil || owed < 0 {
			return have, false, false, nil
		}
		interest, intErr := debtRate.Of(owed, money.RoundHalfAwayFromZero)
		if intErr != nil {
			return have, false, false, nil
		}
		nextHave, subErr := money.Sub(have, interest)
		if subErr != nil {
			return have, false, false, nil
		}
		return nextHave, interest > 0, true, nil
	}
	now, err := grown(have, s.Growth)
	if err != nil {
		return have, false, false, fmt.Errorf("goalplan: month %d: %w", month, err)
	}
	return now, now > have, true, nil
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

func (l *Left) give(wants []int64, month int) ([]int64, error) {
	if l == nil {
		return wants, nil
	}
	if month == 0 {
		return l.Give(l.First, wants)
	}
	return l.Give(l.Amount, wants)
}

// Give shares out what there is in the household's currency. Entry i is what saver i gets of what it
// wants, both in its own currency.
func (l *Left) Give(there int64, wants []int64) ([]int64, error) {
	values := make([]int64, len(wants))
	for i, want := range wants {
		if want == 0 {
			continue
		}
		var err error
		if values[i], err = l.Value(i, want); err != nil {
			return nil, err
		}
	}
	given := Give(there, values)
	gets := slices.Clone(wants)
	for i := range gets {
		if given[i] >= values[i] {
			continue
		}
		part, err := l.Part(i, given[i])
		if err != nil {
			return nil, err
		}
		gets[i] = min(max(part, 0), wants[i])
	}
	return gets, nil
}
