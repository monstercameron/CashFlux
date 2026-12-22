// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"log/slog"

	"github.com/monstercameron/CashFlux/internal/kernel"
	budgetkernel "github.com/monstercameron/CashFlux/internal/kernel/budgets"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// sweep_card.go shows what the last month left over and lets the person move it to a goal, and holds
// the dialog with the rule for it. The kernel's budgets area does the work.

// budgetCountPhrase renders "1 budget" / "N budgets".
func sweepBudgetCountPhrase(n int) string {
	if n == 1 {
		return uistate.T("sweep.budgetsOne")
	}
	return uistate.T("sweep.budgetsMany", n)
}

// budgetsSweepCard offers to move last month's leftover to the goal, once a month and only when
// there is something to move. Its own component so its hooks stay at a stable render position.
func budgetsSweepCard(_ struct{}) ui.Node {
	_ = uistate.UseDataRevision().Get()
	_ = uistate.UseActiveScope().Get()
	memberID := uistate.ActiveMemberFromScope()
	var now budgetkernel.Leftover
	var goalName string
	nav := router.UseNavigate()
	onDismiss := ui.UseEvent(func() {
		runBudgetsNoticed(func(ctx context.Context, api budgetkernel.API) (kernel.Receipt, error) {
			return api.SkipLeftover(ctx, memberID, now.Month)
		})
	})
	onSweep := ui.UseEvent(func() {
		receipt, ok := runBudgetsNoticed(func(ctx context.Context, api budgetkernel.API) (kernel.Receipt, error) {
			return api.MoveLeftover(ctx, budgetkernel.MoveLeftover{MemberID: memberID, Month: now.Month, Amount: now.Amount})
		})
		if ok {
			uistate.PostKernelUndo(uistate.T("sweep.done", fmtMoney(now.Amount), goalName), receipt)
		}
	})
	onReview := ui.UseEvent(func() { nav.Navigate(uistate.RoutePath("/goals")) })
	reviewOnClick := OnClick(onReview)
	sweepOnClick := OnClick(onSweep)
	dismissOnClick := OnClick(onDismiss)

	host, err := uistate.Kernel()
	if err != nil {
		return Fragment()
	}
	if now, err = host.Budgets.Leftover(context.Background(), memberID); err != nil {
		return sweepHold(err)
	}
	if !now.Due {
		return Fragment()
	}
	goalName = uistate.T("sweep.fallbackGoal")
	for _, goal := range now.Goals {
		if goal.ID == now.Rule.GoalID {
			goalName = goal.Name
		}
	}
	budgets := 0
	for _, budget := range now.Budgets {
		if budget.Amount.IsPositive() {
			budgets++
		}
	}
	primary := Button(css.Class("btn btn-primary btn-sm"), Type("button"), Attr("data-testid", "sweep-approve"),
		sweepOnClick, uistate.T("sweep.sweepAction", fmtMoney(now.Amount), goalName))
	explanation := Fragment()
	if !now.Amount.IsPositive() {
		primary = Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "sweep-review-goals"),
			reviewOnClick, uistate.T("integrity.reviewGoals"))
		explanation = P(css.Class("t-caption", tw.TextDim), uistate.T("sweep.blocked", goalName))
	} else if now.Amount != now.Found {
		explanation = P(css.Class("t-caption", tw.TextDim), uistate.T("sweep.capacityLimited", fmtMoney(now.Amount)))
	}
	return Div(
		css.Class("catchup-card"),
		Attr("role", "complementary"),
		Attr("data-testid", "sweep-card"),
		Attr("aria-label", uistate.T("sweep.cardTitle")),
		Div(css.Class("catchup-card-body", tw.Flex, tw.FlexCol),
			Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
				Span(css.Class("catchup-card-icon"), "🧹"),
				Div(css.Class("catchup-card-text"),
					Strong(uistate.T("sweep.cardTitle")),
					P(uistate.T("sweep.cardBody", fmtMoney(now.Found), sweepBudgetCountPhrase(budgets), goalName)),
					explanation,
				),
			),
			Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.Mt3),
				primary,
				Button(css.Class("btn btn-ghost btn-sm"), Type("button"),
					Attr("data-testid", "sweep-dismiss"), dismissOnClick,
					uistate.T("sweep.dismiss")),
			),
		),
	)
}

func sweepHold(err error) ui.Node {
	slog.Error("leftover sweep is unavailable", "err", err)
	return Div(css.Class("catchup-card"), Attr("role", "status"), Attr("data-testid", "sweep-hold"),
		Strong(uistate.T("sweep.cardTitle")), P(uistate.T("sweep.errorSafe")))
}

// budgetsSweepConfigModal renders the "Sweep leftovers" flip modal when its open
// atom is set, or Fragment() otherwise. It is rendered as a sibling of the bento
// (not inside a tile) so no tile transform breaks its centering.
func budgetsSweepConfigModal() ui.Node {
	openAtom := uistate.UseSweepConfigOpen()
	if !openAtom.Get() {
		return Fragment()
	}
	// Match the Add-budget standard: NoFooter + FlushBody so the form's .modal-scroll
	// body scrolls while its .modal-foot Save/Cancel bar stays pinned to the bottom.
	return uiw.FlipPanel(uiw.FlipPanelProps{
		Title:     uistate.T("sweep.configTitle"),
		Width:     uiw.FlipMediumW,
		Height:    uiw.FlipMediumH,
		NoFooter:  true,
		FlushBody: true,
		OnClose:   func() { openAtom.Set(false) },
		Back:      ui.CreateElement(sweepConfigForm, sweepConfigFormProps{OnDone: func() { openAtom.Set(false) }}),
	})
}

type sweepConfigFormProps struct {
	OnDone func()
}

// sweepConfigForm is the body of the dialog: on or off, which budgets take part, and the goal.
// Nothing is saved before Save.
func sweepConfigForm(props sweepConfigFormProps) ui.Node {
	host, err := uistate.Kernel()
	if err != nil {
		return Fragment()
	}
	now, err := host.Budgets.Leftover(context.Background(), "")
	if err != nil {
		return sweepHold(err)
	}
	return ui.CreateElement(sweepConfigFormReady, sweepConfigFormReadyProps{Props: props, Now: now})
}

type sweepConfigFormReadyProps struct {
	Props sweepConfigFormProps
	Now   budgetkernel.Leftover
}

func sweepConfigFormReady(ready sweepConfigFormReadyProps) ui.Node {
	props, now := ready.Props, ready.Now
	_ = uistate.UseDataRevision().Get()

	enabled := ui.UseState(now.Rule.On)
	goalID := ui.UseState(now.Rule.GoalID)
	// Selected budgets held as a set; seed from the saved config.
	seed := map[string]bool{}
	for _, id := range now.Rule.BudgetIDs {
		seed[id] = true
	}
	selected := ui.UseState(seed)

	onToggleEnabled := ui.UseEvent(func() { enabled.Set(!enabled.Get()) })
	errMsg := ui.UseState("")

	onSave := ui.UseEvent(Prevent(func() {
		rule := budgetkernel.LeftoverRule{On: enabled.Get(), GoalID: goalID.Get()}
		for _, b := range now.Budgets {
			if selected.Get()[b.ID] {
				rule.BudgetIDs = append(rule.BudgetIDs, b.ID)
			}
		}
		if _, err := runBudgets(func(ctx context.Context, api budgetkernel.API) (kernel.Receipt, error) {
			return api.SetLeftoverRule(ctx, rule)
		}); err != nil {
			errMsg.Set(uistate.KernelProblem(err))
			return
		}
		if props.OnDone != nil {
			props.OnDone()
		}
	}))
	onCancel := ui.UseEvent(func() {
		if props.OnDone != nil {
			props.OnDone()
		}
	})
	toggleEnabledOnChange := OnChange(onToggleEnabled)
	saveOnSubmit := OnSubmit(onSave)
	cancelOnClick := OnClick(onCancel)

	// Budget checkbox rows — each its own component (no On* in a loop). They sit in a
	// bordered inset list so the participation choices read as one aligned group.
	var budgetRows ui.Node
	if len(now.Budgets) == 0 {
		budgetRows = P(css.Class("t-caption", tw.TextDim), uistate.T("sweep.configNoBudgets"))
	} else {
		rows := make([]ui.Node, 0, len(now.Budgets))
		for _, b := range now.Budgets {
			bid, reason := b.ID, ""
			if b.Excluded != "" {
				reason = uistate.T(b.Excluded)
			}
			rows = append(rows, ui.CreateElement(sweepBudgetCheckRow, sweepBudgetRowProps{
				ID: bid, Name: b.Name, Checked: selected.Get()[bid] && reason == "", Disabled: reason != "", Reason: reason,
				OnToggle: func() {
					next := map[string]bool{}
					for k, v := range selected.Get() {
						next[k] = v
					}
					next[bid] = !next[bid]
					selected.Set(next)
				},
			}))
		}
		budgetRows = Div(css.Class("sweep-budgets"), rows)
	}

	// Destination goal — the standard bordered .field select (via SelectInput), matching
	// every other config modal's picker.
	var goalPicker ui.Node
	if len(now.Goals) == 0 {
		goalPicker = P(css.Class("t-caption", tw.TextDim), uistate.T("sweep.configNoGoals"))
	} else {
		opts := make([]uiw.SelectOption, 0, len(now.Goals)+1)
		opts = append(opts, uiw.SelectOption{Value: "", Label: uistate.T("sweep.configGoalNone")})
		for _, g := range now.Goals {
			opts = append(opts, uiw.SelectOption{Value: g.ID, Label: g.Name})
		}
		goalPicker = uiw.SelectInput(uiw.SelectInputProps{
			Options: opts, Selected: goalID.Get(),
			OnChange:  func(v string) { goalID.Set(v) },
			AriaLabel: uistate.T("sweep.configGoal"), TestID: "sweep-config-goal",
		})
	}

	// Standard config-modal shell (matches Add-budget): an .acct-edit-form with a
	// scrolling .modal-scroll body and a pinned .modal-foot Save/Cancel bar. The host
	// sets FlushBody so the foot stays put while the participation list scrolls.
	return Form(css.Class("acct-edit-form"), saveOnSubmit,
		Div(css.Class("modal-scroll"),
			If(errMsg.Get() != "", P(ClassStr("form-err"), Attr("role", "alert"), Attr("data-testid", "sweep-config-err"), errMsg.Get())),
			P(css.Class("t-caption", tw.TextDim), Style(map[string]string{"margin": "0"}),
				uistate.T("sweep.configIntro")),
			// Enable toggle as a standard bordered toggle row (matches the budget editor's
			// rollover row).
			Label(css.Class("field", tw.Flex, tw.ItemsCenter, tw.Gap2),
				Attr("style", "flex-wrap:nowrap;cursor:pointer"),
				Input(append([]any{css.Class("cf-check"), Type("checkbox"),
					Attr("data-testid", "sweep-config-enable"), toggleEnabledOnChange},
					checkedAttr(enabled.Get())...)...),
				Span(css.Class("t-body"), uistate.T("sweep.configEnable")),
			),
			Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
				Span(css.Class("t-caption", tw.TextDim), uistate.T("sweep.configBudgets")),
				budgetRows,
			),
			IfElse(now.CarriedAsPool,
				P(css.Class("t-caption", tw.TextDim), uistate.T("sweep.poolRolloverOff")), Fragment()),
			labeledField(uistate.T("sweep.configGoal"), goalPicker),
		),
		Div(css.Class("modal-foot"),
			Button(css.Class("btn"), Type("button"),
				Attr("data-testid", "sweep-config-cancel"), cancelOnClick, uistate.T("sweep.cancel")),
			Button(css.Class("btn btn-primary"), Type("submit"),
				Attr("data-testid", "sweep-config-save"), uistate.T("sweep.save")),
		),
	)
}

type sweepBudgetRowProps struct {
	ID       string
	Name     string
	Checked  bool
	Disabled bool
	Reason   string
	OnToggle func()
}

// sweepBudgetCheckRow is one budget's participation checkbox as its own component
// so its OnChange hook stays at a stable render position.
func sweepBudgetCheckRow(props sweepBudgetRowProps) ui.Node {
	onChange := ui.UseEvent(func() {
		if props.OnToggle != nil {
			props.OnToggle()
		}
	})
	var disabled []any
	if props.Disabled {
		disabled = append(disabled, Attr("disabled", "disabled"), Attr("aria-disabled", "true"))
	}
	inputArgs := []any{css.Class("cf-check"), Type("checkbox"), Attr("aria-label", props.Name), OnChange(onChange)}
	inputArgs = append(inputArgs, disabled...)
	inputArgs = append(inputArgs, checkedAttr(props.Checked)...)
	return Label(css.Class("sweep-check-row"),
		Attr("data-testid", "sweep-config-budget-"+props.ID),
		Input(inputArgs...),
		Span(css.Class("t-body"), props.Name, IfElse(props.Reason != "", Span(css.Class("t-caption", tw.TextDim), " — ", props.Reason), Fragment())),
	)
}
