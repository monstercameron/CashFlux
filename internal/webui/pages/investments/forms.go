// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// dividend is a payment as filled in on the form. Its amount is empty until somebody types one.
type dividend struct {
	ID         string
	Amount     *money.Money
	Day        time.Time
	CategoryID string
	Note       string
}

// income records what a holding paid out. It is the only form here that changes a balance, and says so.
func (p *page) income(ctx context.Context, held investments.Holding) h.Node {
	name := design.Named("name", held.Name)
	code := held.Paid.Year.Currency // a dividend is paid into the account
	about := design.Say("web.investments.income.says", design.Word("account", held.Account))
	options := make([]kit.Option, len(held.Paid.Categories))
	for i, c := range held.Paid.Categories {
		options[i] = kit.Option{Value: c.ID, Label: kit.Lit(c.Name)}
	}
	return explained(ctx, about, func(ctx context.Context) h.Node {
		o := design.EditorOpts[dividend]{
			Initial: dividend{ID: kernel.NewID(), Day: held.Today, CategoryID: held.Paid.LastCategoryID}, Close: p.close,
			SaveLabel: kit.Msg("web.investments.income.save"), Saved: kit.Msg("web.investments.income.saved"),
			Save: func(ctx context.Context, d dividend) (kernel.Receipt, error) {
				income := investments.Income{ID: d.ID, HoldingID: held.ID, Day: d.Day, CategoryID: d.CategoryID, Note: d.Note, Amount: amountOr(d.Amount, code)}
				income.Description = i18n.T(ctx, "web.investments.income.entry", name)
				return p.area.RecordIncome(ctx, income)
			},
			Fields: func(m *validate.TypedForm[dividend]) []widgets.FormField[dividend] {
				return []widgets.FormField[dividend]{
					design.AmountInput(m, widgets.Field{Name: "amount", Label: kit.Msg("web.investments.form.amount"), Required: true},
						func(d dividend) *money.Money { return d.Amount }, func(d *dividend, v *money.Money) { d.Amount = v }, func(dividend) string { return code }),
					design.DayInput(m, widgets.Field{Name: "day", Label: kit.Msg("web.investments.form.day"), Required: true},
						func(d dividend) time.Time { return d.Day }, func(d *dividend, v time.Time) { d.Day = v }),
					design.PickInput(m, widgets.Field{Name: "category", Label: kit.Msg("web.investments.form.category"), Required: true},
						func(d dividend) string { return d.CategoryID }, func(d *dividend, v string) { d.CategoryID = v },
						func(context.Context, dividend) ([]kit.Option, error) { return options, nil }),
					design.TextInput(m, widgets.Field{Name: "note", Label: kit.Msg("web.investments.form.note")},
						func(d dividend) string { return d.Note }, func(d *dividend, v string) { d.Note = v }),
				}
			},
		}
		if len(held.Paid.Categories) == 0 {
			o.Links = []widgets.Action{{ID: "category", Label: kit.Msg("web.investments.form.newCategory"), Href: "/categories?open=new"}}
		}
		return design.Editor(ctx, o)
	})
}

// explained is a form under a sentence on what it does.
func explained(ctx context.Context, about design.Sentence, form func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return says(ctx, rx.Const([]design.Sentence{about})) }, form,
	}})
}

// moneyOf is the currency a holding is in, which can be another one than that of its account.
func moneyOf(held investments.Holding) string {
	switch {
	case held.Currency != "":
		return held.Currency
	case held.Cost != nil:
		return held.Cost.Currency
	case held.Price != nil:
		return held.Price.Currency
	}
	return held.Paid.Year.Currency
}

// targets is how the household wants its investments to be divided.
func (p *page) targets(ctx context.Context) h.Node {
	mix := p.data.Peek().Mix
	o := design.EditorOpts[[]investments.Target]{
		Initial: mix.Targets, Stored: true, Close: p.close,
		SaveLabel: kit.Msg("web.investments.targets.save"), Saved: kit.Msg("web.investments.targets.saved"),
		Save: func(ctx context.Context, targets []investments.Target) (kernel.Receipt, error) {
			return p.area.SetTargets(ctx, targets)
		},
		Fields: func(m *validate.TypedForm[[]investments.Target]) []widgets.FormField[[]investments.Target] {
			fields := make([]widgets.FormField[[]investments.Target], len(mix.Targets))
			for i, target := range mix.Targets {
				fields[i] = design.PercentInput(m, widgets.Field{Name: "targets-" + string(target.Class), Label: kit.Msg(classKey(target.Class)), Validate: validateTargetPercent},
					func(all []investments.Target) *int { return all[i].Percent },
					func(all *[]investments.Target, v *int) {
						*all = slices.Clone(*all) // the form compares it with the one it opened with
						(*all)[i].Percent = v
					})
			}
			return fields
		},
	}
	if mix.HasTargets {
		o.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetTargets(ctx, nil) }
		o.RemoveLabel, o.Removed = kit.Msg("web.investments.targets.remove"), kit.Msg("web.investments.targets.removed")
	}
	return explained(ctx, design.Say("web.investments.targets.says"), func(ctx context.Context) h.Node { return design.Editor(ctx, o) })
}

func validateTargetPercent(text string, _ func(string) string) kit.Text {
	if strings.TrimSpace(text) == "" {
		return kit.Text{}
	}
	cleaned := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), "%"))
	if minor, err := money.ParseMinor(cleaned, 2); err == nil && (minor < 0 || minor > investments.WholePercent) {
		return kit.Msg("web.investments.targets.percentRange")
	}
	return kit.Text{}
}
