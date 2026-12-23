// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// planStepKey returns the copy key for a part of a step's text.
func planStepKey(plan fixplan.PlanKind, num int, suffix string) string {
	return "plan." + string(plan) + "." + strconv.Itoa(num) + "." + suffix
}

// planStatusMeta maps where a step stands (and whether it is the current one) to its pill.
func planStatusMeta(s fixplan.State, isCurrent bool) (label, cls string) {
	if isCurrent {
		return uistate.T("plan.status.now"), "is-now"
	}
	switch s {
	case fixplan.Done:
		return uistate.T("plan.status.done"), "is-done"
	case fixplan.Ask, fixplan.FindOut, fixplan.Unknown:
		return uistate.T("plan.status.ask"), "is-ask"
	default:
		return uistate.T("plan.status.todo"), "is-todo"
	}
}

// planStepRoutes are the screens where a person acts on a step.
var planStepRoutes = map[fixplan.StepKind]string{
	fixplan.Starter: "accounts", fixplan.Reserve: "accounts",
	fixplan.ExpensiveDebt: "debt", fixplan.AllDebts: "debt", fixplan.CheapDebt: "debt", fixplan.Home: "debt",
	fixplan.RothAndHealth: "investments", fixplan.Limits: "investments", fixplan.Quarter: "investments",
	fixplan.Fifteen: "investments", fixplan.Give: "investments",
}

// planLackText says what a step that cannot be judged is waiting for, and where to add it.
func planLackText(lack fixplan.Lack) (text, route string) {
	switch lack.Kind {
	case fixplan.Balance:
		return uistate.T("plan.lack.balance", lack.Name), "accounts"
	case fixplan.InterestRate:
		return uistate.T("plan.lack.interest", lack.Name), "accounts"
	case fixplan.ExchangeRate:
		return uistate.T("plan.lack.exchange", strings.Join(lack.Currencies, ", ")), "settings"
	case fixplan.Month:
		return uistate.T("plan.lack.month", uistate.LoadPrefs().FormatDate(lack.From)), ""
	default:
		return uistate.T("plan.lack.spending"), ""
	}
}

// PlanScreen is the /plan route: the first step of a known order of operations that this household has
// not finished, then the whole ladder, the questions no record can answer, and free credit-score links.
func PlanScreen() ui.Node {
	nav := router.UseNavigate()
	route := ""
	onConfirmPlan := ui.UseEvent(func() { smoothScrollToSection("sec-plan-q") })
	onNavigatePlan := ui.UseEvent(func() {
		if route != "" {
			nav.Navigate(uistate.RoutePath(route))
		}
	})
	host, err := uistate.Kernel()
	if err != nil {
		return planMessage(uistate.T("common.notReady"))
	}
	_ = uistate.UseDataRevision().Get()

	ctx := context.Background()
	choose := func(plan fixplan.PlanKind) {
		if _, err := host.FixPlan.Choose(ctx, plan); err != nil {
			uistate.PostNotice(uistate.KernelProblem(err), true)
		}
	}
	pickFOO := ui.UseEvent(func() { choose(fixplan.OrderOfOperations) })
	pickRamsey := ui.UseEvent(func() { choose(fixplan.BabySteps) })
	page, err := host.FixPlan.Page(ctx)
	if err != nil {
		return planMessage(uistate.KernelProblem(err))
	}
	if page.Empty {
		return planMessage(uistate.T("plan.empty"))
	}

	hero, heroRoute := planHero(page, onConfirmPlan, onNavigatePlan)
	route = heroRoute
	return Div(css.Class("bento bento-sys"), Attr("id", "plan-page"),
		rptTile("plan-hero", "1 / span 4", rptSection("", "", nil, hero)),
		// Questions first (they inform the hero above), then the playbook choice.
		rptTile("plan-questions", "span 2", planQuestions(page, func(step fixplan.StepKind, answer fixplan.Answer) {
			if _, err := host.FixPlan.Answer(ctx, step, answer); err != nil {
				uistate.PostNotice(uistate.KernelProblem(err), true)
			}
		})),
		rptTile("plan-playbook", "span 2", planPlaybook(page.Plan, pickFOO, pickRamsey)),
		rptTile("plan-ladder", "1 / span 4", planLadder(page)),
		rptTile("plan-credit", "1 / span 4", planCredit()),
	)
}

func planMessage(text string) ui.Node {
	return Div(css.Class("bento bento-sys"), rptTile("plan-empty", "1 / span 4", P(css.Class("empty"), text)))
}

// planHero is the single next move, and the route its button leads to.
func planHero(page fixplan.Page, onConfirm, onOpen ui.Handler) (ui.Node, string) {
	label, value, detail := uistate.T("plan.hero.next"), uistate.T("plan.hero.allDone"), uistate.T("plan.hero.allDoneDetail")
	route := ""
	var action ui.Node
	if page.Now < len(page.Steps) {
		step := page.Steps[page.Now]
		value = uistate.T(planStepKey(page.Plan, step.Number, "title"))
		detail = uistate.T(planStepKey(page.Plan, step.Number, "plain"))
		switch step.State {
		case fixplan.Ask:
			// What nobody has said yet is no advice: send the person to the questions.
			label = uistate.T("plan.hero.confirmLabel")
			value = uistate.TN("plan.hero.confirmOne", "plan.hero.confirmValue", page.Questions)
			detail = uistate.T("plan.hero.confirmDetail")
			action = Button(css.Class("btn"), Type("button"), Attr("data-testid", "plan-cta"),
				OnClick(onConfirm), uistate.T("plan.hero.confirmCTA"))
		case fixplan.Unknown:
			detail, route = planLackText(*step.Lack)
		default:
			route = planStepRoutes[step.Kind]
		}
		if route != "" {
			action = Button(css.Class("btn"), Type("button"), Attr("data-testid", "plan-cta"),
				OnClick(onOpen), uistate.T("plan.hero.open", uistate.T("nav."+route)))
		}
	}
	return Div(css.Class("rpt-hero"), Attr("id", "sec-plan-hero"),
		P(css.Class("rpt-hero-eyebrow", tw.TextDim), uistate.T("plan.hero.eyebrow")),
		P(css.Class("plan-intro", tw.TextDim), uistate.T("plan.hero.intro")),
		Div(css.Class("rpt-hero-main"),
			Div(
				Div(css.Class("rpt-hero-label", tw.TextDim), label),
				Div(ClassStr("rpt-hero-value "+tw.Fold(tw.FontDisplay)), Attr("data-testid", "plan-current"), value),
			),
		),
		Div(css.Class("debt-chips"),
			rptChip(uistate.T("plan.chip.framework"), uistate.T("plan.fw."+string(page.Plan)), ""),
			rptChip(uistate.T("plan.chip.progress"), uistate.T("plan.chip.progressVal", page.Done, len(page.Steps)), rptToneCls("pos")),
			rptChip(uistate.T("plan.chip.method"), uistate.T("plan.method."+string(page.Plan)), ""),
		),
		P(ClassStr("rpt-takeaway "+tw.Fold(tw.FontDisplay)), Attr("data-testid", "plan-takeaway"), detail),
		If(action != nil, Div(css.Class(tw.Mt3), action)),
	), route
}

func planPlaybook(plan fixplan.PlanKind, pickFOO, pickRamsey ui.Handler) ui.Node {
	button := func(kind fixplan.PlanKind, pick ui.Handler) ui.Node {
		return Button(ClassStr(planSegCls(plan == kind)), Type("button"),
			Attr("data-testid", "plan-fw-"+string(kind)), Attr("aria-pressed", ariaBool(plan == kind)),
			OnClick(pick), uistate.T("plan.fw."+string(kind)))
	}
	return rptSection("sec-plan-fw", uistate.T("plan.fw.title"), nil, Div(
		Div(css.Class("plan-seg"), button(fixplan.OrderOfOperations, pickFOO), button(fixplan.BabySteps, pickRamsey)),
		P(css.Class("t-body", tw.TextDim, tw.Mt3), Attr("data-testid", "plan-fw-desc"), uistate.T("plan.fw."+string(plan)+"Desc")),
		P(css.Class("t-caption", tw.TextFaint, tw.Mt2), uistate.T("plan.fw.hint")),
	))
}

// planQuestions asks about the steps that no record can judge, up to the one the plan stands on.
func planQuestions(page fixplan.Page, onAnswer func(fixplan.StepKind, fixplan.Answer)) ui.Node {
	var rows []ui.Node
	for i, step := range page.Steps {
		if len(step.Answers) == 0 || i >= page.Now+max(page.Questions, 1) {
			continue
		}
		q, help := uistate.T(planStepKey(page.Plan, step.Number, "title")), uistate.T(planStepKey(page.Plan, step.Number, "plain"))
		switch step.Kind {
		case fixplan.Match:
			q, help = uistate.T("plan.q.match"), uistate.T("plan.q.matchHelp")
		case fixplan.Deductibles:
			q, help = uistate.T("plan.q.deductible"), uistate.T("plan.q.deductibleHelp")
		}
		kind := step.Kind
		rows = append(rows, ui.CreateElement(planQuestion, planQuestionProps{
			Q: q, Help: help, Step: step, TestID: "plan-q-" + string(kind),
			OnPick: func(answer fixplan.Answer) { onAnswer(kind, answer) },
		}))
	}
	return rptSection("sec-plan-q", uistate.T("plan.q.title"), nil, Div(
		P(css.Class("t-caption", tw.TextFaint, tw.Mb3), uistate.T("plan.q.note")), rows))
}

func planLadder(page fixplan.Page) ui.Node {
	rows := make([]ui.Node, 0, len(page.Steps))
	for i, step := range page.Steps {
		label, tone := planStatusMeta(step.State, i == page.Now)
		rowCls := "plan-step"
		if i == page.Now {
			rowCls += " is-current"
		}
		rows = append(rows, Div(ClassStr(rowCls), Attr("data-testid", "plan-step"),
			Div(css.Class("plan-step-num"), strconv.Itoa(step.Number)),
			Div(css.Class("plan-step-body"),
				Div(css.Class("plan-step-head"),
					Span(css.Class("plan-step-title", tw.Fold(tw.FontDisplay)), uistate.T(planStepKey(page.Plan, step.Number, "title"))),
					Span(ClassStr("plan-pill "+tone), label)),
				P(css.Class("plan-step-plain"), uistate.T(planStepKey(page.Plan, step.Number, "plain"))),
				P(css.Class("t-caption", tw.TextFaint), uistate.T(planStepKey(page.Plan, step.Number, "detail"))),
			),
		))
	}
	return rptSection("sec-plan-steps", uistate.T("plan.steps.title"), nil, Div(
		P(css.Class("t-caption", tw.TextFaint, tw.Mb3), uistate.T("plan.steps.note")),
		Div(css.Class("plan-ladder"), rows),
	))
}

func planCredit() ui.Node {
	return rptSection("sec-plan-credit", uistate.T("plan.credit.title"), nil, Div(
		P(css.Class("t-body", tw.TextDim, tw.Mb3), uistate.T("plan.credit.note")),
		Div(css.Class("plan-credit-grid"),
			planCreditCard("plan.credit.annualHref", "plan.credit.annualName", "plan.credit.annualDesc"),
			planCreditCard("plan.credit.karmaHref", "plan.credit.karmaName", "plan.credit.karmaDesc"),
			planCreditCard("plan.credit.experianHref", "plan.credit.experianName", "plan.credit.experianDesc"),
			planCreditCard("plan.credit.chaseHref", "plan.credit.chaseName", "plan.credit.chaseDesc"),
		),
		P(css.Class("t-caption", tw.TextFaint, tw.Mt3), uistate.T("plan.credit.disclaimer")),
	))
}

// planSegCls is the class for a segmented-control button, on or off.
func planSegCls(on bool) string {
	if on {
		return "plan-seg-btn is-on"
	}
	return "plan-seg-btn"
}

// planCreditCard renders one free-credit-score resource as an external link card.
func planCreditCard(hrefKey, nameKey, descKey string) ui.Node {
	return A(css.Class("plan-credit-card"), Attr("href", uistate.T(hrefKey)),
		Attr("target", "_blank"), Attr("rel", "noopener noreferrer"),
		Attr("data-testid", "plan-credit-link"),
		Div(css.Class("plan-credit-name", tw.Fold(tw.FontDisplay)), uistate.T(nameKey)),
		P(css.Class("t-caption", tw.TextDim), uistate.T(descKey)),
	)
}

// planQuestionProps configures one question about a step.
type planQuestionProps struct {
	Q, Help string
	Step    fixplan.Step
	OnPick  func(fixplan.Answer)
	TestID  string
}

// planQuestion is its own component so each option button's handler hook lives at
// a stable render position (never inside the parent's loop).
func planQuestion(props planQuestionProps) ui.Node {
	opt := func(answer fixplan.Answer) ui.Node {
		cls := "plan-choice-btn"
		if props.Step.Answer == answer {
			cls += " is-on"
		}
		return Button(ClassStr(cls), Type("button"),
			Attr("aria-pressed", ariaBool(props.Step.Answer == answer)),
			OnClick(func() { props.OnPick(answer) }),
			uistate.T("plan.q."+string(answer)))
	}
	options := []ui.Node{opt(fixplan.Yes), opt(fixplan.No), opt(fixplan.NotMine)}
	if props.Step.Kind == fixplan.Deductibles || props.Step.Kind == fixplan.Match {
		options = append(options, opt(fixplan.Unsure))
	}
	return Div(css.Class("plan-q"), Attr("data-testid", props.TestID),
		Div(css.Class("plan-q-label"), props.Q),
		P(css.Class("t-caption", tw.TextFaint), props.Help),
		Div(css.Class("plan-choices"), options),
	)
}
