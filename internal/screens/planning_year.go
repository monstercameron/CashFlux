// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/icon"
	planningkernel "github.com/monstercameron/CashFlux/internal/kernel/planning"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

var (
	planYearAnswers = newViewCache[planningAnswer[planningkernel.Year]]()
	planAnswers     = newViewCache[planningAnswer[planningkernel.Plan]](24)
)

func readYear(less string) (planningkernel.Year, error) {
	return askPlanning(planYearAnswers, less, func(ctx context.Context, api planningkernel.API) (planningkernel.Year, error) {
		return api.Year(ctx, less)
	})
}

// planYearTile says where net worth leads at the pace of a usual month.
func planYearTile(base string) ui.Node {
	_ = uistate.UseDataRevision().Get()
	less := ui.UseState("")
	onLess := ui.UseEvent(func(text string) { less.Set(text) })
	year, err := readYear(less.Get())
	var body ui.Node
	switch {
	case err != nil:
		body = planText("planning-forecast-unavailable", uistate.KernelProblem(err))
	case year.State == planningkernel.YearNoAccount:
		body = planText("planning-forecast-unavailable", uistate.T("planning.forecastNoAccount"))
	case year.State == planningkernel.YearNoPace:
		body = planText("planning-forecast-unavailable", uistate.T("planning.forecastNoPace", planDay(year.Ready)))
	default:
		body = Fragment(
			planYearBody(year, base),
			Form(css.Class("form-grid"),
				labeledField(uistate.T("planning.trimLabel", base), Input(css.Class("field"), Type("number"), Step("0.01"), Attr("data-testid", "plan-trim"), OnInput(onLess), uiw.FieldValue(less.Get())))),
			planTried(year),
		)
	}
	return planTile("plan-forecast", planSection("sec-forecast", uistate.T("planning.forecastTitle"), smartSectionAction(uistate.LoadSmartSettings()),
		Fragment(body, planLeftOut(year.Missing))))
}

func planYearBody(year planningkernel.Year, base string) ui.Node {
	lines := planSeries(uistate.T("planning.seriesBaseline"), chartLineColor(uistate.CurrentAccent()), year.Usual, planMonth)
	chart := planChart(base, lines)
	if year.Tried != nil {
		chart = planChart(base, lines, planSeries(uistate.T("planning.seriesTrim"), "#cfa14e", year.Tried.Days, planMonth))
	}
	inToday := ui.Node(Fragment())
	if year.Real != nil {
		inToday = P(css.Class("muted", tw.FontXS), Attr("data-testid", "forecast-real"),
			uistate.T("planning.forecastReal", fmtMoney(*year.Real), planPercentage(year.Inflation)))
	}
	return Fragment(
		Div(css.Class("stat-grid"),
			Div(css.Class("stat"),
				Div(css.Class("stat-label "+tw.Fold(tw.InlineFlex, tw.ItemsCenter, tw.Gap1)),
					uistate.T("planning.projectedNetWorth"),
					smartTooltipFor(uistate.LoadSmartSettings(), "planning-forecast", uistate.T("planning.projectedNetWorth"), uistate.T("smart.tipPlanningForecast")),
				),
				Div(ClassStr("stat-value is-hero "+accentFor(year.End.Amount)), Attr("data-testid", "forecast-end"), fmtMoney(year.End.Amount)),
			),
			stat(uistate.T("planning.avgMonthlyNet"), fmtMoney(year.Pace.Kept), accentFor(year.Pace.Kept)),
		),
		If(year.State == planningkernel.YearBelowZero, P(ClassStr("t-body "+tw.ColorClass("text-down")), Attr("data-testid", "forecast-dip-warning"),
			uistate.T("planning.forecastDip", planMonth(year.BelowFrom)))),
		inToday,
		P(css.Class("muted"), Attr("data-testid", "forecast-basis"), uistate.T("planning.forecastPace", fmtMoney(year.Pace.Kept), fmtMoney(year.End.Amount))),
		uiw.Chart(uiw.ChartProps{Spec: chart, Height: "180px", Label: uistate.T("planning.forecastChartLabel", fmtMoney(year.End.Amount))}),
	)
}

func planTried(year planningkernel.Year) ui.Node {
	if year.Tried == nil {
		return Fragment()
	}
	return P(css.Class("muted"), Attr("data-testid", "plan-trim-note"), uistate.T("planning.trimNote",
		fmtMoney(year.Tried.Less), fmtMoney(year.Tried.End.Amount), fmtMoney(year.Tried.More)))
}

// planPercentage is a percentage for wording that prints one with a verb of its own.
func planPercentage(hundredths int) float64 { return float64(hundredths) / 100 }

type planListProps struct {
	Base  string
	OnAdd func()
}

// planList shows the saved plans and how each goes.
func planList(props planListProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	add := ui.UseEvent(Prevent(func() { props.OnAdd() }))
	year, err := readYear("")
	if err != nil {
		return planTile("plan-scenarios", planSection("sec-scenarios", uistate.T("plans.title"), Fragment(),
			planText("plans-unavailable", uistate.KernelProblem(err))))
	}
	return planTile("plan-scenarios", planSection("sec-scenarios", uistate.T("plans.title"),
		If(year.CanEdit, Button(css.Class("btn btn-primary btn-sm"), Type("button"), Attr("data-testid", "plan-add-open"), OnClick(add), uistate.T("plans.add"))),
		IfElse(len(year.Plans) == 0,
			ui.CreateElement(EmptyStateCTA, emptyCTAProps{Message: uistate.T("plans.empty"), Icon: icon.Planning}),
			Div(css.Class("rows"), MapKeyed(year.Plans,
				func(row planningkernel.PlanRow) any { return row.ID },
				func(row planningkernel.PlanRow) ui.Node { return ui.CreateElement(planRow, row) },
			)),
		)))
}

// planRow shows one plan: what it starts with, what it ends with and by when, and whether it runs out.
//
// Red is for a plan that runs out and not for one that ends lower than it began: a plan to buy a house
// spends its money by design.
func planRow(row planningkernel.PlanRow) ui.Node {
	_ = uistate.UseDataRevision().Get()
	remove := ui.UseEvent(Prevent(func() { removePlan(row) }))
	plan, err := askPlanning(planAnswers, row.ID, func(ctx context.Context, api planningkernel.API) (planningkernel.Plan, error) {
		return api.Plan(ctx, row.ID)
	})
	known := err == nil && plan.State != planningkernel.PlanUnknown
	meta, end, arc, lasts, curve := "", "–", uistate.T("planning.planUnavailable"), ui.Node(Fragment()), ui.Node(Fragment())
	tone, stroke := "text-dim", chartLineColor(uistate.CurrentAccent())
	if err != nil {
		arc = uistate.KernelProblem(err)
	}
	if known {
		if !plan.End.Amount.IsNegative() && plan.End.Amount.Amount >= plan.Start.Amount.Amount {
			tone = "text-up"
		}
		if !plan.RunsOut.IsZero() {
			tone, stroke = "text-down", "#d8716f"
		}
		meta = uistate.T("plans.rowMeta", len(plan.Days), fmtMoney(plan.Start.Amount), fmtMoney(plan.Monthly))
		end = fmtMoney(plan.End.Amount)
		arc = uistate.T("plans.arc", fmtMoney(plan.Start.Amount), end, planMonth(plan.End.Day))
		lasts, curve = planLasts(plan), planCurve(plan, stroke)
	}
	return Div(css.Class("plan-scenario"), Attr("data-testid", "plan-"+row.ID), Attr("role", "listitem"),
		Div(css.Class("plan-scenario-head"),
			Div(css.Class("plan-scenario-title"),
				Span(css.Class("plan-scenario-name"), row.Name),
				Span(css.Class("plan-scenario-meta", tw.TextDim), meta),
			),
			Div(css.Class("plan-scenario-figs"),
				Span(ClassStr("plan-scenario-end "+tw.Fold(tw.FontDisplay)+" "+tw.ColorClass(tone)), end),
				Span(css.Class("plan-scenario-arc", tw.TextFaint), Attr("data-testid", "plan-arc-"+row.ID), arc),
				lasts,
				planCompared(plan),
			),
			If(plan.CanEdit, uiw.KebabMenu(uiw.KebabMenuProps{
				ID: "plan-menu-" + row.ID, AriaLabel: uistate.T("plans.moreActions"), ToggleTestID: "plan-menu-" + row.ID, WrapClass: "plan-scenario-menu",
				Items: []ui.Node{
					Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"), Attr("data-testid", "plan-del-"+row.ID),
						Title(uistate.T("plans.deleteTitle")), OnClick(remove), uistate.T("plans.delete")),
				},
			})),
		),
		curve,
	)
}

func planLasts(plan planningkernel.Plan) ui.Node {
	if plan.RunsOut.IsZero() {
		return Span(css.Class("plan-scenario-runway is-ok", tw.TextDim), uistate.T("plans.staysPositive", len(plan.Days)))
	}
	return Span(css.Class("plan-scenario-runway is-danger plan-runway--danger"), Attr("role", "status"), Attr("aria-label", uistate.T("plans.runwayDanger")),
		Span(css.Class("plan-runway__badge"), "⚠"),
		Span(css.Class("plan-runway__text text-down"), uistate.T("plans.runsOut", planMonth(plan.RunsOut))),
	)
}

// planCompared says how the end of a plan compares with going on as usual.
func planCompared(plan planningkernel.Plan) ui.Node {
	if plan.Compared == nil || plan.Compared.Way == planningkernel.Same {
		return Fragment()
	}
	key := "plans.moreThanUsual"
	if plan.Compared.Way == planningkernel.Less {
		key = "plans.lessThanUsual"
	}
	return Span(css.Class("plan-scenario-arc", tw.TextFaint), Attr("data-testid", "plan-compared-"+plan.ID), uistate.T(key, fmtMoney(plan.Compared.By)))
}

func planCurve(plan planningkernel.Plan, stroke string) ui.Node {
	if len(plan.Days) < 2 {
		return Fragment()
	}
	values := make([]float64, len(plan.Days))
	for i, day := range plan.Days {
		values[i] = float64(day.Amount.Amount)
	}
	return Div(css.Class("plan-scenario-chart"),
		uiw.AreaChart(uiw.AreaChartProps{Values: values, Stroke: stroke, ZeroLine: true, GradientID: "cf-plan-" + plan.ID, Label: uistate.T("plans.chartLabel", fmtMoney(plan.End.Amount))}))
}

func removePlan(row planningkernel.PlanRow) {
	problem := withPlanning(func(ctx context.Context, api planningkernel.API) error {
		receipt, err := api.RemovePlan(ctx, row.ID)
		if err == nil {
			uistate.PostKernelUndo(uistate.T("plans.deleted", row.Name), receipt)
		}
		return err
	})
	if problem != "" {
		uistate.PostNotice(problem, true)
	}
}
