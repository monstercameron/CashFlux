// SPDX-License-Identifier: MIT

package recurdiscover

import (
	"slices"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// rhythm is the outcome of the cadence-detection stage for one cluster: the
// detected cadence, a 0..1 fit score (how tightly the gaps hug the cadence), and
// the inferred anchor day + posting window.
type rhythm struct {
	cadence   Cadence
	monthDays domain.MonthDays // for CadenceSemimonthly
	fit       float64
	anchorDay int
	spread    int
	postsBy   int
}

// minRhythmFit is the fit below which a cluster has no usable rhythm and yields
// no candidate.
const minRhythmFit = 0.30

// detectRhythm infers a cluster's cadence from its occurrence dates. It classifies
// by the median inter-arrival gap, disambiguating the two look-alike pairs by
// the days themselves — biweekly vs semi-monthly in aroundTwoWeeks, and
// every-4-weeks (28-day gap, day-of-month drifts earlier) vs monthly (day-of-month
// stable) — then scores the fit and derives the anchor + posting window.
func detectRhythm(dates []time.Time) rhythm {
	if len(dates) < 2 {
		return rhythm{cadence: CadenceUnknown}
	}
	ds := dates
	if !slices.IsSortedFunc(ds, time.Time.Compare) {
		ds = append([]time.Time(nil), dates...)
		sort.Slice(ds, func(i, j int) bool { return ds[i].Before(ds[j]) })
	}

	gaps := make([]int, 0, len(ds)-1)
	for before, i := dayOf(ds[0]), 1; i < len(ds); i++ {
		day := dayOf(ds[i])
		gaps = append(gaps, int(day.Sub(before).Hours())/24)
		before = day
	}
	med := medianInt(gaps)
	mad := madInt(gaps, med)

	var cad Cadence
	var monthDays domain.MonthDays
	switch {
	case med < 10:
		cad = CadenceWeekly
	case med < 20:
		if cad, monthDays = aroundTwoWeeks(ds); cad == CadenceUnknown {
			return rhythm{cadence: CadenceUnknown}
		}
	case med < 45:
		cad = disambiguateMonthlyFourWeekly(ds, med, mad)
	case med < 135:
		cad = CadenceQuarterly
	case med < 270:
		cad = CadenceSemiannual
	default:
		cad = CadenceAnnual
	}

	fit := gapFit(cad, float64(med), float64(mad))
	if cad == CadenceSemimonthly {
		first, _ := monthDays.Days()
		return rhythm{cadence: cad, monthDays: monthDays, fit: fit, anchorDay: first, postsBy: first}
	}
	anchor, spread, postsBy := anchorWindow(cad, ds)
	return rhythm{cadence: cad, fit: fit, anchorDay: anchor, spread: spread, postsBy: postsBy}
}

// disambiguateMonthlyFourWeekly decides between a day-of-month-stable monthly
// rhythm and a 28-day every-4-weeks rhythm whose day-of-month drifts earlier each
// cycle. A tightly clustered day-of-month reads as monthly, also around the end of a
// month, and so does a day that only weekends move; otherwise a median gap at or
// under 29 days reads as every-4-weeks, and so do gaps that are all exactly four weeks.
func disambiguateMonthlyFourWeekly(ds []time.Time, med, mad int) Cadence {
	doms := domsOf(ds)
	around := acrossMonthEnd(doms)
	fourWeeks := med == 28 && mad == 0 && slices.Max(doms)-slices.Min(doms) > 3
	if !fourWeeks && (around[len(around)-1]-around[0] <= 3 || onOneDay(slices.Values(ds))) {
		return CadenceMonthly
	}
	if med <= 29 {
		return CadenceEvery4Weeks
	}
	return CadenceMonthly
}

// gapFit scores how tightly the observed gaps match the cadence's nominal gap: it
// penalizes both the median's deviation from nominal and the gap jitter (MAD),
// each normalized by the nominal gap. Result is clamped to [0,1].
func gapFit(c Cadence, med, mad float64) float64 {
	nominal := c.nominalGap()
	if nominal <= 0 {
		return 0
	}
	err := absFloat(med-nominal) / nominal
	jitter := mad / nominal
	return clamp01(1 - err - jitter)
}

func absFloat(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// anchorWindow infers the anchor day and posting window for a cadence. The
// monthly family (monthly, quarterly, semiannual, annual) anchors on a
// day-of-month on which a payment was made; the weekly family (weekly, biweekly, every-4-weeks) anchors on
// an ISO weekday. The spread is how many days later than the anchor the latest
// occurrences drift (processing lag / weekend shift), and PostsBy = anchor +
// spread.
func anchorWindow(c Cadence, ds []time.Time) (anchor, spread, postsBy int) {
	switch c {
	case CadenceWeekly, CadenceBiweekly, CadenceEvery4Weeks:
		wds := make([]int, len(ds))
		for i, t := range ds {
			wds[i] = int(dayOf(t).Weekday()) // 0=Sun..6=Sat
		}
		anchor = mostCommonInt(wds)
		spread = 0
		for _, w := range wds {
			if diff := w - anchor; diff > spread {
				spread = diff
			}
		}
		postsBy = anchor + spread
		// Present weekday as ISO 1..7 (Mon..Sun) for the UI.
		anchor = isoWeekday(anchor)
		postsBy = isoWeekday(postsBy % 7)
		return anchor, spread, postsBy
	default:
		doms := domsOf(ds)
		if !slices.ContainsFunc(ds, func(day time.Time) bool { return day.Day() != daysIn(day, 0) }) {
			// Always the last day of the month, however long it is.
			last := slices.Max(doms)
			return last, 0, last
		}
		around := acrossMonthEnd(doms)
		anchor = around[(len(around)-1)/2]
		spread = around[len(around)-1] - anchor
		return onMonth(anchor), spread, onMonth(anchor + spread)
	}
}

// acrossMonthEnd sorts days of the month so that those on both sides of a month's end stay together:
// the 30th comes before the 1st, which counts as the 32nd. The month is a circle, and it is cut where
// it has the longest stretch without a payment.
func acrossMonthEnd(doms []int) []int {
	out := slices.Clone(doms)
	slices.Sort(out)
	longest, cut := out[0]+domain.LastDayOfMonth-out[len(out)-1], 0
	for i := 1; i < len(out); i++ {
		if gap := out[i] - out[i-1]; gap > longest {
			longest, cut = gap, i
		}
	}
	for i := range cut {
		out[i] += domain.LastDayOfMonth
	}
	slices.Sort(out)
	return out
}

// onMonth is the day of the month of a number from acrossMonthEnd.
func onMonth(day int) int { return (day-1)%domain.LastDayOfMonth + 1 }

// domsOf extracts the day-of-month of each date.
func domsOf(ds []time.Time) []int {
	out := make([]int, len(ds))
	for i, t := range ds {
		out[i] = t.Day()
	}
	return out
}

// mostCommonInt returns the most frequent value, breaking ties by the smallest
// value for determinism.
func mostCommonInt(xs []int) int {
	counts := map[int]int{}
	for _, x := range xs {
		counts[x]++
	}
	best, bestN := 0, -1
	for v, n := range counts {
		if n > bestN || (n == bestN && v < best) {
			best, bestN = v, n
		}
	}
	return best
}

// isoWeekday converts a Go weekday (0=Sun..6=Sat) to ISO (1=Mon..7=Sun).
func isoWeekday(goWeekday int) int {
	if goWeekday == 0 {
		return 7
	}
	return goWeekday
}
