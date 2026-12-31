// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func field(name, key string) widgets.Field {
	return widgets.Field{Name: name, Label: kit.Msg("web.budgets.form." + key)}
}

// only hides a field from budgets it says nothing about.
func only(m *validate.TypedForm[draft], when func(draft) bool) func(*rx.Track, func(string) string) bool {
	return func(t *rx.Track, _ func(string) string) bool { return !when(m.Value(t)) }
}

func currencyOf(d draft) string { return d.Amount.Currency }

// fields are the three things a budget needs, and behind a heading what few people ask for.
func (f budgetForm) fields(ctx context.Context, m *validate.TypedForm[draft], adds bool) []widgets.FormField[draft] {
	category, amount := field("categories", "category"), field("amount", "amount")
	category.Help, amount.Required = kit.Msg("web.budgets.form.categoryHelp"), true
	if f.goneCategory {
		category.Help = kit.Msg("web.budgets.form.categoryGone")
	}
	main := func(d draft) string { return d.Main }
	setMain := func(d *draft, v string) { d.Main = v }
	pick := design.PickInput(m, category, main, setMain, f.offered, design.Free)
	if !adds {
		category.Help = kit.Text{}
		pick = design.PickInput(m, category, main, setMain, f.offered)
		amount.Help = kit.Msg("web.budgets.form.from", i18n.Str("day", f.from))
	}
	out := []widgets.FormField[draft]{
		pick,
		design.AmountInput(m, amount, func(d draft) *money.Money { return d.Limit }, func(d *draft, v *money.Money) { d.Limit = v }, currencyOf),
		f.usualHintField(m),
		selectInput(m, field("period", "period"), func(d draft) string { return string(d.Period) }, func(d *draft, v string) { d.Period = budgets.Period(v) },
			options("period.", string(budgets.Weekly), string(budgets.EveryTwoWeeks), string(budgets.TwiceAMonth), string(budgets.Monthly), string(budgets.Quarterly), string(budgets.Yearly))),
	}
	return append(out, design.Fold(kit.Msg("web.budgets.form.more"), f.rare(ctx, m, adds)...)...)
}

// usualHintField shows the usual spending directly under Amount, with a button to apply it.
func (f budgetForm) usualHintField(m *validate.TypedForm[draft]) widgets.FormField[draft] {
	return widgets.FormField[draft]{Field: widgets.Field{
		Name: "usual.hint", Label: kit.Msg("web.budgets.form.amount"), Span: -1,
		Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node {
			type key struct {
				main, period, cur, owner string
				also, tags               string
				saving                   bool
			}
			nowKey := func(t *rx.Track) key {
				d := m.Value(t)
				return key{
					main: d.Main, period: string(d.Period), cur: d.Amount.Currency, owner: d.OwnerID,
					also: fmt.Sprint(d.Also), tags: fmt.Sprint(d.Tags), saving: d.Saving,
				}
			}
			res := design.ReadBy(ctx, nowKey, func(ctx context.Context, _ key) (*money.Money, error) { return f.usualAmount(ctx, m.Peek()) })
			hasUsual := func(t *rx.Track) bool {
				u, ok := res.Get(t)
				return ok && u != nil && u.IsPositive()
			}
			return h.If(hasUsual, func(ctx context.Context) h.Node {
				useAmount := func() {
					u, ok := res.Get(rx.Untracked())
					if !ok || u == nil {
						return
					}
					d := m.Peek()
					amount := *u
					d.Limit = &amount
					m.Store().Set(d)
				}
				return design.FieldHintRow(ctx,
					h.Span(h.Text(func(t *rx.Track) string {
						u, ok := res.Get(t)
						if !ok || u == nil {
							return ""
						}
						return i18n.T(ctx, "web.budgets.form.usual."+string(m.Value(t).Period), i18n.Str("amount", design.AmountText(*u)))
					})),
					design.Button(ctx, kit.ButtonOpts{
						Common:  kit.Common{ID: "use-usual", Size: kit.SizeSm, Attrs: []h.Item{design.FlushStart()}},
						Variant: kit.Ghost,
						Label: kit.Fn(func(t *rx.Track) string {
							u, ok := res.Get(t)
							if !ok || u == nil {
								return ""
							}
							return i18n.T(ctx, "web.budgets.form.useUsual", i18n.Str("amount", design.AmountText(*u)))
						}),
						OnClick: useAmount,
					}),
				)
			})
		},
	}}
}

func selectInput(m *validate.TypedForm[draft], f widgets.Field, get func(draft) string, set func(*draft, string), opts []kit.Option) widgets.FormField[draft] {
	f.Kind, f.Options = widgets.FieldSelect, opts
	return design.TextInput(m, f, get, set)
}

func groupHeading(name, key string, first bool) widgets.FormField[draft] {
	return widgets.FormField[draft]{Field: widgets.Field{
		Name: "group." + name, Label: kit.Msg("web.budgets.form.group." + key), Span: -1,
		Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node {
			return design.FormGroupHead(ctx, kit.Msg("web.budgets.form.group."+key), !first)
		},
	}}
}

func options(prefix string, words ...string) []kit.Option {
	out := make([]kit.Option, len(words))
	for i, word := range words {
		out[i] = kit.Option{Value: word, Label: kit.Msg("web.budgets." + prefix + word)}
	}
	return out
}

func choices(all []budgets.Choice) []kit.Option {
	out := make([]kit.Option, len(all))
	for i, choice := range all {
		out[i] = kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)}
	}
	return out
}

// offered are the categories a budget can count. Those of income are only for one that saves up.
func (f budgetForm) offered(_ context.Context, d draft) ([]kit.Option, error) {
	var out []kit.Option
	for _, choice := range f.Categories {
		if !choice.SavingOnly || d.Saving || choice.ID == d.Main {
			out = append(out, kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name), Group: kit.Lit(choice.Parent)})
		}
	}
	return out, nil
}

func (f budgetForm) rare(ctx context.Context, m *validate.TypedForm[draft], adds bool) []widgets.FormField[draft] {
	name, also := field("name", "name"), field("also", "also")
	name.Help = kit.Msg("web.budgets.form.nameHelp")
	also.Placeholder = kit.Msg("web.budgets.form.pickCategories")
	out := []widgets.FormField[draft]{
		groupHeading("counts", "counts", true),
		design.TextInput(m, name, func(d draft) string { return d.Name }, func(d *draft, v string) { d.Name = v }),
		design.ListInput(m, also, func(d draft) []string { return d.Also }, func(d *draft, v []string) { d.Also = v }, f.others()),
	}
	if len(f.Tags) > 0 {
		tags := field("tags", "tags")
		tags.Placeholder = kit.Msg("web.budgets.form.pickTags")
		out = append(out, design.ListInput(m, tags, func(d draft) []string { return d.Tags }, func(d *draft, v []string) { d.Tags = v }, words(f.Tags)))
	}
	out = append(out, design.SwitchInput(m, field("saving", "saving"), func(d draft) bool { return d.Saving }, func(d *draft, v bool) {
		d.Saving = v
		if v && d.RolloverMode == budgets.RolloverPool {
			d.RolloverMode = budgets.RolloverInherit
		}
	}))
	out = append(out, f.whose(m, adds)...)
	out = append(out, groupHeading("carry", "carry", false))
	out = append(out, f.carrying(ctx, m)...)
	out = append(out, widgets.FormField[draft]{Field: widgets.Field{
		Name: "divider.target", Label: kit.Msg("web.budgets.form.target"), Span: -1,
		Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node {
			return design.FormGroupHead(ctx, kit.Text{}, true)
		},
	}})
	out = append(out, f.target(m)...)
	formula, note := field("formulaName", "formula"), field("note", "note")
	formula.Help = kit.Msg("web.budgets.form.formulaHelp")
	note.Kind = widgets.FieldTextarea
	methods := append([]kit.Option{{Value: "", Label: kit.Msg("web.budgets.form.methodSame")}},
		methodOptions(string(budgets.Simple), string(budgets.ZeroBased), string(budgets.Envelope))...)
	out = append(out,
		groupHeading("rest", "rest", false),
		design.ChoiceInput(m, field("method", "method"), func(d draft) string { return string(d.Method) }, func(d *draft, v string) { d.Method = budgets.Method(v) }, methods),
		design.TextInput(m, formula, func(d draft) string { return d.FormulaName }, func(d *draft, v string) { d.FormulaName = v }),
		design.TextInput(m, note, func(d draft) string { return d.Note }, func(d *draft, v string) { d.Note = v }))
	own := make([]design.CustomField, len(f.Fields))
	for i, custom := range f.Fields {
		own[i] = design.CustomField{Key: custom.Key, Label: custom.Label, Kind: string(custom.Type), Options: custom.Options, Required: custom.Required}
	}
	return append(out, design.CustomInputs(m, own, func(d draft) map[string]any { return d.Custom }, func(d *draft, v map[string]any) { d.Custom = v })...)
}

func (f budgetForm) whose(m *validate.TypedForm[draft], adds bool) []widgets.FormField[draft] {
	var out []widgets.FormField[draft]
	if len(f.Members) > 1 {
		shared := kit.Option{Value: budgets.Shared, Label: kit.Msg("web.budgets.form.shared")}
		out = append(out, design.ChoiceInput(m, field("owner", "owner"), func(d draft) string { return d.OwnerID }, func(d *draft, v string) { d.OwnerID = v }, append([]kit.Option{shared}, choices(f.Members)...)))
	}
	if adds && len(f.Currencies) > 1 {
		setCurrency := func(d *draft, v string) {
			d.Amount.Currency = v
		}
		if len(f.Currencies) > 4 {
			out = append(out, selectInput(m, field("currency", "currency"), currencyOf, setCurrency, words(f.Currencies)))
		} else {
			out = append(out, design.ChoiceInput(m, field("currency", "currency"), currencyOf, setCurrency, words(f.Currencies)))
		}
	}
	if len(out) == 0 {
		return nil
	}
	if len(out) == 1 {
		return out
	}
	divider := widgets.FormField[draft]{Field: widgets.Field{
		Name: "divider.whose", Label: kit.Msg("web.budgets.form.group.whose"), Span: -1,
		Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node {
			return design.FormGroupHead(ctx, kit.Text{}, true)
		},
	}}
	return append([]widgets.FormField[draft]{divider}, out...)
}

// others are the categories a budget can count besides the main one.
func (f budgetForm) others() []kit.Option {
	out := make([]kit.Option, len(f.Categories))
	for i, choice := range f.Categories {
		out[i] = kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name), Group: kit.Lit(choice.Parent)}
	}
	return out
}

func words(all []string) []kit.Option {
	out := make([]kit.Option, len(all))
	for i, word := range all {
		out[i] = kit.Option{Value: word, Label: kit.Lit(word)}
	}
	return out
}

func effectiveRolloverMode(d draft, household budgets.Method) budgets.RolloverMode {
	if d.RolloverMode != budgets.RolloverInherit {
		return d.RolloverMode
	}
	if d.CarryOver || cmp.Or(d.Method, household) == budgets.Envelope {
		return budgets.RolloverCategory
	}
	return budgets.RolloverReset
}

func (f budgetForm) carrying(ctx context.Context, m *validate.TypedForm[draft]) []widgets.FormField[draft] {
	most := field("carryPeriods", "carryMax")
	most.Help = kit.Msg("web.budgets.form.carryMaxHelp")
	most.Validate = func(text string, _ func(string) string) kit.Text {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			return kit.Text{}
		}
		if n, err := strconv.Atoi(trimmed); err != nil || n < 1 {
			return kit.Msg("web.budgets.form.carryMaxMin")
		}
		return kit.Text{}
	}
	most.Hidden = only(m, func(d draft) bool { return effectiveRolloverMode(d, f.method) == budgets.RolloverCategory })
	poolDesc := kit.Fn(func(t *rx.Track) string {
		if m.Value(t).OwnerID != budgets.Shared {
			return i18n.T(ctx, "web.budgets.form.rollover.poolOwnerHelp")
		}
		return i18n.T(ctx, "web.budgets.form.rollover.poolHelp")
	})
	rolloverOpts := []kit.Option{
		{Value: string(budgets.RolloverReset), Label: kit.Msg("web.budgets.form.rollover.reset"), Description: kit.Msg("web.budgets.form.rollover.resetHelp")},
		{Value: string(budgets.RolloverCategory), Label: kit.Msg("web.budgets.form.rollover.category"), Description: kit.Msg("web.budgets.form.rollover.categoryHelp")},
		{Value: string(budgets.RolloverPool), Label: kit.Msg("web.budgets.form.rollover.pool"), Description: poolDesc},
	}
	return []widgets.FormField[draft]{
		design.ChoiceInput(m, field("rolloverMode", "rollover"), func(d draft) string {
			return string(effectiveRolloverMode(d, f.method))
		}, func(d *draft, v string) {
			d.RolloverMode = budgets.RolloverMode(v)
			d.CarryOver = d.RolloverMode == budgets.RolloverCategory
			if d.RolloverMode != budgets.RolloverCategory {
				d.CarryPeriods = 0
			}
		}, rolloverOpts),
		design.NumberInput(m, most, func(d draft) *int {
			if d.CarryPeriods == 0 {
				return nil // no limit
			}
			return &d.CarryPeriods
		}, func(d *draft, v *int) {
			if d.CarryPeriods = 0; v != nil {
				d.CarryPeriods = *v
			}
		}),
	}
}

func (f budgetForm) target(m *validate.TypedForm[draft]) []widgets.FormField[draft] {
	kind := func(want budgets.TargetKind) func(draft) bool {
		return func(d draft) bool { return d.Target.Kind == want }
	}
	targetOpts := []kit.Option{{Value: "", Label: kit.Msg("web.budgets.target.none")}}
	for _, value := range []string{string(budgets.RefillTo), string(budgets.SetAside), string(budgets.ByDate)} {
		targetOpts = append(targetOpts, kit.Option{
			Value:       value,
			Label:       kit.Msg("web.budgets.target." + value),
			Description: kit.Msg("web.budgets.target." + value + ".help"),
		})
	}
	amount, day, goal := field("targetAmount", "targetAmount"), field("targetDate", "targetDate"), field("goal", "goal")
	amount.Hidden = only(m, func(d draft) bool { return d.Target.Kind != budgets.NoTarget && d.Target.GoalID == "" })
	day.Hidden = only(m, func(d draft) bool { return d.Target.Kind == budgets.ByDate && d.Target.GoalID == "" })
	goal.Hidden = only(m, kind(budgets.ByDate))
	return []widgets.FormField[draft]{
		design.ChoiceInput(m, field("target", "target"), func(d draft) string { return string(d.Target.Kind) }, func(d *draft, v string) {
			d.Target.Kind = budgets.TargetKind(v)
			if d.Target.Kind != budgets.ByDate {
				d.Target.GoalID = ""
			}
		}, targetOpts),
		design.ChoiceInput(m, goal, func(d draft) string { return d.Target.GoalID }, func(d *draft, v string) { d.Target.GoalID = v },
			append([]kit.Option{{Value: "", Label: kit.Msg("web.budgets.form.noGoal")}}, choices(f.Goals)...)),
		design.AmountInput(m, amount, func(d draft) *money.Money {
			if d.Target.Amount.IsZero() {
				return nil
			}
			return &d.Target.Amount
		}, func(d *draft, v *money.Money) {
			if d.Target.Amount = (money.Money{}); v != nil {
				d.Target.Amount = *v
			}
		}, currencyOf),
		design.DayInput(m, day, func(d draft) time.Time { return d.Target.Date }, func(d *draft, v time.Time) { d.Target.Date = v }),
	}
}
