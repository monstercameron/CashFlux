// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	planningkernel "github.com/monstercameron/CashFlux/internal/kernel/planning"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// PlanAddFormProps configures the form for a new plan.
type PlanAddFormProps struct {
	Base   string
	OnDone func() // called to close the modal (Cancel / backdrop)
}

// planFields are the fields of the form as typed.
type planFields struct {
	id, name, months, startsWith, start, monthly, onceAmount, onceMonth, growth, returns string
}

func emptyPlan() planFields {
	return planFields{id: kernel.NewID(), months: "12", startsWith: planningkernel.StartHousehold}
}

var planFormAnswers = newViewCache[planningAnswer[planningkernel.PlanForm]](1)

// PlanAddForm is the form for a new plan. A saved plan empties the fields and leaves the form open, so
// that several can be entered in a row.
func PlanAddForm(props PlanAddFormProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	fields := ui.UseState(emptyPlan())
	problem := ui.UseState("")
	saved := ui.UseState("")
	// text returns the handler of a text field.
	text := func(set func(*planFields, string)) ui.Handler {
		return ui.UseEvent(func(value string) {
			now := fields.Get()
			set(&now, value)
			fields.Set(now)
		})
	}
	onName := text(func(f *planFields, v string) { f.name = v })
	onMonths := text(func(f *planFields, v string) { f.months = v })
	onStart := text(func(f *planFields, v string) { f.start = v })
	onMonthly := text(func(f *planFields, v string) { f.monthly = v })
	onOnceAmount := text(func(f *planFields, v string) { f.onceAmount = v })
	onOnceMonth := text(func(f *planFields, v string) { f.onceMonth = v })
	onGrowth := text(func(f *planFields, v string) { f.growth = v })
	onReturn := text(func(f *planFields, v string) { f.returns = v })
	onStartsWith := ui.UseEvent(func(e ui.Event) {
		now := fields.Get()
		now.startsWith = e.GetValue()
		fields.Set(now)
	})

	form, err := askPlanning(planFormAnswers, "", func(ctx context.Context, api planningkernel.API) (planningkernel.PlanForm, error) {
		return api.PlanForm(ctx, "")
	})
	save := ui.UseEvent(Prevent(func() {
		draft, key := planDraft(fields.Get(), form)
		said := ""
		if key != "" {
			said = uistate.T(key)
		} else {
			said = withPlanning(func(ctx context.Context, api planningkernel.API) error {
				_, err := api.AddPlan(ctx, draft)
				return err
			})
		}
		problem.Set(said)
		saved.Set("")
		if said == "" {
			saved.Set(uistate.T("plans.addedFlash", draft.Name))
			fields.Set(emptyPlan())
		}
	}))
	cancel := ui.UseEvent(Prevent(func() {
		if props.OnDone != nil {
			props.OnDone()
		}
	}))
	if err != nil {
		return Div(css.Class("plan-add-modal"), Attr("data-testid", "plan-add-form"), errText("plan-err", uistate.KernelProblem(err)))
	}

	now := fields.Get()
	number := func(label, step, value string, on ui.Handler, more ...any) ui.Node {
		args := append([]any{css.Class("field"), Type("number"), Step(step), OnInput(on), uiw.FieldValue(value)}, more...)
		return labeledField(label, Input(args...))
	}
	starts := []ui.Node{
		Option(Value(planningkernel.StartHousehold), SelectedIf(now.startsWith == planningkernel.StartHousehold), uistate.T("plans.startsHousehold")),
		Option(Value(planningkernel.StartAmount), SelectedIf(now.startsWith == planningkernel.StartAmount), uistate.T("plans.startsAmount")),
	}
	for _, account := range form.Starts {
		starts = append(starts, Option(Value(account.AccountID), SelectedIf(now.startsWith == account.AccountID), account.Name+" · "+fmtMoney(account.Balance)))
	}
	return Div(css.Class("plan-add-modal"), Attr("data-testid", "plan-add-form"), Form(css.Class("plan-add-form"), OnSubmit(save),
		P(css.Class("muted"), uistate.T("plans.hint")),
		Input(append(append([]any{css.Class("field"), Attr("id", "plan-add"), Type("text"), Attr("aria-required", "true"),
			Placeholder(uistate.T("plans.namePlaceholder")), OnInput(onName)}, errAttrs("plan-err", problem.Get())...), uiw.FieldValue(now.name))...),
		Div(css.Class("form-grid"),
			number(uistate.T("plans.horizonPlaceholder"), "1", now.months, onMonths, Attr("min", "1"), Attr("aria-required", "true")),
			labeledField(uistate.T("plans.startsWith"), Select(css.Class("field"), Attr("data-testid", "plan-starts-with"), OnChange(onStartsWith), starts)),
			If(now.startsWith == planningkernel.StartAmount,
				number(uistate.T("plans.startPlaceholder", props.Base), "0.01", now.start, onStart, Attr("data-testid", "plan-start"))),
			number(uistate.T("plans.monthlyPlaceholder", props.Base), "0.01", now.monthly, onMonthly, Attr("data-testid", "plan-monthly")),
			number(uistate.T("plans.onceAmtPlaceholder", props.Base), "0.01", now.onceAmount, onOnceAmount, Attr("data-testid", "plan-once")),
			number(uistate.T("plans.onceMonthPlaceholder"), "1", now.onceMonth, onOnceMonth, Attr("min", "1"), Attr("max", now.months), Attr("data-testid", "plan-once-month")),
			number(uistate.T("plans.growthLabel"), "0.1", now.growth, onGrowth, Attr("data-testid", "plan-growth")),
			number(uistate.T("plans.returnLabel"), "0.1", now.returns, onReturn, Attr("data-testid", "plan-return")),
		),
		P(css.Class("t-caption", tw.TextDim), uistate.T("plans.ratesNote")),
		errText("plan-err", problem.Get()),
		If(saved.Get() != "", P(ClassStr("t-caption "+tw.ColorClass("text-up")), Attr("role", "status"), saved.Get())),
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.Mt3),
			Button(css.Class("btn btn-primary"), Type("submit"), Attr("data-testid", "plan-add-save"), uistate.T("plans.add")),
			Button(css.Class("btn"), Type("button"), Attr("data-testid", "plan-add-cancel"), OnClick(cancel), uistate.T("action.cancel")),
		),
	))
}

// planDraft turns the fields into a draft. A field that cannot be read gives the wording of the problem;
// everything else the kernel checks.
func planDraft(f planFields, form planningkernel.PlanForm) (planningkernel.PlanDraft, string) {
	months, err := strconv.Atoi(strings.TrimSpace(f.months))
	if err != nil || months < 1 {
		return planningkernel.PlanDraft{}, "plans.horizonRequired"
	}
	draft := planningkernel.PlanDraft{ID: f.id, Name: f.name, StartsWith: f.startsWith, From: form.From, To: form.From.AddDate(0, months-1, 0)}
	amount, startRead := planMoney(f.start, form.Currency)
	monthly, monthlyRead := planMoney(f.monthly, form.Currency)
	once, onceRead := planMoney(f.onceAmount, form.Currency)
	if !startRead || !monthlyRead || !onceRead {
		return draft, planningkernel.ProblemAmount
	}
	draft.Amount = amount
	if monthly != nil {
		size := monthly.Abs()
		draft.Monthly, draft.Spends = &size, monthly.IsNegative()
	}
	if once != nil {
		month, err := strconv.Atoi(strings.TrimSpace(f.onceMonth))
		if err != nil || month < 1 || month > months {
			return draft, "plans.onceMonthRange"
		}
		size := once.Abs()
		draft.Once = []planningkernel.Once{{ID: f.id + "-once", Name: uistate.T("plans.onceLabel"), Amount: &size, GoesOut: once.IsNegative(), Day: form.From.AddDate(0, month-1, 0)}}
	}
	var growthRead, returnRead bool
	draft.Growth, growthRead = planPercent(f.growth)
	draft.Return, returnRead = planPercent(f.returns)
	if !growthRead || !returnRead {
		return draft, "planning.percentUnreadable"
	}
	return draft, ""
}
