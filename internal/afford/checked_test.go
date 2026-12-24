// SPDX-License-Identifier: MIT

package afford

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAnAnswerThatDoesNotFitIsRefused(t *testing.T) {
	for name, q := range map[string]Question{
		"usual months": {Price: 1, Usual: math.MaxInt64, Months: 2},
		"sum":          {Price: 1, Now: math.MaxInt64, Usual: 1, Months: 1},
		"kept":         {Price: 1, Now: math.MinInt64, Keep: 1},
		"left":         {Price: math.MaxInt64, Now: -2},
		"goals":        {Price: 1, Goals: []Goal{{Each: math.MaxInt64, Left: math.MaxInt64}, {Each: 1, Left: 1}}, Months: 1},
	} {
		if _, err := Ask(q); !errors.Is(err, money.ErrOverflow) {
			t.Errorf("%s: %v", name, err)
		}
		if r := CanAfford(q.Price, q.Now, q.Usual, q.Months, q.Keep); name != "goals" && (r.Affordable || r.MonthsNeeded != Never) {
			t.Errorf("%s: %+v without an error", name, r)
		}
	}
}

func TestWhatCannotBeAskedIsRefused(t *testing.T) {
	for name, q := range map[string]Question{
		"price":     {Price: -1},
		"reserve":   {Keep: -1},
		"month":     {Months: -1},
		"too far":   {Months: MaxMonths + 1},
		"goal":      {Goals: []Goal{{Each: -1}}},
		"goal left": {Goals: []Goal{{Left: -1}}},
	} {
		if _, err := Ask(q); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMoreThanAHundredYearsIsNever(t *testing.T) {
	if a, err := Ask(Question{Price: MaxMonths, Usual: 1}); err != nil || a.First != MaxMonths {
		t.Errorf("a hundred years: %+v, %v", a, err)
	}
	if a, err := Ask(Question{Price: MaxMonths + 1, Usual: 1}); err != nil || a.First != Never {
		t.Errorf("a month later: %+v, %v", a, err)
	}
}
