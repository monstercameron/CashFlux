// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"context"
	"maps"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// firstRows is how many rows a stretch shows until somebody asks for all.
const firstRows = 12

// ahead is what is late and what comes next, with the line of the balance beside it.
func (p *page) ahead(ctx context.Context, s rx.Getter[sheet]) h.Node {
	nothing := func(t *rx.Track) bool { now := s(t); return now.look.filtered() && len(now.Ahead) == 0 }
	return widgets.Grid(ctx, widgets.GridOpts{Columns: 3, Gap: widgets.GapLG, Items: []widgets.GridItem{
		{Span: 2, Body: func(context.Context) h.Node {
			return h.IfElse(nothing, p.nothingMatches, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{
					Label:  kit.Msg("web.recurring.view.ahead"),
					Groups: func(t *rx.Track) []design.Group { return p.stretches(ctx, s(t), p.whole.Get(t)) },
				})
			})
		}},
		{Body: func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return line(ctx, s) },
				func(ctx context.Context) h.Node { return p.eachMonth(ctx, s) },
			}})
		}},
	}})
}

// stretches are the late bills, what comes up to the next income, and what comes from then on.
func (p *page) stretches(ctx context.Context, s sheet, whole map[string]bool) []design.Group {
	out := make([]design.Group, len(s.Ahead))
	for i, stretch := range s.Ahead {
		out[i] = p.stretch(ctx, s, stretch, whole[string(stretch.Kind)])
	}
	return out
}

func (p *page) stretch(ctx context.Context, s sheet, stretch recurring.Stretch, whole bool) design.Group {
	id := string(stretch.Kind)
	out := design.Group{ID: id, Title: i18n.T(ctx, "web.recurring.group."+id, i18n.Str("income", stretch.Income),
		i18n.Str("from", design.Day(ctx, stretch.From, s.Today)), i18n.Str("to", design.Day(ctx, stretch.To, s.Today)))}
	if stretch.Count > 0 || len(stretch.ToPay.Missing) > 0 {
		out.Total = &stretch.ToPay
	}
	dues := stretch.Dues
	switch {
	case stretch.Kind == recurring.StretchLate:
		out.Count = len(dues)
		out.Action = p.payAll(ctx, s, dues)
	case stretch.Count > 0:
		out.Note = plural(ctx, "web.recurring.group.toPay", stretch.Count)
	case len(dues) == 0:
		out.Note = i18n.T(ctx, "web.recurring.group.nothing")
	}
	if n := len(dues) - firstRows; n > 1 && !whole {
		dues = dues[:firstRows]
		out.More = &widgets.Action{ID: "more-" + id, Label: kit.Lit(plural(ctx, "web.recurring.group.more", n)), OnClick: func() { mark(p.whole, id, true) }}
	}
	for _, due := range dues {
		out.Rows = append(out.Rows, p.due(ctx, s, due))
	}
	return out
}

// mark notes something about one group.
func mark(groups *rx.Signal[map[string]bool], id string, is bool) {
	now := maps.Clone(groups.Peek())
	now[id] = is
	groups.Set(now)
}

// due is one due date as a row.
func (p *page) due(ctx context.Context, s sheet, due recurring.Due) design.Row {
	out := design.Row{
		ID: keyOf(due), Title: due.Name, Href: hrefOf(due),
		Total: &kernel.Total{Amount: due.Amount}, Signed: true, Facts: dueFacts(ctx, s.Today, due),
	}
	if isIncome(due) {
		out.Tone = design.Good
	}
	if due.State == recurring.Overdue && due.PostsItself {
		out.Note, out.NoteTone = i18n.T(ctx, "web.recurring.fact.failed"), design.Watch
	}
	if s.CanEdit {
		out.Actions, out.Menu = p.dueActions(ctx, due)
	}
	return out
}

// isIncome tells income from what is paid. Something entered for a later day is no bill, but may be either.
func isIncome(due recurring.Due) bool { return due.Amount.IsPositive() }

// keyOf tells due dates apart, and subjectOf names what they belong to: an item, a debt, or a
// transaction that is entered for a later day.
func keyOf(due recurring.Due) string { return subjectOf(due) + " " + due.Day.Format("20060102") }

func subjectOf(due recurring.Due) string { return cmp.Or(due.ItemID, due.BillID, due.TransactionID) }

func hrefOf(due recurring.Due) string {
	if due.ItemID+due.BillID == "" {
		return transaction(due.TransactionID)
	}
	return panel{openVerb, subjectOf(due)}.href()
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
	case recurring.Settled:
		if due.PaidOn.IsZero() {
			return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.paid"), Tone: design.Good}
		}
		return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.paidOn", i18n.Str("day", design.Day(ctx, due.PaidOn, today))), Tone: design.Good}
	}
	return design.Fact{Text: i18n.T(ctx, "web.recurring.fact.day", day)}
}

func dueFacts(ctx context.Context, today time.Time, due recurring.Due) []design.Fact {
	out := []design.Fact{dayFact(ctx, today, due)}
	add := func(text string, tone design.Tone) { out = append(out, design.Fact{Text: text, Tone: tone}) }
	if due.Missed > 0 {
		add(plural(ctx, "web.recurring.fact.missed", due.Missed), design.Watch)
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
		add(i18n.T(ctx, "web.recurring.fact.other", i18n.Str("account", due.Account)), design.Plain)
	}
	if due.Dearer {
		add(i18n.T(ctx, "web.recurring.fact.dearer"), design.Watch)
	}
	if due.Left != nil {
		left := design.Fact{Text: i18n.T(ctx, "web.recurring.fact.left", i18n.Str("amount", design.AmountText(*due.Left)))}
		if due.Left.IsNegative() {
			left.Tone = design.Bad
		}
		out = append(out, left)
	}
	return out
}

// line is the balance day by day, with its lowest point as the title.
func line(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Panel(ctx, widgets.PanelOpts{HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
		return design.Trend(ctx, design.TrendOpts{
			Title: kit.Fn(func(t *rx.Track) string {
				now := s(t)
				if now.Opening.Case == recurring.CaseRunsOut {
					return i18n.T(ctx, "web.recurring.line.below", i18n.Str("day", design.Day(ctx, now.Opening.Short.Day, now.Today)))
				}
				return i18n.T(ctx, "web.recurring.line.low", i18n.Str("amount", design.AmountText(now.Forecast.Low.Amount)),
					i18n.Str("day", design.Day(ctx, now.Forecast.Low.Day, now.Today)))
			}),
			Past: rx.Const[[]design.DayAmount](nil),
			Expected: func(t *rx.Track) []design.DayAmount {
				days := s(t).Forecast.Days
				out := make([]design.DayAmount, len(days))
				for i, day := range days {
					out[i] = design.DayAmount(day)
				}
				return out
			},
		})
	}})
}

// eachMonth is what comes in and goes out in an average month.
func (p *page) eachMonth(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Panel(ctx, widgets.PanelOpts{
		Title: kit.Msg("web.recurring.month.title"), HeadingLevel: 2,
		HeaderActions: []widgets.Action{{ID: "all", Label: kit.Msg("web.recurring.view.all"), Variant: kit.Ghost, OnClick: func() {
			p.show(map[string]string{viewKey: allView})
		}}},
		Body: func(ctx context.Context) h.Node {
			return figures(ctx, func(t *rx.Track) []figure {
				now := s(t)
				return []figure{{"web.recurring.month.in", now.In.Month}, {"web.recurring.month.out", now.Out.Month}}
			})
		},
	})
}

// figure is a total with its name.
type figure struct {
	name  string
	total kernel.Total
}

func figures(ctx context.Context, all rx.Getter[[]figure]) h.Node {
	return h.Key(func(t *rx.Track) string {
		text := ""
		for _, f := range all(t) {
			text += f.name + design.AmountText(f.total.Amount)
			for _, code := range f.total.Missing {
				text += " " + code
			}
		}
		return text
	}, func(ctx context.Context, _ string) h.Node {
		var items []widgets.Description
		for _, f := range all(rx.Untracked()) {
			items = append(items, widgets.Description{Term: kit.Msg(f.name), Content: func(ctx context.Context) h.Node {
				return design.Total(ctx, f.total, design.AmountOpts{})
			}})
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
	})
}
