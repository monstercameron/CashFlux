// SPDX-License-Identifier: MIT

package studio

import (
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// actionKinds is what a workflow can do. The last three are for the transaction that starts it.
var actionKinds = []workflows.ActionKind{
	workflows.ActionCreateTask, workflows.ActionNotify, workflows.ActionTransfer, workflows.ActionPostRecurring, workflows.ActionApplyRules,
	workflows.ActionFlagBudgetOver, workflows.ActionAgentRun, workflows.ActionSetCategory, workflows.ActionAddTag, workflows.ActionFlagReview,
}

// mostActions is how many things one workflow does at most in the form.
const mostActions = 10

// actionFields ask for what a workflow does, one after the other, each with the fields of its kind.
func actionFields(model flowModel, form workflows.Form, kinds []workflows.ActionKind, most int) flowField {
	return design.EntriesInput(model, widgets.Field{Name: "actions", Label: kit.Msg("web.studio.flow.actions"), Required: true},
		func(d workflows.Draft) []workflows.Action { return d.Actions }, func(d *workflows.Draft, v []workflows.Action) { d.Actions = v },
		func() workflows.Action { return workflows.Action{Kind: kinds[0]} },
		func(one *validate.TypedForm[workflows.Action]) []widgets.FormField[workflows.Action] {
			return oneAction(one, form, kinds)
		},
		design.EntriesOpts[workflows.Action]{Add: kit.Msg("web.studio.flow.actions.add"), Min: 1, Max: most, Move: most > 1})
}

func oneAction(model *validate.TypedForm[workflows.Action], form workflows.Form, kinds []workflows.ActionKind) []widgets.FormField[workflows.Action] {
	type action = workflows.Action
	only := func(kinds ...workflows.ActionKind) func(*rx.Track, func(string) string) bool {
		return func(t *rx.Track, _ func(string) string) bool { return !slices.Contains(kinds, model.Value(t).Kind) }
	}
	records := func(all []workflows.Choice, chosen string) []kit.Option {
		out := []kit.Option{{Label: kit.Msg("web.studio.flow.choose")}}
		if chosen != "" && !slices.ContainsFunc(all, func(c workflows.Choice) bool { return c.ID == chosen }) {
			out = append(out, kit.Option{Value: chosen, Label: kit.Msg("web.studio.any.deleted")})
		}
		for _, one := range all {
			out = append(out, kit.Option{Value: one.ID, Label: kit.Lit(one.Name)})
		}
		return out
	}
	text := func(name string, field widgets.Field, get func(action) string, set func(*action, string)) widgets.FormField[action] {
		field.Name, field.Label = name, kit.Msg("web.studio.flow.field."+name)
		return design.TextInput(model, field, get, set)
	}
	first := model.Peek()
	currency := func(a action) string {
		if at := slices.IndexFunc(form.Accounts, func(c workflows.Choice) bool { return c.ID == a.FromAccountID }); at >= 0 {
			return form.Accounts[at].Currency
		}
		return form.Currency
	}
	figures := kit.Msg("web.studio.flow.field.figures", i18n.Str("example", "{{liquid_cash}}"))
	moves := only(workflows.ActionTransfer, workflows.ActionRoundUp)
	var fields []widgets.FormField[action]
	if len(kinds) > 1 {
		fields = append(fields, design.ChoiceInput(model, widgets.Field{Name: "kind", Label: kit.Msg("web.studio.flow.field.kind")},
			func(a action) string { return string(a.Kind) }, func(a *action, v string) { a.Kind = workflows.ActionKind(v) }, options("web.studio.flow.kind.", kinds...)))
	}
	return append(fields,
		text("title", widgets.Field{Required: true, Help: figures, Hidden: only(workflows.ActionCreateTask)},
			func(a action) string { return a.Title }, func(a *action, v string) { a.Title = v }),
		text("notes", widgets.Field{Hidden: only(workflows.ActionCreateTask)},
			func(a action) string { return a.Notes }, func(a *action, v string) { a.Notes = v }),
		text("text", widgets.Field{Required: true, Help: figures, Hidden: only(workflows.ActionNotify, workflows.ActionAgentRun)},
			func(a action) string { return a.Text }, func(a *action, v string) { a.Text = v }),
		text("tag", widgets.Field{Required: true, Hidden: only(workflows.ActionAddTag)},
			func(a action) string { return a.Tag }, func(a *action, v string) { a.Tag = v }),
		design.ChoiceInput(model, widgets.Field{Name: "categoryId", Label: kit.Msg("web.studio.field.category"), Required: true, Hidden: only(workflows.ActionSetCategory)},
			func(a action) string { return a.CategoryID }, func(a *action, v string) { a.CategoryID = v }, records(form.Categories, first.CategoryID)),
		design.ChoiceInput(model, widgets.Field{Name: "fromAccountId", Label: kit.Msg("web.studio.flow.field.from"), Required: true, Hidden: moves},
			func(a action) string { return a.FromAccountID },
			func(a *action, v string) {
				a.FromAccountID = v
				if a.Amount != nil && a.Amount.Currency != currency(*a) {
					a.Amount = nil // it was typed in the currency of the other account
				}
			}, records(form.Accounts, first.FromAccountID)),
		design.ChoiceInput(model, widgets.Field{Name: "toAccountId", Label: kit.Msg("web.studio.flow.field.to"), Required: true, Hidden: moves},
			func(a action) string { return a.ToAccountID }, func(a *action, v string) { a.ToAccountID = v }, records(form.Accounts, first.ToAccountID)),
		design.AmountInput(model, widgets.Field{Name: "amount", Label: kit.Msg("web.studio.flow.field.amount"), Required: true, Hidden: only(workflows.ActionTransfer)},
			func(a action) *money.Money { return a.Amount }, func(a *action, v *money.Money) { a.Amount = v }, currency),
		design.ChoiceInput(model, widgets.Field{Name: "step", Label: kit.Msg("web.studio.flow.field.step"), Hidden: only(workflows.ActionRoundUp)},
			func(a action) string { return strconv.Itoa(a.Step) }, func(a *action, v string) { a.Step, _ = strconv.Atoi(v) }, numbers("web.studio.flow.step", first.Step, 1, 5, 10)),
	)
}
