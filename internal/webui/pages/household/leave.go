// SPDX-License-Identifier: MIT

package household

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// obstacle says what stands in the way of removing a person, or nothing.
func obstacle(l household.Leaving) string {
	switch {
	case l.LastOwner:
		return "web.household.leave.owner"
	case l.Unclear:
		return "web.household.leave.unclear"
	case len(l.Debts) > 0:
		return "web.household.leave.settle"
	}
	return ""
}

// leaving shows what belongs to a person and asks who gets it, or what has to be done first.
func (p *page) leaving(_ context.Context, now rx.Getter[record]) h.Node {
	return h.Key(func(t *rx.Track) string { return obstacle(*now(t).leaving) }, func(ctx context.Context, why string) h.Node {
		if why == "" {
			return p.leavingForm(ctx, *now(rx.Untracked()).leaving)
		}
		return design.Record(ctx, design.RecordOpts{
			Close: p.close,
			Answer: func(t *rx.Track) []design.Sentence {
				return []design.Sentence{design.Say(why, design.Word("name", now(t).leaving.Name))}
			},
			Sections: []design.Section{{
				Title: kit.Msg("web.household.settle"), When: func(t *rx.Track) bool { return len(now(t).leaving.Debts) > 0 },
				Body: func(ctx context.Context) h.Node {
					return p.debtRows(ctx, func(t *rx.Track) []household.Debt { return now(t).leaving.Debts }, true)
				},
			}},
		})
	})
}

func (p *page) leavingForm(ctx context.Context, l household.Leaving) h.Node {
	heir, who := rx.New(""), i18n.Str("name", l.Name)
	remove := widgets.Action{ID: "leave", Label: kit.Msg("web.household.leave.title", who), OnClick: func() {
		p.do.Run(design.RunOpts{
			Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemovePerson(ctx, l.ID, heir.Peek()) },
			Done: kit.Msg("web.household.leave.done", who), Then: func(kernel.Receipt) { p.close() },
		})
	}}
	if l.Nothing {
		return design.Record(ctx, design.RecordOpts{Close: p.close, Actions: []widgets.Action{remove},
			Answer: rx.Const([]design.Sentence{design.Say("web.household.leave.nothing", design.Word("name", l.Name))})})
	}
	heirs := []kit.Option{{Label: kit.Msg("web.household.leave.shared")}}
	for _, other := range l.Heirs {
		heirs = append(heirs, kit.Option{Value: other.ID, Label: kit.Lit(other.Name)})
	}
	return design.Record(ctx, design.RecordOpts{
		Close: p.close, Answer: rx.Const([]design.Sentence{design.Say("web.household.leave.has", design.Word("name", l.Name))}),
		Sections: []design.Section{
			{Title: kit.Msg("web.household.leave.what"), Body: func(ctx context.Context) h.Node { return pairs(ctx, belongings(ctx, l)) }},
			{Title: kit.Msg("web.household.leave.who"), Body: func(ctx context.Context) h.Node {
				return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
					func(ctx context.Context) h.Node {
						return kit.RadioGroup(ctx, kit.RadioGroupOpts{Common: kit.Common{AriaLabel: kit.Msg("web.household.leave.who")}, Value: heir, Options: heirs})
					},
					func(ctx context.Context) h.Node {
						return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: remove.ID, Disabled: p.do.IsBusy}, Label: remove.Label, OnClick: remove.OnClick})
					},
				}})
			}},
		},
	})
}

// belongings are the records to pass on, by name where a name helps to decide.
func belongings(ctx context.Context, l household.Leaving) []widgets.Description {
	var out []widgets.Description
	add := func(key string, values []string) {
		if len(values) > 0 {
			out = append(out, widgets.Description{Term: kit.Msg("web.household.leave." + key), Value: kit.Lit(strings.Join(values, ", "))})
		}
	}
	accounts := make([]string, len(l.Accounts))
	for i, account := range l.Accounts {
		accounts[i] = account.Name
		if account.Percent < 100 {
			accounts[i] = i18n.T(ctx, "web.household.leave.part", i18n.Int("percent", account.Percent), i18n.Str("account", account.Name))
		}
	}
	add("accounts", accounts)
	add("budgets", l.Budgets)
	add("goals", l.Goals)
	var counts []string
	for _, kind := range []struct {
		key   string
		count int
	}{{"leave.transactions", l.Transactions}, {"theirs.todos", l.Tasks}} {
		if kind.count > 0 {
			counts = append(counts, i18n.Plural(ctx, "web.household."+kind.key, float64(kind.count), i18n.Int("count", kind.count)))
		}
	}
	add("also", counts)
	return out
}
