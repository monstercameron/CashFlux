// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// dues are due dates in the order of their days. The last one of a day says what is left after all of
// that day that move cash.
func (p *page) dues(ctx context.Context, s sheet, dues []recurring.Due) []design.Row {
	out := make([]design.Row, len(dues))
	first, counted := 0, 0
	for i, due := range dues {
		if !due.Day.Equal(dues[first].Day) {
			first, counted = i, 0
		}
		if !due.OutsideCash && (due.State == recurring.Open || due.State == recurring.Entered) {
			counted++
		}
		out[i] = p.due(ctx, s, due)
		if due.Left != nil {
			out[i].Facts = append(out[i].Facts, leftFact(ctx, *due.Left, max(counted, 1)))
		}
	}
	return out
}

// leftFact says what is left after the bills of a day.
func leftFact(ctx context.Context, left money.Money, count int) design.Fact {
	out := design.Fact{Text: design.Plural(ctx, "web.recurring.fact.leftDay", count, i18n.Str("amount", design.AmountText(left)))}
	if left.IsNegative() {
		out.Tone = design.Bad
	}
	return out
}

// due is one due date as a row.
func (p *page) due(ctx context.Context, s sheet, due recurring.Due) design.Row {
	out := design.Row{
		ID: keyOf(due), Title: due.Name, Href: p.hrefOf(due),
		Total: &kernel.Total{Amount: due.Amount}, Signed: true, Facts: dueFacts(ctx, s.Today, due),
	}
	if due.State == recurring.Open || due.State == recurring.Overdue || due.State == recurring.Entered {
		out.Part = s.paidOn(due).Format(partDay)
	}
	if isIncome(due) {
		out.Tone = design.Good
	}
	if due.State == recurring.Overdue && due.PostsItself {
		out.Note, out.NoteTone = i18n.T(ctx, "web.recurring.fact.failed"), design.Watch
	}
	if s.CanEdit {
		out.Actions, out.ActionLabels, out.Menu = p.dueActions(ctx, due)
	}
	return out
}

// isIncome tells income from what is paid. Something entered for a later day is no bill, but may be either.
func isIncome(due recurring.Due) bool { return due.Amount.IsPositive() }

// keyOf tells due dates apart, and subjectOf names what they belong to: an item, a debt, or a
// transaction that is entered for a later day.
func keyOf(due recurring.Due) string { return subjectOf(due) + " " + due.Day.Format("20060102") }

func subjectOf(due recurring.Due) string { return cmp.Or(due.ItemID, due.BillID, due.TransactionID) }

func (p *page) hrefOf(due recurring.Due) string {
	if due.ItemID+due.BillID == "" {
		return transaction(due.TransactionID)
	}
	words := map[string]string{openVerb: subjectOf(due)}
	if !due.Day.IsZero() {
		words[dueKey] = due.Day.Format(time.DateOnly)
	}
	return p.address(words, drawerKeys...)
}

func transaction(id string) string {
	return "/transactions?" + url.Values{design.OpenKey: {id}}.Encode()
}

// dayFact says when a due date is and what became of it.
func dayFact(ctx context.Context, today time.Time, due recurring.Due) design.Fact {
	day := i18n.Str("day", design.Day(ctx, due.Day, today))
	switch due.State {
	case recurring.Overdue:
		return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.late", day), Tone: design.Bad}
	case recurring.Entered:
		return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.entered", day)}
	case recurring.Unconfirmed:
		return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.unknown", day)}
	case recurring.Skipped:
		return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.skipped", day)}
	case recurring.Nothing:
		return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.nothing", day)}
	case recurring.Settled:
		if due.PaidOn.IsZero() {
			if !due.Day.IsZero() {
				return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.paidDue", day), Tone: design.Good}
			}
			return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.paid"), Tone: design.Good}
		}
		return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.paidOn", i18n.Str("day", design.Day(ctx, due.PaidOn, today))), Tone: design.Good}
	}
	return design.Fact{Text: i18n.T(ctx, design.Passed("web.recurring.fact.day", due.Day, today), day)}
}

// movedFact says on which day a payment would be if nobody had moved it.
func movedFact(ctx context.Context, today time.Time, due recurring.Due) design.Fact {
	return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.moved", i18n.Str("day", design.Day(ctx, due.MovedFrom, today)))}
}

func dueFacts(ctx context.Context, today time.Time, due recurring.Due) []design.Fact {
	out := []design.Fact{dayFact(ctx, today, due)}
	add := func(text string, tone design.Tone) { out = append(out, design.Fact{Text: text, Tone: tone}) }
	if !due.MovedFrom.IsZero() {
		out = append(out, movedFact(ctx, today, due))
	}
	if due.Missed > 0 {
		add(design.Plural(ctx, "web.recurring.fact.missed", due.Missed), design.Watch)
	}
	if due.Over != nil {
		add(i18n.T(ctx, "web.recurring.fact.over", i18n.Str("amount", design.AmountText(*due.Over))), design.Watch)
	}
	switch {
	case due.BillID == "":
	case due.ItemID == "":
		add(i18n.T(ctx, "web.recurring.fact.minimum"), design.Plain)
	case due.PostsItself:
		add(i18n.T(ctx, "web.recurring.how.app"), design.Plain)
	case due.PaidByBiller:
		add(i18n.T(ctx, "web.recurring.how.them"), design.Plain)
	}
	if due.OutsideCash && due.Account != "" && due.ItemID != "" {
		key := "web.recurring.fact.other"
		if isIncome(due) {
			key = "web.recurring.fact.into"
		}
		add(i18n.T(ctx, key, design.Named("account", due.Account)), design.Plain)
	}
	if due.Dearer {
		add(i18n.T(ctx, "web.recurring.fact.dearer"), design.Watch)
	}
	return out
}
