// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/money"
)

// RateChange is what a form asks when somebody gives another rate to a loan with payments: whether the
// old rate was wrong or the rate changed, and since when. The form of an account and the form of a loan
// ask the same.
type RateChange[T any, K ~string] struct {
	// Wrong and Changed are the two answers.
	Wrong, Changed K
	// Asked reports whether the record has another rate than the saved one.
	Asked func(T) bool
	Kind  func(*T) *K
	From  func(*T) *time.Time
	// Today is the day a changed rate starts on until somebody picks another.
	Today time.Time
}

// Fields returns the question and the day. They are hidden until they matter.
func (r RateChange[T, K]) Fields(m *validate.TypedForm[T]) []widgets.FormField[T] {
	hiddenUnless := func(asked func(T) bool) func(*rx.Track, func(string) string) bool {
		return func(t *rx.Track, _ func(string) string) bool { return !asked(m.Value(t)) }
	}
	kind := widgets.Field{Name: "rateKind", Label: kit.Msg("web.rate.question"), Hidden: hiddenUnless(r.Asked)}
	from := widgets.Field{Name: "rateFrom", Label: kit.Msg("web.rate.from"), Help: kit.Msg("web.rate.from.help"),
		Hidden: hiddenUnless(func(record T) bool { return r.Asked(record) && *r.Kind(&record) == r.Changed })}
	return []widgets.FormField[T]{
		ChoiceInput(m, kind,
			func(record T) string { return string(*r.Kind(&record)) },
			func(record *T, answer string) {
				*r.Kind(record) = K(answer)
				if day := r.From(record); K(answer) == r.Changed && day.IsZero() {
					*day = r.Today
				}
			},
			[]kit.Option{
				{Value: string(r.Wrong), Label: kit.Msg("web.rate.wrong")},
				{Value: string(r.Changed), Label: kit.Msg("web.rate.changed")},
			}),
		DayInput(m, from,
			func(record T) time.Time { return *r.From(&record) },
			func(record *T, day time.Time) { *r.From(record) = day }),
	}
}

// RateEffect says what another rate does to the booked months of a loan. more is how much more is owed
// then, and below zero when less is owed.
func RateEffect(months int, more money.Money) []Sentence {
	switch {
	case months == 0:
		return []Sentence{Say("web.rate.effect.none")}
	case more.IsPositive():
		return []Sentence{SayCount("web.rate.effect.more", months, Word("amount", FullAmount(more)))}
	case more.IsNegative():
		return []Sentence{SayCount("web.rate.effect.less", months, Word("amount", FullAmount(more.Neg())))}
	default:
		return []Sentence{SayCount("web.rate.effect.same", months)}
	}
}

// NextRate says which rate is saved already for a later day.
func NextRate(ctx context.Context, rate money.Rate, from, today time.Time) kit.Text {
	return kit.Msg("web.rate.next", i18n.Str("day", Day(ctx, from, today)), i18n.Str("rate", RateText(rate)))
}
