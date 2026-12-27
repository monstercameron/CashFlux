// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// keepHref is where the household changes how much cash it keeps. Bills owns that amount.
const keepHref = "/recurring?open=keep"

// mixKeys are the names of the built-in mixes. Weights without a name are the last one.
var mixKeys = map[string]string{
	allocation.MixPlan: "web.allocate.mix.plan", allocation.MixBalanced: "web.allocate.mix.balanced", allocation.MixReturns: "web.allocate.mix.returns",
	allocation.MixSafety: "web.allocate.mix.safety", allocation.MixDebt: "web.allocate.mix.debt", allocation.MixGoals: "web.allocate.mix.goals",
	"": "web.allocate.mix.own",
}

// mixName names a mix; own is the name of one the household made.
func mixName(id, own string) kit.Text {
	if key, builtIn := mixKeys[id]; builtIn {
		return kit.Msg(key)
	}
	return kit.Lit(own)
}

func splitName(split allocation.Split) kit.Text {
	if split == allocation.Order {
		return kit.Msg("web.allocate.split.order")
	}
	return kit.Msg("web.allocate.split.each")
}

// splitDoes says in one sentence what a way to split does with the money. The step of Fix my finances
// is served before either way begins.
func splitDoes(split allocation.Split, step bool) kit.Text {
	switch {
	case step && split == allocation.Order:
		return kit.Msg("web.allocate.split.does.stepOrder")
	case step:
		return kit.Msg("web.allocate.split.does.stepEach")
	case split == allocation.Order:
		return kit.Msg("web.allocate.split.does.order")
	}
	return kit.Msg("web.allocate.split.does.each")
}

// rules says how money is shared, with the way to change it.
func (p *page) rules(_ context.Context, now rx.Getter[sheet]) h.Node {
	return h.Key(func(t *rx.Track) bool { return now(t).CanEdit }, func(ctx context.Context, canEdit bool) h.Node {
		o := widgets.PanelOpts{Title: kit.Msg("web.allocate.rules"), HeadingLevel: 2, Body: func(ctx context.Context) h.Node { return summary(ctx, now) }}
		if canEdit {
			o.HeaderActions = []widgets.Action{{ID: "rules-change", Label: kit.Msg("web.allocate.rules.change"), Variant: kit.Outline, OnClick: func() { p.open(openRules) }}}
		}
		return design.Panel(ctx, o)
	})
}

// chosen is what the summary shows, in a form that can be compared.
type chosen struct {
	mix, own   string
	split      allocation.Split
	step       bool
	most, keep string
}

func summary(_ context.Context, now rx.Getter[sheet]) h.Node {
	return h.Key(func(t *rx.Track) chosen {
		s := now(t)
		out := chosen{mix: s.Plan.Rules.MixID, own: s.MixName, split: s.Plan.Rules.Split,
			step: slices.ContainsFunc(s.Places, func(place allocation.Place) bool { return place.InPlan })}
		if s.Plan.Rules.Most != nil {
			out.most = design.AmountText(*s.Plan.Rules.Most)
		}
		if s.Keep != nil {
			out.keep = design.AmountText(*s.Keep)
		}
		return out
	}, func(ctx context.Context, c chosen) h.Node {
		items := []widgets.Description{
			{Term: kit.Msg("web.allocate.rules.first"), Value: mixName(c.mix, c.own)},
			{Term: kit.Msg("web.allocate.rules.split"), Value: splitDoes(c.split, c.step)},
		}
		if c.most != "" {
			items = append(items, widgets.Description{Term: kit.Msg("web.allocate.rules.most"), Value: kit.Lit(c.most)})
		}
		if c.keep != "" {
			items = append(items, widgets.Description{Term: kit.Msg("web.allocate.rules.keep"), Value: kit.Lit(c.keep)})
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: items})
	})
}

// changeRules is the drawer with the rules, and below them what belongs to them but saves by itself.
func (p *page) changeRules(ctx context.Context) h.Node {
	return p.withRules(ctx, func(ctx context.Context, now rx.Getter[allocation.RulesForm]) h.Node {
		first := now(rx.Untracked())
		initial := startRules(first)
		edited := rx.NewEqual(initial.Weights, nil)
		ownStamp := rx.New(initial.Stamp)
		mixes := rx.NewEqual(first.Mixes, nil)
		// Remember mixes saved from this drawer so an in-flight Rules reload cannot erase them.
		var addedMixes []allocation.Mix
		rx.WatchSync(ctx, func(t *rx.Track) {
			next := slices.Clone(now(t).Mixes)
			for _, m := range addedMixes {
				if !slices.ContainsFunc(next, func(x allocation.Mix) bool { return x.ID == m.ID }) {
					next = append(next, m)
				}
			}
			mixes.Set(next)
		})
		var syncOwn func(kernel.Stamp)
		onOwn := func(stamp kernel.Stamp, added *allocation.Mix) {
			if stamp != "" {
				ownStamp.Set(stamp)
			}
			if added != nil {
				addedMixes = append(addedMixes, *added)
				cur := slices.Clone(mixes.Peek())
				if !slices.ContainsFunc(cur, func(m allocation.Mix) bool { return m.ID == added.ID }) {
					mixes.Set(append(cur, *added))
				}
			}
			if syncOwn != nil {
				syncOwn(stamp)
			}
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return p.editRules(ctx, first, ownStamp.Peek, func(ctx context.Context, model *validate.TypedForm[allocation.Rules], form allocation.RulesForm) []widgets.FormField[allocation.Rules] {
					syncOwn = func(stamp kernel.Stamp) {
						if stamp == "" {
							return
						}
						cur := model.Peek()
						cur.Stamp = stamp
						model.Store().Set(cur)
					}
					rx.WatchSync(ctx, func(t *rx.Track) { edited.Set(model.Value(t).Weights) })
					return ruleFields(ctx, model, form, mixes.Get)
				})
			},
			func(ctx context.Context) h.Node { return p.ownMix(ctx, now, edited.Peek, onOwn) },
			func(ctx context.Context) h.Node { return p.around(ctx, first) },
		}})
	})
}

// changePoints is the drawer with the opinion about each kind of place.
func (p *page) changePoints(ctx context.Context) h.Node {
	return p.withRules(ctx, func(ctx context.Context, now rx.Getter[allocation.RulesForm]) h.Node {
		first := now(rx.Untracked())
		return p.editRules(ctx, first, func() kernel.Stamp { return first.Rules.Stamp }, pointFields)
	})
}

func (p *page) withRules(ctx context.Context, view func(context.Context, rx.Getter[allocation.RulesForm]) h.Node) h.Node {
	return design.Load(ctx, design.LoadOpts[allocation.RulesForm]{Data: design.Read(ctx, p.area.Rules), Lines: 6, View: view})
}

type fieldsOf func(context.Context, *validate.TypedForm[allocation.Rules], allocation.RulesForm) []widgets.FormField[allocation.Rules]

// editRules is a form for some of the rules, as they were when it opened. A change by somebody else
// is told on saving.
func (p *page) editRules(ctx context.Context, form allocation.RulesForm, stampNow func() kernel.Stamp, fields fieldsOf) h.Node {
	return design.Editor(ctx, design.EditorOpts[allocation.Rules]{
		Initial: startRules(form), Close: p.close, SaveLabel: kit.Msg("web.allocate.rules.save"), Saved: kit.Msg("web.allocate.rules.saved"),
		Fields: func(model *validate.TypedForm[allocation.Rules]) []widgets.FormField[allocation.Rules] {
			return fields(ctx, model, form)
		},
		Save: func(ctx context.Context, rules allocation.Rules) (kernel.Receipt, error) {
			rules.Stamp = stampNow()
			return p.area.SetRules(ctx, rules)
		},
	})
}

func ruleFields(ctx context.Context, model *validate.TypedForm[allocation.Rules], form allocation.RulesForm, mixes rx.Getter[[]allocation.Mix]) []widgets.FormField[allocation.Rules] {
	accounts := make([]kit.Option, len(form.Accounts))
	for i, account := range form.Accounts {
		accounts[i] = kit.Option{Value: account.ID, Label: kit.Lit(account.Name)}
	}
	fields := []widgets.FormField[allocation.Rules]{
		mixField(ctx, model, form, mixes),
	}
	fields = append(fields, weightFields(ctx, model)...)
	return append(fields,
		design.ChoiceInput(model, widgets.Field{Name: "split", Label: kit.Msg("web.allocate.rules.split"), Help: kit.Msg("web.allocate.split.help")},
			func(r allocation.Rules) string { return string(r.Split) }, func(r *allocation.Rules, split string) { r.Split = allocation.Split(split) },
			[]kit.Option{
				{Value: string(allocation.Each), Label: splitName(allocation.Each)},
				{Value: string(allocation.Order), Label: splitName(allocation.Order)},
			}),
		design.AmountInput(model, widgets.Field{Name: "most", Label: kit.Msg("web.allocate.rules.most"), Help: kit.Msg("web.allocate.rules.mostHelp")},
			func(r allocation.Rules) *money.Money { return r.Most }, func(r *allocation.Rules, most *money.Money) { r.Most = most },
			func(allocation.Rules) string { return form.Currency }),
		design.ListInput(model, widgets.Field{Name: "neverFromIds", Label: kit.Msg("web.allocate.rules.never")},
			func(r allocation.Rules) []string { return r.NeverFromIDs }, func(r *allocation.Rules, ids []string) { r.NeverFromIDs = ids }, accounts),
	)
}

// fits names the mix that suits the household, with the reason.
func fits(ctx context.Context, form allocation.RulesForm) kit.Text {
	if form.Fits == nil {
		return kit.Text{}
	}
	mix := i18n.Str("mix", mixName(form.Fits.MixID, "").Resolve(ctx))
	switch {
	case form.Fits.Rate != nil:
		return kit.Msg("web.allocate.fits.debt", mix, i18n.Str("rate", design.RateText(*form.Fits.Rate)))
	case form.Fits.MixID == allocation.MixGoals:
		return kit.Lit(i18n.Plural(ctx, "web.allocate.fits.goals", float64(form.Fits.Count), mix, design.Count("count", form.Fits.Count)))
	}
	return kit.Lit(i18n.Plural(ctx, "web.allocate.fits.cash", float64(form.Fits.Count), mix, design.Count("count", form.Fits.Count)))
}

// around leads to what else decides: what counts as safe, and the cash that stays untouched.
func (p *page) around(ctx context.Context, form allocation.RulesForm) h.Node {
	text := kit.Msg("web.allocate.rules.keepNone")
	if form.Keep != nil {
		text = kit.Msg("web.allocate.rules.keepSome", amount("amount", *form.Keep))
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return h.P(text.Node(ctx)) },
		func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "keep-change"}, Label: kit.Msg("web.allocate.rules.keepChange"), Variant: kit.Outline, Href: keepHref}))
		},
		func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "points-change"}, Label: kit.Msg("web.allocate.points.change"), Variant: kit.Outline, OnClick: func() { p.open(openPoints) }}))
		},
	}})
}
