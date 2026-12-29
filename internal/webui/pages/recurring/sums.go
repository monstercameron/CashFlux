// SPDX-License-Identifier: MIT

package recurring

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// sum explains the forecast: what there is, what comes and what goes.
func (p *page) sum(ctx context.Context) h.Node {
	items := []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return figures(ctx, func(t *rx.Track) []figure {
				f := p.now(t).Forecast
				endMissing := design.Together(f.Start.Missing, f.Overdrawn.Missing, f.In.Missing, f.Out.Missing)
				out := []figure{{"web.recurring.sum.start", f.Start}}
				if !f.Overdrawn.Amount.IsZero() || len(f.Overdrawn.Missing) > 0 {
					out = append(out, figure{"web.recurring.sum.overdrawn", f.Overdrawn})
				}
				return append(out, figure{"web.recurring.sum.in", f.In}, figure{"web.recurring.sum.out", f.Out}, figure{"web.recurring.sum.end", kernel.Total{Amount: f.End, Missing: endMissing}})
			})
		},
		func(ctx context.Context) h.Node {
			return says(ctx, func(t *rx.Track) []design.Sentence {
				s := p.now(t)
				out := []design.Sentence{
					design.Say("web.recurring.sum.days", design.Word("day", design.Day(ctx, s.Forecast.To, s.Today))),
					design.Say("web.recurring.sum.counts"),
					design.Say("web.recurring.sum.without"),
				}
				if s.Opening.Keep.IsPositive() {
					out = append(out, design.Say("web.recurring.sum.keep", design.Word("amount", design.AmountText(s.Opening.Keep))))
				}
				return out
			})
		},
	}
	if p.data.Peek().CanEdit {
		items = append(items, func(ctx context.Context) h.Node {
			return kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.recurring.link.keep"), Href: p.href(panel{openVerb, keepID})})
		})
	}
	return h.IfElse(func(t *rx.Track) bool { return p.now(t).Opening.Case == recurring.CaseNoCash },
		func(ctx context.Context) h.Node {
			return says(ctx, func(t *rx.Track) []design.Sentence {
				if missing := p.now(t).Opening.Missing; len(missing) > 0 {
					return []design.Sentence{design.Say("web.recurring.answer.noRate", design.Word("currencies", design.Listed(ctx, missing)))}
				}
				return []design.Sentence{design.Say("web.recurring.answer.noCash")}
			})
		},
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Items: items})
		},
	)
}

// reserve is what the household wants to have at all times.
type reserve struct{ amount *money.Money }

// keep asks for it. An empty field keeps nothing.
func (p *page) keep(ctx context.Context) h.Node {
	s := p.data.Peek()
	start := reserve{}
	if now := s.Opening.Keep; now.IsPositive() {
		start.amount = &now
	}
	return design.Editor(ctx, design.EditorOpts[reserve]{
		Initial: start, Stored: true, Close: p.back, SaveLabel: kit.Msg("web.recurring.keep.save"), Saved: kit.Msg("web.recurring.keep.saved"),
		Fields: func(m *validate.TypedForm[reserve]) []widgets.FormField[reserve] {
			return []widgets.FormField[reserve]{design.AmountInput(m, widgets.Field{Name: "amount", Label: kit.Msg("web.recurring.keep.amount"), Help: kit.Msg("web.recurring.keep.help")},
				func(r reserve) *money.Money { return r.amount }, func(r *reserve, v *money.Money) { r.amount = v }, func(reserve) string { return s.Base })}
		},
		Save: func(ctx context.Context, r reserve) (kernel.Receipt, error) {
			amount := money.Zero(s.Base)
			if r.amount != nil {
				amount = *r.amount
			}
			return p.area.SetKeep(ctx, amount)
		},
	})
}

// help lists what could make the lowest point higher.
func (p *page) help(ctx context.Context, later []recurring.LaterDay) h.Node {
	s := p.data.Peek()
	rows := make([]design.Row, 0, len(later))
	for _, l := range later {
		row := design.Row{
			ID: l.ItemID, Href: p.href(panel{openVerb, l.ItemID}),
			Title: i18n.T(ctx, "web.recurring.help.ask", design.Named("name", l.Name), i18n.Str("new", design.Day(ctx, l.New, s.Today)), i18n.Str("day", design.Day(ctx, l.Day, s.Today))),
			Note:  i18n.T(ctx, "web.recurring.help.gain", i18n.Str("amount", design.AmountText(l.Gain))),
		}
		if s.CanEdit {
			row.Actions = []widgets.Action{{ID: "todo-" + l.ItemID, Label: kit.Msg("web.recurring.check.todo"), Variant: kit.Outline,
				Href: todoFor(i18n.T(ctx, "web.recurring.todo.day", design.Named("name", l.Name), i18n.Str("day", design.DayStored(l.New))))}}
			row.ActionLabels = []kit.Text{kit.Msg("web.recurring.check.todo.for", design.Named("name", l.Name))}
		}
		rows = append(rows, row)
	}
	items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
		if len(rows) == 0 {
			return says(ctx, rx.Const([]design.Sentence{design.Say("web.recurring.help.none")}))
		}
		return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.recurring.help.days"), Rows: rx.Const(rows)})
	}}
	link := func(label kit.Text, href string) {
		items = append(items, func(ctx context.Context) h.Node { return kit.Link(ctx, kit.LinkOpts{Label: label, Href: href}) })
	}
	for _, k := range s.Kinds {
		if k.Kind == recurring.Subscription && k.Count > 0 {
			label := kit.Msg("web.recurring.help.subscriptions", i18n.Str("amount", design.AmountText(k.Month.Amount)))
			if missing := missingList(ctx, k.Month.Missing); missing != "" {
				label = kit.Msg("web.recurring.help.subscriptions.missing", i18n.Str("amount", design.AmountText(k.Month.Amount)), i18n.Str("currencies", missing))
			}
			link(label, "/recurring?view=all&kind=subscription")
		}
	}
	if s.CanEdit && s.CanTransfer {
		link(kit.Msg("web.recurring.act.move"), "/accounts?open=transfer")
	}
	link(kit.Msg("web.recurring.help.plan"), "/plan")
	return widgets.Stack(ctx, widgets.StackOpts{Items: items})
}
