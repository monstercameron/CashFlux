// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package screens — monthly_review.go is the guided month-end review (AG10).
//
// It is a card on the Insights tab, not a modal and not a route. That is the whole
// difference between a ritual people finish and one they close: a modal demands the
// ten minutes now, and the answer to a demand made at the wrong moment is always
// "no". A card waits, remembers where it got to, and can be walked away from
// mid-step without losing anything.
//
// Every step ends in an action or an explicit skip. Skipping is a real outcome
// here — the goal is to reach the end having DECIDED about each step, and "not this
// month" is a decision — so the close says what was left rather than implying
// everything was handled.
package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/assistantview"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/goalcoach"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/monthlyreview"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// MonthlyReviewCard renders the review, or nothing when there is nothing to
// review, when it has already been done this month, or when it was dismissed.
func MonthlyReviewCard() ui.Node {
	app := appstate.Default
	_ = uistate.UseDataRevision().Get()
	_ = uistate.UseReviewRevision().Get()
	nav := router.UseNavigate()

	onNext := func() {
		p, a := uistate.LoadReviewProgress(), reviewAvailability(appstate.Default)
		uistate.SaveReviewProgress(monthlyreview.Advance(p, a, time.Now(), false))
	}
	onSkip := func() {
		p, a := uistate.LoadReviewProgress(), reviewAvailability(appstate.Default)
		uistate.SaveReviewProgress(monthlyreview.Advance(p, a, time.Now(), true))
	}
	dismiss := ui.UseEvent(Prevent(func() {
		uistate.SaveReviewProgress(monthlyreview.Dismiss(uistate.LoadReviewProgress(), time.Now()))
	}))
	onOpenStep := func() {
		st := monthlyreview.Resolve(uistate.LoadReviewProgress(), reviewAvailability(appstate.Default), time.Now())
		nav.Navigate(uistate.RoutePath(reviewStepRoute(st.Current)))
	}

	if app == nil {
		return Fragment()
	}
	progress := uistate.LoadReviewProgress()
	avail := reviewAvailability(app)
	if !monthlyreview.ShouldOffer(progress, avail, time.Now()) {
		return Fragment()
	}
	state := monthlyreview.Resolve(progress, avail, time.Now())

	body := reviewStepBody(app, state.Current, progress, avail)
	nextLabel := uistate.T("review.next")
	if state.AtLast() {
		nextLabel = uistate.T("review.finish")
	}

	rawSteps := assistantview.BuildMonthlyReviewSteps(state)
	stepItems := make([]uiw.StepperItem, 0, len(rawSteps))
	for _, s := range rawSteps {
		st := uiw.StepUpcoming
		switch s.State {
		case "done":
			st = uiw.StepDone
		case "current":
			st = uiw.StepCurrent
		}
		stepItems = append(stepItems, uiw.StepperItem{
			Key:   s.Key,
			Label: uistate.T(s.LabelKey),
			State: st,
		})
	}

	return Div(css.Class("mrev cf-reveal"), Attr("data-testid", "monthly-review"),
		Attr("role", "region"), Attr("aria-label", uistate.T("review.title")),
		uiw.SectionHeader(uiw.SectionHeaderProps{
			Title: uistate.T(reviewStepTitleKey(state.Current)),
			Badge: uiw.Pill(uiw.PillProps{
				Label: uistate.T("review.eyebrow", reviewStepNumber(state), len(state.Steps)),
				Tone:  uiw.PillAccent,
			}),
			Actions: Button(css.Class("mrev-close"), Type("button"), Attr("data-testid", "monthly-review-dismiss"),
				Attr("aria-label", uistate.T("review.monthlyDismiss")), Title(uistate.T("review.monthlyDismiss")),
				OnClick(dismiss), uiw.Icon(icon.Close, css.Class(tw.W4, tw.H4))),
		}),
		uiw.Stepper(uiw.StepperProps{
			Steps:     stepItems,
			AriaLabel: uistate.T("insights1.stepperAria"),
			TestID:    "monthly-review-stepper",
		}),
		Div(css.Class("mrev-body"), Attr("data-testid", "monthly-review-body"), body),
		Div(css.Class("mrev-actions"),
			// The action comes first and the skip second, but the skip is a plain
			// button rather than a hidden link: a ritual that makes leaving feel
			// furtive is one people leave for good.
			If(state.Current != monthlyreview.StepClose && state.Current != monthlyreview.StepRecap,
				uiw.ActionButton(uiw.ActionButtonProps{
					Label:   uistate.T(reviewStepActionKey(state.Current)),
					TestID:  "monthly-review-open",
					Kind:    uiw.ActionPrimary,
					Class:   "btn-sm",
					OnClick: onOpenStep,
				})),
			uiw.ActionButton(uiw.ActionButtonProps{
				Label:   nextLabel,
				TestID:  "monthly-review-next",
				Kind:    uiw.ActionQuiet,
				Class:   "btn-sm",
				OnClick: onNext,
			}),
			If(state.Current != monthlyreview.StepClose && state.Current != monthlyreview.StepRecap,
				uiw.ActionButton(uiw.ActionButtonProps{
					Label:   uistate.T("review.skip"),
					TestID:  "monthly-review-skip",
					Kind:    uiw.ActionQuiet,
					Class:   "btn-ghost btn-sm",
					OnClick: onSkip,
				})),
		),
	)
}

// reviewStepNumber is the 1-based position for the "step 2 of 4" line.
func reviewStepNumber(s monthlyreview.State) int { return s.Index + 1 }

type reviewAvailMemo struct {
	avail         monthlyreview.Availability
	findingsCount int
	leftOut       []goalcoach.LeftOut
}

var reviewAvailCache = newViewCache[reviewAvailMemo](4)

func reviewAvailabilityCached(app *appstate.App) reviewAvailMemo {
	if app == nil {
		return reviewAvailMemo{}
	}
	now := time.Now()
	pr := uistate.LoadPrefs()
	settings := uistate.LoadSmartSettings()
	key := fmt.Sprintf("%s|%s|%d|%s|%v|%s|%v",
		revKey(app), now.Format("2006-01-02"), pr.WeekStartWeekday(),
		pr.PayCycleAnchor, pr.BudgetRolloverLeftover, uistate.ActiveMemberFromScope(), settings)
	return memoByRev(reviewAvailCache, key, func() reviewAvailMemo {
		findingsCount := len(runAnomalyDetectors(app, pr.WeekStartWeekday()))
		var a monthlyreview.Availability
		var leftOut []goalcoach.LeftOut
		a.HasFindings = findingsCount > 0
		for _, st := range budgetStatusesAt(app, now) {
			if budgeting.NeedsViewAttention(st) {
				a.BudgetsNeedingAttention++
			}
		}
		if reviews, err := assistantGoalCoachForCall(app, "", now); err == nil {
			a.GoalsNeedingAttention, leftOut = goalcoach.Undecided(reviews)
			a.GoalsLeftOut = len(leftOut)
		}
		return reviewAvailMemo{avail: a, findingsCount: findingsCount, leftOut: leftOut}
	})
}

// reviewAvailability works out which steps have anything in them this month.
func reviewAvailability(app *appstate.App) monthlyreview.Availability {
	return reviewAvailabilityCached(app).avail
}

// budgetStatusesAt evaluates each visible budget on its own cadence, with the
// same history, carry, boosts, refund ledger and preferences as its budget card.
func budgetStatusesAt(app *appstate.App, now time.Time) []budgeting.Status {
	if app == nil {
		return nil
	}
	pr := uistate.LoadPrefs()
	settings := app.Settings()
	base := budgetBaseCurrency(settings.BaseCurrency)
	start, end := dateutil.MonthRange(now)
	ledger := budgetLedgerForApp(app)
	input := budgeting.ViewInput{Ledger: &ledger, Transactions: ledger, Categories: app.Categories(), Recurring: app.Recurring(),
		Period: budgeting.ResolveViewPeriod(start, end, now, pr.WeekStartWeekday(), budgetPayCycleAnchor(pr.PayCycleAnchor)),
		Rates:  currency.Rates{Base: base, Rates: settings.FXRates}, Base: base, PoolRollover: pr.BudgetRolloverLeftover}
	budgets := budgeting.ViewBudgets(app.Budgets(), uistate.ActiveMemberFromScope())
	statuses := make([]budgeting.Status, 0, len(budgets))
	for _, budget := range budgets {
		statuses = append(statuses, budgeting.EvaluateViewBudget(budget, input).Status)
	}
	return statuses
}

// reviewStepBody renders what the current step has to say. Each is a couple of
// lines: the card is the doorway to the work, not the work itself, and a step that
// tries to be both ends up too big to read and too small to act in.
func reviewStepBody(app *appstate.App, step monthlyreview.Step, p monthlyreview.Progress, a monthlyreview.Availability) ui.Node {
	switch step {
	case monthlyreview.StepFindings:
		return P(uistate.T("review.findingsBody", reviewAvailabilityCached(app).findingsCount))
	case monthlyreview.StepBudgets:
		return P(uistate.T("review.budgetsBody", a.BudgetsNeedingAttention))
	case monthlyreview.StepGoals:
		return reviewGoals(a.GoalsNeedingAttention, reviewAvailabilityCached(app).leftOut)
	case monthlyreview.StepClose:
		return Fragment(
			P(monthlyreview.CloseSummary(p, a, time.Now())),
			P(css.Class("mrev-fine"), uistate.T("review.closeFine")),
		)
	default:
		return P(uistate.T("review.recapBody"))
	}
}

// reviewGoals says how many goals need a decision, and names those that nothing can be said about.
func reviewGoals(undecided int, leftOut []goalcoach.LeftOut) ui.Node {
	var lines []any
	if undecided > 0 {
		lines = append(lines, P(uistate.T("review.goalsBody", undecided)))
	}
	for _, goal := range leftOut {
		text := uistate.T("review.goalsLeftOut", goal.Name)
		if len(goal.Missing) > 0 {
			text = uistate.T("review.goalsNoRate", goal.Name, strings.Join(goal.Missing, ", "))
		}
		lines = append(lines, P(Attr("data-testid", "monthly-review-left-out"), text))
	}
	return Fragment(lines...)
}

// reviewStepRoute is where a step's work actually happens. The card never tries to
// host the work: the budgets screen is better at budgets than a card ever will be,
// and sending somebody there means they finish in the place they already know.
func reviewStepRoute(step monthlyreview.Step) string {
	switch step {
	case monthlyreview.StepFindings:
		return "/assistant"
	case monthlyreview.StepBudgets:
		return "/budgets"
	case monthlyreview.StepGoals:
		return "/goals"
	default:
		return "/insights"
	}
}

// reviewStepTitleKey and reviewStepActionKey name a step and its button.
func reviewStepTitleKey(step monthlyreview.Step) string {
	switch step {
	case monthlyreview.StepFindings:
		return "review.findingsTitle"
	case monthlyreview.StepBudgets:
		return "review.budgetsTitle"
	case monthlyreview.StepGoals:
		return "review.goalsTitle"
	case monthlyreview.StepClose:
		return "review.closeTitle"
	default:
		return "review.recapTitle"
	}
}

func reviewStepActionKey(step monthlyreview.Step) string {
	switch step {
	case monthlyreview.StepFindings:
		return "review.findingsAction"
	case monthlyreview.StepBudgets:
		return "review.budgetsAction"
	case monthlyreview.StepGoals:
		return "review.goalsAction"
	default:
		return "review.recapAction"
	}
}
