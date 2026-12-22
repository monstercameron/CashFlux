// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// cash is the picture of the page: the household's cash from today on, as a line that falls with
// every bill on its day. Choosing a day opens what is due on it.
func (p *page) cash(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return s(t).Opening.Case != recurring.CaseNoCash }, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID:          "cash",
			Title:       kit.Fn(func(t *rx.Track) string { return cashTitle(ctx, s(t)) }),
			Pointed:     p.pointed,
			Note:        func(t *rx.Track) []design.Sentence { return cashNotes(ctx, s(t)) },
			ChooseLabel: kit.Msg("web.recurring.cash.open"),
			Choose:      p.openDay,
			CanChoose:   func(id string) bool { return len(p.data.Peek().fallsOn(id)) > 0 },
			IsEmpty:     func(t *rx.Track) bool { return len(s(t).known()) == 0 },
			Empty: &widgets.EmptyOpts{
				Title: kit.Msg("web.recurring.cash.unknown"), Text: kit.Msg("web.recurring.cash.unknownText"), HeadingLevel: 3, Compact: true,
				Actions: []widgets.Action{{ID: "rates", Label: kit.Msg("web.recurring.cash.rates"), Variant: kit.Outline, Href: "/settings?view=currencies"}},
			},
			Picture: design.LinePicture(design.LineOpts{
				Line:  func(t *rx.Track) []design.DayAmount { return amounts(s(t).known()) },
				Start: func(t *rx.Track) money.Money { return s(t).before() },
				Keep:  func(t *rx.Track) money.Money { return s(t).Opening.Keep },
				Mark:  func(t *rx.Track) *design.LineMark { return lowest(ctx, s(t)) },
				Drops: func(t *rx.Track) []design.LineDrop { return s(t).drops() },
				Today: s(rx.Untracked()).Today,
			}),
		})
	})
}

func amounts(days []recurring.Balance) []design.DayAmount {
	out := make([]design.DayAmount, len(days))
	for i, day := range days {
		out[i] = design.DayAmount(day)
	}
	return out
}

// cashTitle says what to see in the picture.
func cashTitle(ctx context.Context, s sheet) string {
	o := s.Opening
	say := func(key string, day time.Time, bill string) string {
		if bill != "" {
			key += ".after"
		}
		return i18n.T(ctx, key, i18n.Str("on", onDay(ctx, day, s.Today)), i18n.Str("bill", bill), i18n.Str("amount", design.AmountText(o.Low.Amount)), i18n.Str("until", design.Day(ctx, o.Until, s.Today)))
	}
	switch {
	case o.Case == recurring.CaseNothingDue:
		return say("web.recurring.cash.still", o.Until, "")
	case o.Case == recurring.CaseRunsOut:
		return say("web.recurring.cash.below", o.Short.Day, o.ShortAfter)
	case o.Low.Day.Equal(s.Today):
		return say("web.recurring.cash.today", o.Low.Day, "")
	}
	return say("web.recurring.cash.least", o.Low.Day, o.LowAfter)
}

// stop is the first payment without an exchange rate. From its day on nobody knows the balance.
func (s sheet) stop() *recurring.Due {
	if i := slices.IndexFunc(s.Forecast.Events, func(due recurring.Due) bool { return due.Value == nil }); i >= 0 {
		return &s.Forecast.Events[i]
	}
	return nil
}

// known are the days whose balance counts everything.
func (s sheet) known() []recurring.Balance {
	days := s.Forecast.Days
	if stop := s.stop(); stop != nil {
		if i := slices.IndexFunc(days, func(day recurring.Balance) bool { return !day.Day.Before(stop.Day) }); i >= 0 {
			return days[:i]
		}
	}
	return days
}

// cashNotes say what the line counts, and why it is shorter than the time the answer is about.
func cashNotes(ctx context.Context, s sheet) []design.Sentence {
	var out []design.Sentence
	if stop := s.stop(); stop != nil && len(s.known()) > 0 {
		out = append(out, design.Say("web.recurring.cash.ends", design.Word("on", onDay(ctx, stop.Day, s.Today)), design.Word("bill", stop.Name), design.Word("currency", stop.Amount.Currency)))
	}
	if s.look.filtered() {
		out = append(out, design.Say("web.recurring.cash.whole"))
	}
	return out
}

// before is the height at which the line starts. With an overdrawn account that is not one figure of
// the kernel, so the line starts at the end of today.
func (s sheet) before() money.Money {
	if days := s.known(); len(days) > 0 && !s.Forecast.Overdrawn.Amount.IsZero() {
		return days[0].Amount
	}
	return s.Forecast.Start.Amount
}

// lowest marks the day the title is about.
func lowest(ctx context.Context, s sheet) *design.LineMark {
	o := s.Opening
	out := design.LineMark{Day: o.Low.Day, Text: i18n.T(ctx, "web.recurring.fact.left", i18n.Str("amount", design.AmountText(o.Low.Amount)))}
	switch o.Case {
	case recurring.CaseNothingDue:
		return nil
	case recurring.CaseRunsOut:
		out = design.LineMark{Day: o.Short.Day, Tone: design.Bad, Text: i18n.T(ctx, "web.recurring.cash.short", i18n.Str("amount", design.AmountText(o.Short.Amount)))}
	case recurring.CaseUnderKeep, recurring.CaseTight:
		out.Tone = design.Watch
	}
	if !slices.ContainsFunc(s.known(), func(day recurring.Balance) bool { return day.Day.Equal(out.Day) }) {
		return nil
	}
	return &out
}

// paidOn is the day a payment moves the line: what is late counts today.
func (s sheet) paidOn(due recurring.Due) time.Time {
	if due.State == recurring.Overdue {
		return s.Today
	}
	return due.Day
}

// drops are the payments that make the line fall.
func (s sheet) drops() []design.LineDrop {
	var out []design.LineDrop
	for _, due := range s.Forecast.Events {
		if due.Value == nil || isIncome(due) {
			continue
		}
		if amount, err := due.Value.AbsChecked(); err == nil {
			out = append(out, design.LineDrop{Day: s.paidOn(due), Name: due.Name, Amount: amount})
		}
	}
	return out
}
