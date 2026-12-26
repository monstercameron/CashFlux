// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// buttons decides which actions a rule has. While it stays the same the drawer is only updated.
type buttons struct {
	id                  string
	edit, up, down, top bool
}

// rule is one rule to read: what it does, what it did, and what can be done with it.
func (p *page) rule(ctx context.Context) h.Node {
	open := p.follow(ctx)
	now := func(t *rx.Track) rules.Details { return open(t).details }
	canEdit := design.Field(p.data, func(s sheet) bool { return s.CanEdit })
	return h.Key(func(t *rx.Track) buttons {
		d := now(t)
		return buttons{id: d.ID, edit: canEdit(t), up: d.Up != nil, down: d.Down != nil, top: d.Top != nil}
	}, func(ctx context.Context, can buttons) h.Node {
		o := design.RecordOpts{
			Answer: func(t *rx.Track) []design.Sentence { return effect(now(t)) },
			Sections: []design.Section{
				{Title: kit.Msg("web.rules.one.details"), Body: func(ctx context.Context) h.Node { return p.particulars(ctx, now) }},
				{Title: kit.Msg("web.rules.one.transactions"), When: func(t *rx.Track) bool { return now(t).Count > 0 }, Body: func(ctx context.Context) h.Node { return p.decided(ctx, now) }},
			},
		}
		if can.edit {
			p.editable(ctx, &o, can.id, now)
		}
		return design.Record(ctx, o)
	})
}

// editable adds what a member who may edit can do with the rule.
func (p *page) editable(ctx context.Context, o *design.RecordOpts, id string, now rx.Getter[rules.Details]) {
	o.Attention = func(t *rx.Track) []design.Attention {
		s, _ := p.data.Get(t)
		if trouble := now(t).Trouble; trouble != nil {
			return []design.Attention{p.attention(ctx, s, *trouble)}
		}
		return nil
	}
	o.Main = &widgets.Action{ID: "edit", Label: kit.Msg("web.rules.do.edit"), OnClick: func() { p.open(panel{verb: editVerb, id: id}) }}
	o.Actions = []widgets.Action{{ID: "past", Label: kit.Msg("web.rules.do.past"), OnClick: func() { p.open(panel{verb: applyVerb, id: id}) }}}
	o.More = menu(now(rx.Untracked()).Row, true, false)
	o.OnMore = func(chosen string) { p.choose(now(rx.Untracked()).Row, chosen) }
}

// effect says where a rule files and how often it did.
func effect(d rules.Details) []design.Sentence {
	files := design.Say("web.rules.one.other")
	switch {
	case d.Does.Category.Gone:
		files = design.Say("web.rules.one.gone")
	case d.Does.Category.ID != "":
		files = design.Say("web.rules.one.goes", design.Figure("category", d.Does.Category.Name, design.Plain))
	}
	if d.Decided == 0 {
		return []design.Sentence{files, design.Say("web.rules.one.unused")}
	}
	return []design.Sentence{files, design.SayCount("web.rules.one.used", d.Decided, number("times", d.Decided))}
}

// particulars are what limits the rule, what else it does, and what it did in all.
func (p *page) particulars(ctx context.Context, now rx.Getter[rules.Details]) h.Node {
	texts := func(t *rx.Track) [3]string {
		d := now(t)
		s, _ := p.data.Get(t)
		total := say(ctx, "one.never")
		if d.Total > 0 {
			total = plural(ctx, "one.total", d.Total, i18n.Str("day", design.Day(ctx, d.Last, s.Today)))
		}
		sep := say(ctx, "sentenceSep")
		return [3]string{strings.Join(onlyWhen(ctx, d.Row, s.Today), sep), strings.Join(alsoDoes(ctx, d.Does), sep), total}
	}
	return h.Key(texts, func(ctx context.Context, all [3]string) h.Node {
		var items []widgets.Description
		for i, term := range []string{"only", "then", "so"} {
			if all[i] != "" {
				items = append(items, widgets.Description{Term: kit.Msg("web.rules.one." + term), Value: kit.Lit(all[i])})
			}
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: items})
	})
}

// decided are the transactions of the last 12 months that the rule decided something about.
func (p *page) decided(ctx context.Context, now rx.Getter[rules.Details]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.rules.one.transactions"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				s, _ := p.data.Get(t)
				all := now(t).Transactions
				rows := make([]design.Row, len(all))
				for i, each := range all {
					rows[i] = design.Row{
						ID: each.ID, Title: each.Payee, Href: "/transactions?open=" + url.QueryEscape(each.ID),
						Total: &kernel.Total{Amount: each.Amount}, Signed: true,
						Facts: []design.Fact{{Text: design.DayAlone(ctx, each.Day, s.Today)}, {Text: categoryOf(ctx, each)}},
					}
				}
				return rows
			}})
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(now(t).Transactions) < now(t).Count }, func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
					Label: kit.Msg("web.rules.one.more"), Variant: kit.Ghost, OnClick: func() { p.limit.Set(p.limit.Peek() + someTransactions) },
				})
			})
		},
	}})
}

// categoryOf is where a transaction is now, whatever the rule chose.
func categoryOf(ctx context.Context, each rules.Transaction) string {
	switch {
	case each.Split:
		return say(ctx, "one.split")
	case each.Category.Gone:
		return say(ctx, "gone")
	case each.Category.ID == "":
		return say(ctx, "one.noCategory")
	}
	return each.Category.Name
}
