// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// cash draws what needs somebody now above the picture of the cash and its sum, in the same
// order at every width. On a wide screen they stand side by side; on a phone Beside stacks them.
func (p *home) cash(ctx context.Context, stage *design.Stage) h.Node {
	picture := func(ctx context.Context) h.Node { return stage.Wrap(ctx, 1, 320, p.cashPicture) }
	return h.Fragment(
		p.needsNow(ctx),
		h.If(design.Field(p.data, func(s sheet) bool { return s.Cash != nil }), func(ctx context.Context) h.Node {
			return design.Beside(ctx, picture, func(ctx context.Context) h.Node {
				lines := 11 + 2*len(sumRows(ctx, p.data.Peek())) // its title, its sum and its rows
				return design.BelowOnPhone(ctx, lines, p.sum)
			})
		}),
	)
}

func (p *home) cashPicture(ctx context.Context) h.Node {
	// The line follows the figures, but which day is today stands on the paper.
	return h.Key(design.Field(p.data, func(s sheet) string { return s.Today.Format(isoDay) }), func(_ context.Context, _ string) h.Node {
		get := design.Field(p.data, func(s sheet) sheet { return s })
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID:          "cash",
			Title:       kit.Fn(design.Field(p.data, func(s sheet) string { return cashTitle(ctx, s) })),
			Note:        design.Field(p.data, func(s sheet) []design.Sentence { return cashNotes(ctx, s) }),
			Picture:     design.LinePicture(cashLine(ctx, get)),
			ChooseLabel: kit.Msg("web.dashboard.cash.open"),
			CanChoose:   func(id string) bool { return !p.data.Peek().paidOn(id).IsZero() },
			Choose: func(id string) {
				s := p.data.Peek()
				p.rc.Navigate(s.address("/recurring?view=calendar&day=", s.paidOn(id).Format(isoDay)))
			},
		})
	})
}

// cashLine is the picture of the cash. The first view of a new person draws the example with it.
func cashLine(ctx context.Context, get rx.Getter[sheet]) design.LineOpts {
	line := func(t *rx.Track) dashboard.CashLine {
		if cash := get(t).Cash; cash != nil {
			return *cash
		}
		return dashboard.CashLine{}
	}
	past := rx.NewMemoEqual(ctx, slices.Equal[[]design.DayAmount], func(t *rx.Track) []design.DayAmount { return dayAmounts(line(t).Past) }).Get
	days := rx.NewMemoEqual(ctx, slices.Equal[[]design.DayAmount], func(t *rx.Track) []design.DayAmount { return dayAmounts(line(t).Days) }).Get
	mark := rx.NewMemo(ctx, func(t *rx.Track) *design.LineMark { return cashMark(ctx, get(t)) }).Get
	drops := rx.NewMemoEqual(ctx, slices.Equal[[]design.LineDrop], func(t *rx.Track) []design.LineDrop { return cashDrops(ctx, line(t).Moves) }).Get
	return design.LineOpts{
		Past:  past,
		Line:  days,
		Start: func(t *rx.Track) money.Money { return line(t).Start.Amount },
		Keep:  func(t *rx.Track) money.Money { return line(t).Keep },
		Mark:  mark,
		Drops: drops,
		Today: func(t *rx.Track) time.Time { return get(t).Today },
	}
}

func dayAmounts(days []dashboard.CashDay) []design.DayAmount {
	out := make([]design.DayAmount, len(days))
	for i, day := range days {
		out[i] = design.DayAmount(day)
	}
	return out
}

// paidOn returns the day a part of the picture stands for when a bill is due on it, else zero. What
// is late is taken off today, but was due on another day.
func (s sheet) paidOn(part string) time.Time {
	if s.Cash == nil {
		return time.Time{}
	}
	i := slices.IndexFunc(s.Cash.Moves, func(m dashboard.CashMove) bool { return !m.Late && m.Day.Format("20060102") == part })
	if i < 0 {
		return time.Time{}
	}
	return s.Cash.Moves[i].Day
}

// cashTitle is what the picture shows, in words: that the money runs out, that less is left than
// people want to keep, or what the last bill leaves.
func cashTitle(ctx context.Context, s sheet) string {
	cash := s.Cash
	if cash == nil || len(cash.Days) == 0 {
		return ""
	}
	last := cash.Days[len(cash.Days)-1]
	words := func(key string, day string, amount money.Money) string {
		return i18n.T(ctx, key, i18n.Str("day", day), i18n.Str("amount", design.AmountText(amount)))
	}
	if day := firstBelow(cash.Days, money.Zero(cash.Keep.Currency)); day != nil {
		return words("web.dashboard.cash.out", design.Day(ctx, day.Day, s.Today), day.Amount)
	}
	if day := firstBelow(cash.Days, cash.Keep); day != nil {
		return words("web.dashboard.cash.low", design.Day(ctx, day.Day, s.Today), cash.Keep)
	}
	if len(cash.Moves) == 0 {
		return words("web.dashboard.cash.none", lastDay(ctx, last.Day, s.Today), last.Amount)
	}
	return words("web.dashboard.cash.fine", lastDay(ctx, last.Day, s.Today), last.Amount)
}

// firstBelow returns the first day that ends with less than an amount, nil when none does.
func firstBelow(days []dashboard.CashDay, least money.Money) *dashboard.CashDay {
	i := slices.IndexFunc(days, func(day dashboard.CashDay) bool { order, err := day.Amount.Cmp(least); return err == nil && order < 0 })
	if i < 0 {
		return nil
	}
	return &days[i]
}

// cashMark is the lowest day from today on. A line without bills has none.
func cashMark(ctx context.Context, s sheet) *design.LineMark {
	if s.Cash == nil || len(s.Cash.Moves) == 0 {
		return nil
	}
	low, key := s.Cash.Low, "web.dashboard.cash.lowest"
	if firstBelow(s.Cash.Past, low.Amount) != nil {
		key = "web.dashboard.cash.ahead" // The line shows a lower day that is over.
	}
	mark := &design.LineMark{Day: low.Day, Text: i18n.T(ctx, key, i18n.Str("amount", design.AmountText(low.Amount)))}
	switch {
	case low.Amount.IsNegative():
		mark.Tone = design.Bad
	case firstBelow([]dashboard.CashDay{low}, s.Cash.Keep) != nil:
		mark.Tone = design.Watch
	}
	return mark
}

func cashDrops(ctx context.Context, moves []dashboard.CashMove) []design.LineDrop {
	out := make([]design.LineDrop, len(moves))
	for i, move := range moves {
		out[i] = design.LineDrop{Day: move.Day, Name: move.Name, Amount: move.Amount}
		if move.Late {
			out[i].Name = i18n.T(ctx, "web.dashboard.cash.late", i18n.Str("name", move.Name))
		}
	}
	return out
}

// cashNotes say what the line leaves out, so that nobody takes its end for the answer.
func cashNotes(ctx context.Context, s sheet) []design.Sentence {
	if s.Cash == nil {
		return nil
	}
	var out []design.Sentence
	if spoken := s.Spendable.SpokenFor; spoken.IsPositive() {
		key := "web.dashboard.cash.goals"
		if s.Spendable.Keep.IsPositive() {
			key = "web.dashboard.cash.keep"
		}
		out = append(out, design.Say(key, design.Word("amount", design.AmountText(spoken))))
	}
	out = append(out, design.Say("web.dashboard.cash.income"))
	if missing := leftOut(ctx, s.Cash.Missing); missing != nil {
		out = append(out, *missing)
	}
	return out
}

// sum shows how the answer adds up. The answer itself has just been said above.
func (p *home) sum(ctx context.Context) h.Node {
	return design.KeyFigure(ctx, design.KeyFigureOpts{
		Title: kit.Msg("web.dashboard.sum"), Sum: kit.Msg("web.dashboard.sum.left"), Said: true,
		Figure: design.Field(p.data, func(s sheet) kernel.Total { return s.Spendable.Left }),
		Rows:   design.Field(p.data, func(s sheet) []design.Row { return sumRows(ctx, s) }),
		Note:   design.Field(p.data, func(s sheet) []design.Sentence { return looseNote(ctx, s) }),
	})
}

// looseNote says what goals have without an account, and where to choose one. The money can be
// anywhere, so it is not taken off. It also adds a quiet note when credit cards owe a balance.
func looseNote(ctx context.Context, s sheet) []design.Sentence {
	var out []design.Sentence
	if loose := s.Spendable.Loose; loose.Amount.IsPositive() {
		amount := design.Word("amount", design.AmountText(loose.Amount))
		if !s.CanEdit {
			out = append(out, design.Say("web.dashboard.sum.loose", amount))
		} else {
			out = append(out, design.Say("web.dashboard.sum.link", amount,
				design.Link("choose", i18n.T(ctx, "web.dashboard.sum.choose"), s.address("/goals?group=account", ""))))
		}
	}
	if cards := s.Spendable.CardsOwed; cards.Amount.IsPositive() {
		out = append(out, design.Say("web.dashboard.sum.cards",
			design.Link("amount", design.AmountText(cards.Amount), s.address("/debt?view=credit", ""))))
	}
	return out
}

func lateBillHref(s sheet) string {
	if s.Cash == nil {
		return s.address("/recurring", "")
	}
	var found *dashboard.CashMove
	for i := range s.Cash.Moves {
		if !s.Cash.Moves[i].Late {
			continue
		}
		if found != nil {
			return s.address("/recurring", "")
		}
		found = &s.Cash.Moves[i]
	}
	if found == nil || found.RecordID == "" {
		return s.address("/recurring", "")
	}
	if strings.HasPrefix(found.RecordID, "recurring:") {
		return payBillHref(s, found.RecordID, found.Due)
	}
	return transferHref(s, found.RecordID, found.Amount)
}

func sumRows(ctx context.Context, s sheet) []design.Row {
	m := s.Spendable
	less := func(t kernel.Total) *kernel.Total {
		neg, err := t.Amount.NegChecked()
		if err != nil {
			return nil
		}
		return &kernel.Total{Amount: neg, Missing: t.Missing}
	}
	rows := []design.Row{{ID: "cash", Title: i18n.T(ctx, "web.dashboard.sum.cash"), Total: &m.Cash, Href: s.address("/accounts", "")}}
	if !m.Overdrawn.Amount.IsZero() || len(m.Overdrawn.Missing) > 0 {
		rows = append(rows, design.Row{ID: "overdrawn", Title: i18n.T(ctx, "web.dashboard.sum.overdrawn"), Total: less(m.Overdrawn), Href: s.address("/accounts", "")})
	}
	if m.LateCount > 0 {
		href := s.address("/recurring", "")
		if m.LateCount == 1 {
			href = lateBillHref(s)
		}
		rows = append(rows, design.Row{ID: "late", Title: plural(ctx, "web.dashboard.sum.late", m.LateCount), Total: less(m.Late), Href: href})
	}
	rows = append(rows, design.Row{ID: "bills", Title: plural(ctx, "web.dashboard.sum.bills", m.BillCount), Total: less(m.Bills), Href: s.address("/recurring", "")})
	setAside, keep := "/goals?open=aside", "/recurring?open=keep"
	if !s.CanEdit {
		setAside, keep = "/goals", "/recurring" // both drawers are forms
	}
	for _, part := range []struct {
		id, href string
		kernel.Total
	}{{"aside", "/goals", m.Aside}, {"goals", setAside, m.Goals}, {"moves", "/allocate", m.Planned}, {"keep", keep, kernel.Total{Amount: m.Keep}}} {
		if !part.Amount.IsZero() || len(part.Missing) > 0 {
			row := design.Row{ID: part.id, Title: i18n.T(ctx, "web.dashboard.sum."+part.id), Total: less(part.Total), Href: s.address(part.href, "")}
			if part.id == "goals" && m.GoalsFlat != nil {
				row.Detail = i18n.T(ctx, "web.dashboard.sum.growth", i18n.Str("amount", design.FullAmount(*m.GoalsFlat)))
			}
			rows = append(rows, row)
		}
	}
	for i := range rows {
		if s.member != "" && rows[i].Detail == "" && !design.ShowsMember(rows[i].Href) {
			rows[i].Detail = i18n.T(ctx, "web.dashboard.sum.whole")
		}
	}
	return rows
}
