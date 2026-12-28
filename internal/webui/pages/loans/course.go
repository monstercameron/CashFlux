// SPDX-License-Identifier: MIT

package loans

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// course is the picture of one loan: what is left of it until it is gone, with the extra amount to
// try above it. Without an extra amount there is one line, and with one a dotted line shows how it
// goes as things stand.
func (v *view) course(ctx context.Context, page rx.Getter[loans.Page], loan rx.Getter[loans.Loan]) h.Node {
	place := rx.New(0.0)
	rx.WatchSync(ctx, func(t *rx.Track) { place.Set(float64(loan(t).Place)) })
	shown := func(t *rx.Track) loans.Stop { return stopAt(loan(t), int(place.Get(t))) }
	line := func(t *rx.Track) []loans.DayAmount { return shown(t).Balances }
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID:      "course",
		Title:   kit.Fn(func(t *rx.Track) string { return message(ctx, loan(t), shown(t)) }),
		Control: func(ctx context.Context) h.Node { return v.more(ctx, page, loan, place, shown) },
		Picture: design.BandsPicture(design.BandsOpts{
			Today: func(t *rx.Track) time.Time { return page(t).Today }, LineName: kit.Msg("web.loans.course.left"), OtherName: kit.Msg("web.loans.course.now"),
			Line: func(t *rx.Track) []design.DayAmount { return drawn(line(t)) },
			Other: func(t *rx.Track) []design.DayAmount {
				if shown(t).Extra.IsZero() {
					return nil
				}
				return drawn(loan(t).Balances)
			},
			Bands: func(t *rx.Track) []design.TimeBand {
				band := design.TimeBand{ID: "left", Name: loan(t).Name, Ink: design.OwedInk}
				for _, at := range line(t) {
					band.Amounts = append(band.Amounts, at.Amount)
				}
				return []design.TimeBand{band}
			},
			Marks: func(t *rx.Track) []design.LineMark {
				at := line(t)
				if len(at) == 0 {
					return nil
				}
				last := at[len(at)-1].Day
				return []design.LineMark{{Day: last, Text: i18n.T(ctx, "web.loans.course.done", i18n.Str("month", design.Month(last))), Tone: design.Good}}
			},
		}),
		Note:    func(t *rx.Track) []design.Sentence { return nextPayment(ctx, page(t), loan(t)) },
		Empty:   &widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: kit.Msg("web.loans.course.none"), Text: kit.Msg("web.loans.course.none.text")},
		IsEmpty: func(t *rx.Track) bool { return len(line(t)) == 0 },
	})
}

func drawn(days []loans.DayAmount) []design.DayAmount {
	out := make([]design.DayAmount, len(days))
	for i, day := range days {
		out[i] = design.DayAmount(day)
	}
	return out
}

// message is what the picture is about: the part of the next payment that is interest, which is why
// the balance falls as slowly as it does, or that it never falls to zero.
func message(ctx context.Context, l loans.Loan, stop loans.Stop) string {
	if l.State == loans.NeverEnds {
		if stop.Effect == loans.EndsNow {
			return i18n.T(ctx, "web.loans.course.rescued", i18n.Str("payment", design.AmountText(stop.Pays)), i18n.Str("month", design.Month(stop.Ends)))
		}
		return i18n.T(ctx, "web.loans.course.never", i18n.Str("payment", design.AmountText(paid(l, stop))))
	}
	next := l.Next
	switch {
	case next == nil:
		return i18n.T(ctx, "web.loans.course.left")
	case next.Interest.IsNegative(), next.Interest.IsZero() && next.Includes.IsPositive(), next.Interest.Amount > next.Payment.Amount:
		return i18n.T(ctx, "web.loans.course.left")
	case next.Interest.IsZero():
		return i18n.T(ctx, "web.loans.course.free")
	}
	return i18n.T(ctx, "web.loans.course.interest", i18n.Str("interest", design.AmountText(next.Interest)))
}

// paid is what is paid each month with an extra amount, or as things stand.
func paid(l loans.Loan, stop loans.Stop) money.Money {
	if stop.Extra.IsZero() {
		return l.Payment
	}
	return stop.Pays
}

// nextPayment says what the next payment does as things stand. One that lowers nothing is what the
// answer is about.
func nextPayment(ctx context.Context, p loans.Page, l loans.Loan) []design.Sentence {
	next := l.Next
	if next == nil || l.State != loans.Ends {
		return nil
	}
	payment := design.Word("payment", design.AmountText(next.ToPay()))
	day := design.Word("day", design.Day(ctx, next.Day, p.Today))
	passed := ""
	if next.Day.Before(p.Today) {
		passed = ".passed"
	}
	if !next.Principal.IsPositive() {
		return []design.Sentence{design.Say("web.loans.course.next.none"+passed, payment, day)}
	}
	return []design.Sentence{design.Say("web.loans.course.next"+passed, payment, day, design.Word("principal", design.AmountText(next.Principal)))}
}
