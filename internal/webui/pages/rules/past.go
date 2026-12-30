// SPDX-License-Identifier: MIT

package rules

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// goingBack is the form for using one rule, or all of them, on saved transactions.
func (p *page) goingBack(ctx context.Context, ruleID string) h.Node {
	tryOut := p.trial()
	return design.Editor(ctx, design.EditorOpts[rules.Past]{
		Initial: rules.Past{RuleID: ruleID, Since: rules.LastTwelveMonths, How: rules.Fill}, Fields: tryOut.pastFields,
		Says: tryOut.past, Save: p.area.FilePast, SaveLabel: kit.Msg("web.rules.past.save"), Saved: kit.Msg("web.rules.did.past"),
		Close: p.close,
	})
}

func (t trial) pastFields(m *validate.TypedForm[rules.Past]) []widgets.FormField[rules.Past] {
	return []widgets.FormField[rules.Past]{
		design.ChoiceInput(m, widgets.Field{Name: "since", Label: kit.Msg("web.rules.past.since")},
			func(d rules.Past) string { return string(d.Since) }, func(d *rules.Past, v string) { d.Since = rules.Since(v) },
			[]kit.Option{
				{Value: string(rules.ThisYear), Label: kit.Msg("web.rules.past.year")},
				{Value: string(rules.LastTwelveMonths), Label: kit.Msg("web.rules.past.12")},
				{Value: string(rules.Always), Label: kit.Msg("web.rules.past.always")},
			}),
		design.ChoiceInput(m, widgets.Field{Name: "past", Label: kit.Msg("web.rules.past.do"), Help: kit.Msg("web.rules.past.alone")},
			func(d rules.Past) string { return string(d.How) }, func(d *rules.Past, v string) { d.How = rules.How(v) }, ways()),
		triedField[rules.Past](t),
	}
}

// ways are what can happen to saved transactions.
func ways() []kit.Option {
	return []kit.Option{
		{Value: string(rules.Fill), Label: kit.Msg("web.rules.past.fill")},
		{Value: string(rules.Change), Label: kit.Msg("web.rules.past.change")},
	}
}

// ordering is the list to change the order in. Each move saves by itself.
func (p *page) ordering(ctx context.Context) h.Node {
	open := p.follow(ctx)
	name := func(key string) func(rules.Row) kit.Text {
		return func(rule rules.Row) kit.Text {
			return kit.Msg("web.rules.order."+key, design.Named("rule", title(ctx, rule)))
		}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return h.P(ds.Prose, kit.Msg("web.rules.list.note").Node(ctx)) },
		func(ctx context.Context) h.Node {
			return widgets.SortableList(ctx, widgets.SortableListOpts[rules.Row]{
				Label: kit.Msg("web.rules.list"), ItemsFn: func(t *rx.Track) []rules.Row { return open(t).order },
				Key: func(rule rules.Row) string { return rule.ID }, MoveButtons: true,
				HandleLabel: name("handle"), UpLabel: name("up"), DownLabel: name("down"),
				Card: func(ctx context.Context, rule rules.Row) h.Node {
					return h.Div(h.Div(h.T(title(ctx, rule))), h.Div(ds.Muted, h.T(goesTo(ctx, rule.Does))))
				},
				Announce: func(rule rules.Row, place, count int) kit.Text {
					return kit.Msg("web.rules.order.moved", design.Named("rule", title(ctx, rule)), i18n.Int("place", place), design.Count("count", count))
				},
				OnMove: func(from, to int) { p.place(open(rx.Untracked()).order, from, to) },
			})
		},
	}})
}

// place moves a rule of the list. The kernel is told which one it goes before.
func (p *page) place(order []rules.Row, from, to int) {
	next := to
	if to > from {
		next++ // the gap it leaves is above
	}
	before := ""
	if next < len(order) {
		before = order[next].ID
	}
	p.do.Queue(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Move(ctx, order[from].ID, before) },
		Done: kit.Msg("web.rules.did.move"),
	})
}
