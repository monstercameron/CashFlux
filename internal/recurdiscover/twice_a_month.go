// SPDX-License-Identifier: MIT

package recurdiscover

import (
	"iter"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

const (
	// mostOff is the most that one payment counts against a rhythm, in days. A payment that is a week
	// off is no worse a sign than one that is three days off: it does not fit.
	mostOff = 3
	// shiftedBy is how many days a payment that is due on a weekend is made before or after it.
	shiftedBy = 2
	// unusualDays is what two days that nobody is usually paid on have to be better by, in days. There
	// are hundreds of pairs, and one of them comes close to almost any payments.
	unusualDays = 2
	// closest and widest are how far the two days of a month may be apart.
	closest, widest = 10, 20
)

// aroundTwoWeeks tells every two weeks from twice a month for payments that are about two weeks apart.
// Each rhythm counts how many days the payments are off from it, and the one with fewer wins. Payments
// that fit both exactly, such as the 1st and the 15th of a February and a March, do not say yet which
// it is, and nobody is told a rhythm: the next payment or the one after it decides.
func aroundTwoWeeks(ds []time.Time) (Cadence, domain.MonthDays) {
	weeks := offEveryTwoWeeks(ds)
	days, off, usual := bestMonthDays(ds)
	switch {
	case off == 0 && weeks == 0 && usual:
		return CadenceUnknown, domain.MonthDays{}
	case weeks == 0:
		return CadenceBiweekly, domain.MonthDays{}
	case off == 0:
		return CadenceSemimonthly, days
	case !usual:
		off += unusualDays
	}
	if weeks <= off {
		return CadenceBiweekly, domain.MonthDays{}
	}
	return CadenceSemimonthly, days
}

// offEveryTwoWeeks adds up how far the payments are from a day every two weeks, for the day of the
// fortnight that fits them best.
func offEveryTwoWeeks(ds []time.Time) int {
	best := mostOff * len(ds)
	for start := range 14 {
		sum := 0
		for _, day := range ds {
			late := (daysBetween(ds[0], day) - start + 14) % 14
			sum += min(late, 14-late, mostOff)
		}
		best = min(best, sum)
	}
	return best
}

// bestMonthDays returns the two days of the month that the payments are closest to, how many days they
// are off in all, and whether people are usually paid on those days. Of days that fit equally well, usual
// ones come first, then those that need the fewest weekends to explain them, then the later ones: a
// payment on the 28th of February says as much for the 31st.
func bestMonthDays(ds []time.Time) (best domain.MonthDays, off int, usual bool) {
	table := make([][domain.LastDayOfMonth + 1]fit, len(ds))
	for i, day := range ds {
		table[i] = fits(day)
	}
	var least fit
	for first := 1; first <= domain.LastDayOfMonth-closest; first++ {
		for second := first + closest; second <= min(first+widest, domain.LastDayOfMonth); second++ {
			var sum fit
			for i := range table {
				sum = sum.plus(table[i][first].closer(table[i][second]))
			}
			known := first == 1 && second == 15 || first == 15 && second == domain.LastDayOfMonth
			if best == (domain.MonthDays{}) || sum.off < least.off ||
				sum.off == least.off && (known && !usual || known == usual && sum.shifted <= least.shifted) {
				best, least, usual = domain.MonthDays{first, second}, sum, known
			}
		}
	}
	best, _ = domain.MonthDaysOf(best[0], best[1])
	return best, least.off, usual
}

// fit is how well payments go with a day: how many days they are off, and how many days a weekend moved them.
type fit struct{ off, shifted int }

func (f fit) plus(other fit) fit { return fit{f.off + other.off, f.shifted + other.shifted} }

func (f fit) closer(other fit) fit {
	if other.off < f.off || other.off == f.off && other.shifted < f.shifted {
		return other
	}
	return f
}

// fits compares a payment with each day of the month, in the month of the payment and in the ones next to
// it: what is due on the 1st can be paid on the 30th. A payment on a weekday next to a weekend is on
// time for a day on that weekend.
func fits(paid time.Time) (out [domain.LastDayOfMonth + 1]fit) {
	paid = dayOf(paid)
	weekend := func(day time.Weekday) bool { return day == time.Saturday || day == time.Sunday }
	lengths := [3]int{daysIn(paid, -1), daysIn(paid, 0), daysIn(paid, 1)}
	for day := 1; day < len(out); day++ {
		out[day] = fit{off: mostOff}
		for i, starts := range [3]int{-lengths[0], 0, lengths[1]} {
			after := starts + min(day, lengths[i]) - paid.Day()
			away := max(after, -after)
			due := time.Weekday(((int(paid.Weekday())+after)%7 + 7) % 7)
			found := fit{off: min(away, mostOff)}
			if away <= shiftedBy && weekend(due) && !weekend(paid.Weekday()) {
				found = fit{shifted: away}
			}
			out[day] = out[day].closer(found)
		}
	}
	return out
}

// onOneDay reports whether one day of the month explains every payment, the weekends considered. It stops
// at the first payment that leaves no day: most groups of payments are no bill, and some are long.
func onOneDay(payments iter.Seq[time.Time]) bool {
	var no [domain.LastDayOfMonth + 1]bool
	for day := range payments {
		for i, found := range fits(day) {
			no[i] = no[i] || found.off > 0
		}
		if !slices.Contains(no[1:], false) {
			return false
		}
	}
	return true
}

func daysIn(day time.Time, months int) int {
	return time.Date(day.Year(), day.Month()+time.Month(months)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
