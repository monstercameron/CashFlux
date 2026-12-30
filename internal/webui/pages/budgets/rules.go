// SPDX-License-Identifier: MIT

package budgets

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// incomeDraft is what income a plan counts on, in its form.
type incomeDraft struct {
	budgets.Income
	Least, Each *money.Money // nil while the field is empty
	Over        *int
}

func incomeOf(i budgets.Income) incomeDraft {
	return incomeDraft{Income: i, Least: &i.AtLeast, Each: &i.Fixed, Over: &i.Months}
}

func (d incomeDraft) filledIn() budgets.Income {
	out := d.Income
	out.AtLeast, out.Fixed, out.Months = money.Zero(out.AtLeast.Currency), money.Zero(out.Fixed.Currency), 0
	if d.Least != nil {
		out.AtLeast = *d.Least
	}
	if d.Each != nil {
		out.Fixed = *d.Each
	}
	if d.Over != nil {
		out.Months = *d.Over
	}
	return out
}

// methodOptions returns radio options for budgeting methods with name and description separated.
func methodOptions(values ...string) []kit.Option {
	out := make([]kit.Option, len(values))
	for i, value := range values {
		out[i] = kit.Option{
			Value:       value,
			Label:       kit.Msg("web.budgets.method." + value + ".name"),
			Description: kit.Msg("web.budgets.method." + value + ".help"),
		}
	}
	return out
}

// rules is how the household budgets. The method and what happens to what is left save at once; the
// income has fields that only make sense together, so it has a button.
func (p *plan) rules(ctx context.Context) h.Node {
	open := p.follow(ctx)
	now := func(t *rx.Track) budgets.Rules { return open(t).rules }
	return stack(ctx,
		func(ctx context.Context) h.Node {
			return design.RecordAnswer(ctx, func(t *rx.Track) []design.Sentence {
				method := i18n.T(ctx, "web.budgets.method."+string(now(t).Method)+".name")
				return []design.Sentence{design.Say("web.budgets.rules.current", design.Figure("method", method, design.Plain))}
			})
		},
		func(ctx context.Context) h.Node { return p.methodSection(ctx, now) },
		func(ctx context.Context) h.Node { return p.incomeSection(ctx, now) },
		func(ctx context.Context) h.Node {
			return design.TextLink(ctx, widgets.Action{ID: "to-settings", Label: kit.Msg("web.budgets.rules.settings"), Href: "/settings"})
		})
}

func (p *plan) methodSection(ctx context.Context, now rx.Getter[budgets.Rules]) h.Node {
	saved := design.NewSaved(ctx, design.SavedOpts[string]{
		Value: func(t *rx.Track) string { return string(now(t).Method) }, Done: kit.Msg("web.budgets.rules.saved"),
		Save: func(ctx context.Context, m string) (kernel.Receipt, error) {
			return p.area.SetMethod(ctx, budgets.Method(m))
		},
	})
	sorts := func(t *rx.Track) bool { return now(t).Method == budgets.Flex }
	return design.PanelSection(ctx, kit.Msg("web.budgets.rules.method"), kit.Msg("web.budgets.rules.instant"),
		kit.RadioGroup(ctx, kit.RadioGroupOpts{
			Common: kit.Common{ID: "method", AriaLabel: kit.Msg("web.budgets.rules.method")}, Value: saved.Signal(), OnChange: saved.Change,
			Options: methodOptions(string(budgets.Simple), string(budgets.ZeroBased), string(budgets.Envelope), string(budgets.Flex)),
		}),
		h.If(sorts, func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "sort", Size: kit.SizeSm}, Variant: kit.Outline, Label: kit.Msg("web.budgets.classes.title"),
				OnClick: func() { p.open(panel{verb: openVerb, id: classesID}) },
			}))
		}),
		// An envelope keeps what is left, and with one amount no plan shares out the income.
		h.If(func(t *rx.Track) bool { return now(t).Method == budgets.Simple || now(t).Method == budgets.ZeroBased }, func(ctx context.Context) h.Node { return p.pooling(ctx, now) }),
	)
}

func (p *plan) pooling(ctx context.Context, now rx.Getter[budgets.Rules]) h.Node {
	saved := design.NewSaved(ctx, design.SavedOpts[bool]{
		Value: func(t *rx.Track) bool { return now(t).PoolLeftover }, Done: kit.Msg("web.budgets.rules.saved"), Save: p.area.SetPoolLeftover,
	})
	return kit.Switch(ctx, kit.SwitchOpts{Common: kit.Common{ID: "pool"}, Label: kit.Msg("web.budgets.rules.leftover"), On: saved.Signal(), OnChange: saved.Change})
}

func (p *plan) incomeSection(ctx context.Context, now rx.Getter[budgets.Rules]) h.Node {
	typed := func(t *rx.Track) bool { return !now(t).Income.Fixed.IsZero() }
	hasPay := func(t *rx.Track) bool {
		r := now(t)
		return (r.SuggestedPay.Amount.IsPositive() || !r.SuggestedPay.Complete()) && r.Income.Fixed.IsZero()
	}
	return design.PanelSection(ctx, kit.Msg("web.budgets.rules.income"), kit.Text{},
		h.If(hasPay, func(ctx context.Context) h.Node { return p.paySuggestion(ctx, now) }),
		design.Anew(ctx, now, func(a, b budgets.Rules) bool {
			return design.Same(a.Income, b.Income) && design.Same(a.Sources, b.Sources)
		}, p.income),
		h.If(typed, func(ctx context.Context) h.Node { return p.typedIncome(ctx, now) }),
	)
}

func (p *plan) paySuggestion(ctx context.Context, now rx.Getter[budgets.Rules]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.budgets.income.fromPay"), Plain: true, Rows: func(t *rx.Track) []design.Row {
		pay := now(t).SuggestedPay
		use := widgets.Action{ID: "use-paycheck", Label: kit.Msg("web.budgets.income.usePay"), Variant: kit.Outline, Busy: p.do.IsBusy, OnClick: func() {
			p.do.Run(design.RunOpts{
				Do: func(ctx context.Context) (kernel.Receipt, error) {
					return p.area.SetIncome(ctx, budgets.Income{Kind: budgets.FixedIncome, Fixed: pay.Amount})
				},
				Done: kit.Msg("web.budgets.rules.saved"),
			})
		}}
		var actions []widgets.Action
		if pay.Amount.IsPositive() {
			actions = append(actions, use)
		}
		return []design.Row{{
			ID: "suggested-pay", Title: i18n.T(ctx, "web.budgets.income.fromPay"), Detail: i18n.T(ctx, "web.budgets.income.fromPayDetail"),
			Total: &pay, Actions: actions,
		}}
	}})
}

func (p *plan) income(ctx context.Context, start budgets.Rules) h.Node {
	return design.Editor(ctx, design.EditorOpts[incomeDraft]{
		Initial: incomeOf(start.Income), Stored: true, Close: p.back, SaveLabel: kit.Msg("web.budgets.rules.save"), Saved: kit.Msg("web.budgets.rules.saved"),
		Fields: func(m *validate.TypedForm[incomeDraft]) []widgets.FormField[incomeDraft] {
			return incomeFields(m, start.Sources)
		},
		Save: func(ctx context.Context, d incomeDraft) (kernel.Receipt, error) {
			return p.area.SetIncome(ctx, d.filledIn())
		},
	})
}

// typedIncome shows the amount somebody typed, also while the plan counts on something else, and takes it out.
func (p *plan) typedIncome(ctx context.Context, now rx.Getter[budgets.Rules]) h.Node {
	remove := widgets.Action{ID: "remove-income", Label: kit.Msg("web.budgets.income.remove"), Variant: kit.Ghost, Busy: p.do.IsBusy, OnClick: func() {
		p.do.Run(design.RunOpts{Do: p.area.RemoveIncome, Done: kit.Msg("web.budgets.income.removed")})
	}}
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.budgets.income.typed"), Plain: true, Rows: func(t *rx.Track) []design.Row {
		income, state := now(t).Income, "web.budgets.income.kept"
		if income.Kind == budgets.FixedIncome {
			state = "web.budgets.income.counted"
		}
		return []design.Row{{ID: "typed", Title: i18n.T(ctx, "web.budgets.income.typed"), Detail: i18n.T(ctx, state),
			Total: &kernel.Total{Amount: income.Fixed}, Actions: []widgets.Action{remove}}}
	}})
}

// incomeFields are named as the kernel names them in the problems it reports.
func incomeFields(m *validate.TypedForm[incomeDraft], sources []budgets.Choice) []widgets.FormField[incomeDraft] {
	when := func(name, key string, is func(budgets.IncomeKind) bool) widgets.Field {
		return widgets.Field{Name: name, Label: kit.Msg("web.budgets.income." + key), Hidden: func(t *rx.Track, _ func(string) string) bool { return !is(m.Value(t).Kind) }}
	}
	of := func(want budgets.IncomeKind) func(budgets.IncomeKind) bool {
		return func(kind budgets.IncomeKind) bool { return kind == want }
	}
	averaged := func(kind budgets.IncomeKind) bool { return kind != budgets.FixedIncome }
	fromCats := when("categories", "from", of(budgets.IncomeFrom))
	fromCats.Placeholder = kit.Msg("web.budgets.form.pickCategories")
	return []widgets.FormField[incomeDraft]{
		design.ChoiceInput(m, widgets.Field{Name: "kind", Label: kit.Msg("web.budgets.rules.incomeKind")}, func(d incomeDraft) string { return string(d.Kind) },
			func(d *incomeDraft, v string) { d.Kind = budgets.IncomeKind(v) },
			options("income.", string(budgets.AllIncome), string(budgets.Paychecks), string(budgets.IncomeFrom), string(budgets.FixedIncome))),
		design.AmountInput(m, when("atLeast", "atLeast", of(budgets.Paychecks)), func(d incomeDraft) *money.Money { return d.Least },
			func(d *incomeDraft, v *money.Money) { d.Least = v }, func(d incomeDraft) string { return d.AtLeast.Currency }),
		design.ListInput(m, fromCats, func(d incomeDraft) []string { return d.CategoryIDs },
			func(d *incomeDraft, v []string) { d.CategoryIDs = v }, choices(sources)),
		design.AmountInput(m, when("amount", "each", of(budgets.FixedIncome)), func(d incomeDraft) *money.Money { return d.Each },
			func(d *incomeDraft, v *money.Money) { d.Each = v }, func(d incomeDraft) string { return d.Fixed.Currency }),
		design.NumberInput(m, when("months", "months", averaged), func(d incomeDraft) *int { return d.Over }, func(d *incomeDraft, v *int) { d.Over = v }),
	}
}

// classes says for each category how the method with one amount treats it. Each choice saves at once.
func (p *plan) classes(ctx context.Context) h.Node {
	open := p.follow(ctx)
	items := func(t *rx.Track) []budgets.CategoryClass { return open(t).classes }
	return stack(ctx,
		func(ctx context.Context) h.Node {
			return design.RecordAnswer(ctx, func(*rx.Track) []design.Sentence {
				return []design.Sentence{design.Say("web.budgets.classes.lead")}
			})
		},
		func(ctx context.Context) h.Node {
			return design.TreeSelectList(ctx, kit.Msg("web.budgets.classes.title"),
				h.ForSlice(items, func(c budgets.CategoryClass) budgets.CategoryClass { c.Class = ""; return c }, func(a, b budgets.CategoryClass) bool { return a == b },
					func(ctx context.Context, item rx.Read[budgets.CategoryClass], index rx.Read[int]) h.Node {
						category := item.Peek() // its key has everything but the class
						saved := design.NewSaved(ctx, design.SavedOpts[string]{
							Value: func(t *rx.Track) string { return string(item.Get(t).Class) },
							Done:  kit.Msg("web.budgets.rules.saved"),
							Save: func(ctx context.Context, class string) (kernel.Receipt, error) {
								return p.area.Classify(ctx, map[string]budgets.Class{category.ID: budgets.Class(class)})
							},
						})
						sel := kit.Select(ctx, kit.SelectOpts{
							Common:   kit.Common{Size: kit.SizeSm, AriaLabel: kit.Lit(category.Name)},
							Value:    saved.Signal(),
							OnChange: saved.Change,
							Options:  options("class.", string(budgets.Flexible), string(budgets.Fixed), string(budgets.NonMonthly)),
						})
						return design.TreeSelectRow(ctx, func(t *rx.Track) bool { return index.Get(t) == 0 }, category.ParentID != "", category.Icon, category.Name, sel)
					}))
		},
	)
}
