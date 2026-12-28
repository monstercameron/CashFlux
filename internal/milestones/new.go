// SPDX-License-Identifier: MIT

package milestones

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// IsNew reports whether a win is about something that is reached for the first time. seen are the keys of the wins
// somebody has seen, as Renew returns them. A step is new only when neither it nor a higher one was seen for the same
// thing: falling back to a lower step is no win.
func IsNew(win Milestone, seen []string, rates currency.Rates) bool {
	switch {
	case slices.Contains(seen, win.Key):
		return false
	case win.Kind == KindNetWorth:
		return isNewWorth(win.Value, seen, rates)
	case win.Kind == KindNoSpendStreak:
		return isNewStretch(win, seen)
	}
	return true
}

// isNewWorth compares a step of net worth with those that were seen, also in another main currency. The first step
// after a change of the main currency is none: nothing was reached by it.
func isNewWorth(rung int64, seen []string, rates currency.Rates) bool {
	here, elsewhere := false, false
	for _, key := range seen {
		code, step, ok := stepOf(key, netWorthKey)
		if !ok {
			continue
		}
		if code == rates.Base {
			here = true
		} else {
			elsewhere = true
			value, err := rates.Convert(money.New(step, code), rates.Base)
			if err != nil {
				continue // Without a rate nobody can compare.
			}
			step = value.Amount
		}
		if step >= rung {
			return false
		}
	}
	return here || !elsewhere
}

// isNewStretch compares a streak with those that were seen. Two that share a day are the same one: an entry for an
// earlier day, or one that is deleted, moves the first day of a streak.
func isNewStretch(win Milestone, seen []string) bool {
	from, rung, ok := stretchOf(win.Key)
	if !ok {
		return true
	}
	end := from.AddDate(0, 0, int(win.Value))
	return !slices.ContainsFunc(seen, func(key string) bool {
		since, step, ok := stretchOf(key)
		return ok && step >= rung && since.Before(end) && since.AddDate(0, 0, int(step)).After(from)
	})
}

func stretchOf(key string) (since time.Time, step int64, ok bool) {
	day, step, ok := stepOf(key, stretchKey)
	if !ok {
		return since, 0, false
	}
	since, err := time.Parse(time.DateOnly, day)
	return since, step, err == nil
}

// stepOf takes a key with a step apart: what it is about, and the step.
func stepOf(key, kind string) (about string, step int64, ok bool) {
	rest, ok := strings.CutPrefix(key, kind)
	if !ok {
		return "", 0, false
	}
	about, last, _ := strings.Cut(rest, ":")
	step, err := strconv.ParseInt(last, 10, 64)
	return about, step, err == nil
}
