// SPDX-License-Identifier: MIT

package subscriptions

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// payment is one charge, its amount without a sign in the base currency.
type payment struct {
	date   time.Time
	amount int64
}

// series are the charges of one merchant that come at a regular pace, oldest first.
type series struct {
	name    string
	charges []payment
	gaps    []int // the days between them
	cadence Cadence
}

// seriesOf finds the merchants with at least minCount charges whose median spacing matches a cadence.
// They are told apart by name alone (C165): keying on the amount as well split a merchant whose price
// changed (e.g. Netflix $15.49 → $17.99) into two.
func seriesOf(txns []domain.Transaction, rates currency.Rates, minCount int) ([]series, error) {
	byName := map[string]*series{}
	for _, t := range txns {
		if !t.IsExpense() {
			continue
		}
		worth, err := rates.Convert(t.Amount, rates.Base)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(t.Desc)
		key := strings.ToLower(name)
		if byName[key] == nil {
			byName[key] = &series{name: name}
		}
		byName[key].charges = append(byName[key].charges, payment{date: t.Date, amount: worth.Abs().Amount})
	}
	var out []series
	for _, s := range byName {
		if len(s.charges) < minCount {
			continue
		}
		sort.Slice(s.charges, func(i, j int) bool { return s.charges[i].date.Before(s.charges[j].date) })
		s.gaps = make([]int, 0, len(s.charges)-1)
		for i := 1; i < len(s.charges); i++ {
			s.gaps = append(s.gaps, int(s.charges[i].date.Sub(s.charges[i-1].date).Hours()/24+0.5))
		}
		var regular bool
		if s.cadence, regular = classify(median(s.gaps)); regular {
			out = append(out, *s)
		}
	}
	return out, nil
}

// amountSpread is how far a charge is from the median one at most, in percent of that.
func (s series) amountSpread() int {
	amounts := make([]int64, len(s.charges))
	for i, c := range s.charges {
		amounts[i] = c.amount
	}
	middle, most := median(amounts), 0
	if middle <= 0 {
		return 0
	}
	for _, amount := range amounts {
		most = max(most, int(apart(amount, middle)*100/middle))
	}
	return most
}

// gapSpread is how many days a gap is from the median one at most.
func (s series) gapSpread() int {
	middle, most := median(s.gaps), 0
	for _, gap := range s.gaps {
		most = max(most, apart(gap, middle))
	}
	return most
}

func apart[N int | int64](a, b N) N { return max(a, b) - min(a, b) }

// classify maps a median gap (in days) to a cadence, within tolerance bands. It
// reports ok=false when the spacing doesn't look like a regular subscription.
func classify(days int) (Cadence, bool) {
	switch {
	case days >= 6 && days <= 8:
		return CadenceWeekly, true
	case days >= 26 && days <= 33:
		return CadenceMonthly, true
	case days >= 350 && days <= 380:
		return CadenceYearly, true
	default:
		return "", false
	}
}

// median returns the median of xs, 0 for an empty slice. For an even count it averages the two middle
// values (truncating).
func median[N int | int64](xs []N) N {
	n := len(xs)
	if n == 0 {
		return 0
	}
	sorted := slices.Sorted(slices.Values(xs))
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}
