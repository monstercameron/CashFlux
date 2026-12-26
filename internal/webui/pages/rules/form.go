// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// draft is a rule in its form. The tags are one text there, so that a comma can be typed.
type draft struct {
	rules.Draft
	TagLine string
}

func draftOf(form rules.Form) draft {
	return draft{form.Draft, strings.Join(form.Draft.Tags, ", ")}
}

// filledIn is the rule the form describes.
func (d draft) filledIn() rules.Draft {
	out := d.Draft
	out.Tags = nil
	for _, tag := range strings.Split(d.TagLine, ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			out.Tags = append(out.Tags, tag)
		}
	}
	return out
}

// adding is the form for a new rule.
func (p *page) adding(ctx context.Context, form rules.Form) h.Node {
	form.Draft.ID = kernel.NewID()
	tryOut := p.trial()
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: draftOf(form), Fields: ruleForm{form, tryOut}.fields(ctx), Close: p.close,
		Save: func(ctx context.Context, d draft) (kernel.Receipt, error) { return p.area.Add(ctx, d.filledIn()) },
		Says: tryOut.rule, SaveLabel: kit.Msg("web.rules.form.add"), Saved: kit.Msg("web.rules.did.add"),
	})
}

// editing is the form for a rule that exists. It leads back to the rule.
func (p *page) editing(ctx context.Context, form rules.Form) h.Node {
	id, tryOut := form.Draft.ID, p.trial()
	save := func(ctx context.Context, d draft) (kernel.Receipt, error) { return p.area.Edit(ctx, d.filledIn()) }
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: draftOf(form), Fields: ruleForm{form, tryOut}.fields(ctx), Save: save,
		Reload: func(ctx context.Context) (draft, func(context.Context, draft) (kernel.Receipt, error), error) {
			newest, err := p.area.Form(ctx, rules.Seed{RuleID: id})
			return draftOf(newest), save, err
		},
		Says: tryOut.rule, SaveLabel: kit.Msg("web.rules.form.save"), Saved: kit.Msg("web.rules.did.save"),
		Close: func() { p.open(panel{verb: openVerb, id: id}) },
	})
}

// ruleForm is the form for one rule, with what there is to choose from.
type ruleForm struct {
	rules.Form
	trial trial
}

// inputs are the fields of the form for one record.
type inputs = []widgets.FormField[draft]

func (f ruleForm) fields(ctx context.Context) func(*validate.TypedForm[draft]) inputs {
	return func(m *validate.TypedForm[draft]) inputs {
		out := inputs{design.PickInput(m,
			widgets.Field{Name: "text", Label: kit.Msg("web.rules.form.text"), Help: kit.Msg("web.rules.form.textHelp")},
			func(d draft) string { return d.Text }, func(d *draft, v string) { d.Text = v }, texts[draft](f.Merchants), design.Free)}
		out = append(out, design.Fold(kit.Msg("web.rules.form.only"), f.limits(ctx, m)...)...)
		out = append(out, design.PickInput(m,
			widgets.Field{Name: "category", Label: kit.Msg("web.rules.form.category"), Help: kit.Msg("web.rules.form.categoryHelp")},
			func(d draft) string { return d.Category }, func(d *draft, v string) { d.Category = v }, f.categories, design.Free))
		out = append(out, design.Fold(kit.Msg("web.rules.form.also"), f.effects(ctx, m)...)...)
		leave := kit.Option{Value: string(rules.Leave), Label: kit.Msg("web.rules.past.leave")}
		return append(out, design.ChoiceInput(m,
			widgets.Field{Name: "past", Label: kit.Msg("web.rules.past"), Help: kit.Msg("web.rules.past.alone")},
			func(d draft) string { return string(d.Past) }, func(d *draft, v string) { d.Past = rules.How(v) }, append([]kit.Option{leave}, ways()...)), triedField[draft](f.trial))
	}
}

func field(name string) widgets.Field {
	return widgets.Field{Name: name, Label: kit.Msg("web.rules.form." + name)}
}

// limits are the fields under "Only when".
func (f ruleForm) limits(ctx context.Context, m *validate.TypedForm[draft]) inputs {
	in := func(d draft) string { return d.Currency }
	out := inputs{
		design.ChoiceInput(m, field("flow"),
			func(d draft) string { return string(d.Flow) }, func(d *draft, v string) { d.Flow = rules.Flow(v) },
			[]kit.Option{
				{Value: string(rules.EitherWay), Label: kit.Msg("web.rules.form.either")},
				{Value: string(rules.GoingOut), Label: kit.Msg("web.rules.rule.out")},
				{Value: string(rules.ComingIn), Label: kit.Msg("web.rules.rule.in")},
			}),
		design.AmountInput(m, field("from"),
			func(d draft) *money.Money { return d.From }, func(d *draft, v *money.Money) { d.From = v }, in),
		design.AmountInput(m, field("to"),
			func(d draft) *money.Money { return d.To }, func(d *draft, v *money.Money) { d.To = v }, in),
	}
	if len(f.Currencies) > 1 {
		currencies := make([]kit.Option, len(f.Currencies))
		for i, code := range f.Currencies {
			currencies[i] = kit.Option{Value: code, Label: kit.Lit(code)}
		}
		out = append(out, alwaysChoiceInput(m, field("currency"), in, func(d *draft, v string) { d.Currency = v }, currencies))
	}
	out = append(out,
		design.PickInput(m, field("account"),
			func(d draft) string { return d.AccountID }, func(d *draft, v string) { d.AccountID = v }, records(f.Accounts)),
		design.DayInput(m, field("firstDay"),
			func(d draft) time.Time { return d.FirstDay }, func(d *draft, v time.Time) { d.FirstDay = v }),
		design.DayInput(m, field("lastDay"),
			func(d draft) time.Time { return d.LastDay }, func(d *draft, v time.Time) { d.LastDay = v }),
		design.SwitchInput(m, field("exact"),
			func(d draft) bool { return d.Exact }, func(d *draft, v bool) { d.Exact = v }))
	if len(f.Kept) > 0 {
		kept := make([]kit.Option, len(f.Kept))
		for i, limit := range f.Kept {
			kept[i] = kit.Option{Value: limit.ID, Label: kit.Lit(keptText(ctx, limit))}
		}
		out = append(out, design.ListInput(m, field("kept"),
			func(d draft) []string { return d.Kept }, func(d *draft, v []string) { d.Kept = v }, kept))
	}
	return out
}

// effects are the fields under "And also".
func (f ruleForm) effects(ctx context.Context, m *validate.TypedForm[draft]) inputs {
	tags := field("tags")
	tags.Help = kit.Msg("web.rules.form.tagsHelp")
	out := inputs{
		design.TextInput(m, tags, func(d draft) string { return d.TagLine }, func(d *draft, v string) { d.TagLine = v }),
		design.TextInput(m, field("rename"), func(d draft) string { return d.Rename }, func(d *draft, v string) { d.Rename = v }),
	}
	if len(f.Members) > 1 {
		members := append([]kit.Option{{Label: kit.Msg("web.rules.form.nobody")}}, choices(ctx, f.Members)...)
		out = append(out, design.ChoiceInput(m, field("member"),
			func(d draft) string { return d.MemberID }, func(d *draft, v string) { d.MemberID = v }, members))
	}
	return append(out,
		design.PickInput(m, field("pays"),
			func(d draft) string { return d.PaysID }, func(d *draft, v string) { d.PaysID = v }, records(f.Accounts)),
		design.SwitchInput(m, field("reviewed"),
			func(d draft) bool { return d.Reviewed }, func(d *draft, v bool) { d.Reviewed = v }),
		design.SwitchInput(m, field("leaveOut"),
			func(d draft) bool { return d.LeaveOut }, func(d *draft, v bool) { d.LeaveOut = v }))
}

// alwaysChoiceInput renders radios for up to four options and a select without an empty
// placeholder for five or more, because a currency is always selected.
func alwaysChoiceInput[T any](m *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string), opts []kit.Option) widgets.FormField[T] {
	if len(opts) <= 4 {
		return design.ChoiceInput(m, field, get, set, opts)
	}
	field.Kind, field.Options = widgets.FieldSelect, opts
	return design.TextInput(m, field, get, set)
}

// records offers records to search in.
func records(from []rules.Choice) func(context.Context, draft) ([]kit.Option, error) {
	return func(ctx context.Context, _ draft) ([]kit.Option, error) { return choices(ctx, from), nil }
}

// categories are those for spending and for income, the ones for the direction of the rule first.
func (f ruleForm) categories(_ context.Context, d draft) ([]kit.Option, error) {
	const income = "income"
	of := map[bool][]kit.Option{}
	for _, category := range f.Categories {
		comesIn := string(category.Kind) == income
		group := kit.Msg("web.rules.form.spending")
		if comesIn {
			group = kit.Msg("web.rules.form.income")
		}
		of[comesIn] = append(of[comesIn], kit.Option{Value: category.ID, Label: kit.Lit(category.Path), Group: group})
	}
	first := d.Flow == rules.ComingIn
	return append(of[first], of[!first]...), nil
}
