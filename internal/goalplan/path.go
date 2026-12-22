// SPDX-License-Identifier: MIT

package goalplan

import (
	"fmt"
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
	// Growth is the interest of one month. It is added at the start of every month but the first, as
	// in goalinterest.Project, which formal/lean/CashFlux/SavingGrowth.lean proves.
	Growth money.Rate
}

// pays is what the saver wants in a month, the first of which is zero.
func (s Saver) pays(month int, lacks int64) int64 {
	if month == 0 {
		return min(s.First, lacks)
	}
	return min(s.Monthly, lacks)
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
	open := len(savers)
	for i, s := range savers {
		if s.First < 0 || s.Monthly < 0 || s.Growth.Sign() < 0 {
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
				interest, err := s.Growth.Of(max(have[i], 0), money.RoundHalfAwayFromZero)
				if err == nil {
					have[i], err = money.Add(have[i], interest)
				}
				if err != nil {
					return nil, fmt.Errorf("goalplan: month %d: %w", month, err)
				}
				moves = moves || interest > 0
			}
			lacks, err := money.Sub(s.Target, have[i])
			if err != nil {
				return nil, fmt.Errorf("goalplan: month %d: %w", month, err)
			}
			wants[i] = s.pays(month, max(lacks, 0))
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
