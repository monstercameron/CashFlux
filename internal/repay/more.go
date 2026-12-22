// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// mostStops is how many amounts there are to choose from.
const mostStops = 12

// Stops returns round amounts to try, from nothing up to about most, in minor units of a currency with
// that many decimals. The amounts in with are among them. There are at most 12.
func Stops(most int64, decimals int, with ...int64) []int64 {
	unit := int64(1)
	for range decimals {
		unit *= 10
	}
	with = slices.DeleteFunc(slices.Clone(with), func(v int64) bool { return v <= 0 })
	slices.Sort(with)
	with = slices.Compact(with)
	room := int64(max(1, mostStops-1-len(with)))
	step := unit
	for round := int64(1); most/step > room; {
		// 1, 2, 5, 10, 20, 50, …
		switch round {
		case 1, 5:
			step, round = step*2, round*2
		default:
			step, round = step/2*5, 5
		}
		if round == 10 {
			round = 1
		}
	}
	out := []int64{0}
	for i := int64(1); i <= most/step; i++ {
		out = append(out, i*step)
	}
	out = append(out, with...)
	slices.Sort(out)
	return slices.Compact(out)
}

// Span is a length of time in whole years and months.
type Span struct{ Years, Months int }

// SpanOf turns a number of months into a span. A negative one counts as its size.
func SpanOf(months int) Span {
	if months < 0 {
		months = -months
	}
	return Span{Years: months / 12, Months: months % 12}
}

// Effect says what paying more changes.
type Effect string

// The effects.
const (
	Nothing Effect = ""        // nothing extra is paid
	Sooner  Effect = "sooner"  // it ends in an earlier month
	Cheaper Effect = "cheaper" // it ends in the same month and costs less interest
	Same    Effect = "same"    // it ends in the same month and costs the same
	EndsNow Effect = "endsNow" // it would never end otherwise
	Still   Effect = "still"   // it still never ends
)

// Outcome is how a way of paying ends. A zero Last means never.
type Outcome struct {
	Last     time.Time
	Interest int64
}

// Compare says what changes from one way of paying to another that pays more: how much sooner it ends
// and what it saves in interest. The figures are zero when one of the two never ends.
func Compare(before, after Outcome) (Effect, Span, int64, error) {
	switch {
	case after.Last.IsZero():
		return Still, Span{}, 0, nil
	case before.Last.IsZero():
		return EndsNow, Span{}, 0, nil
	}
	saves, err := money.Sub(before.Interest, after.Interest)
	if err != nil {
		return Nothing, Span{}, 0, err
	}
	months := Months(after.Last, before.Last)
	switch {
	case months > 0:
		return Sooner, SpanOf(months), saves, nil
	case saves > 0:
		return Cheaper, Span{}, saves, nil
	default:
		return Same, Span{}, saves, nil
	}
}

// TwoWeeks is paying half of the monthly payment every two weeks, 26 times a year.
type TwoWeeks struct {
	// Half is what is paid each time, and MoreAYear what that is more than twelve payments.
	Half, MoreAYear int64
	// Extra is MoreAYear for one month.
	Extra int64
}

// EveryTwoWeeks works that out. The Lean model is in formal/lean/CashFlux/Loans.lean.
func EveryTwoWeeks(payment int64) (TwoWeeks, error) {
	out := TwoWeeks{Half: payment/2 + payment%2}
	halves, err := money.Mul(out.Half, 26)
	if err != nil {
		return TwoWeeks{}, err
	}
	twelve, err := money.Mul(payment, 12)
	if err != nil {
		return TwoWeeks{}, err
	}
	out.MoreAYear = halves - twelve
	out.Extra, err = money.MulDiv(out.MoreAYear, 1, 12, money.RoundHalfAwayFromZero)
	return out, err
}
