// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/chartspec"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	planningkernel "github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/viewcache"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// planTile wraps a tile body in the shared Widget chrome + the full-width bento column.
func planTile(id string, body ui.Node) ui.Node {
	return uiw.Widget(uiw.WidgetProps{
		ID: id, Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true, Body: body,
	})
}

// planSection wraps a tile body with a serif section title + optional action, reusing the
// debt-section chrome so /planning matches /debt, /investments, and /allocate.
func planSection(id, title string, action, body ui.Node) ui.Node {
	args := []any{css.Class("debt-section")}
	if id != "" {
		args = append(args, Attr("id", id))
	}
	if title != "" {
		args = append(args, Div(css.Class("debt-section-head"),
			H2(css.Class("debt-section-title"), title),
			If(action != nil, action),
		))
	}
	args = append(args, body)
	return Div(args...)
}

// Planning answers what would happen: how long the cash lasts, whether a purchase fits, where net worth
// leads, how the saved plans go and what retirement looks like. The nearest question comes first.
func Planning() ui.Node {
	_ = uistate.UseDataRevision().Get()
	_ = uistate.UsePrefs().Get() // re-render when the accent/theme changes
	base := "USD"
	if app := appstate.Default; app != nil && app.Settings().BaseCurrency != "" {
		base = app.Settings().BaseCurrency
	}

	// The links keep their href for opening in a new tab, but a press stays inside the app: loading the
	// page again would lock it.
	nav := router.UseNavigate()
	goRecurring := ui.UseEvent(Prevent(func() { nav.Navigate(uistate.RoutePath("/recurring")) }))
	goNetworth := ui.UseEvent(Prevent(func() { nav.Navigate(uistate.RoutePath("/networth")) }))

	showFormulas := ui.UseState(false)
	toggleFormulas := ui.UseEvent(Prevent(func() { showFormulas.Set(!showFormulas.Get()) }))
	adding := ui.UseState(false)
	closeForm := func() { adding.Set(false) }

	metricsClass := "strip-toggle"
	if showFormulas.Get() {
		metricsClass += " is-on"
	}
	toolbar := planTile("plan-toolbar", Div(css.Class("filter-strip"),
		Div(css.Class("filter-strip-controls"),
			Button(css.Class(metricsClass), Type("button"), Attr("aria-pressed", ariaBool(showFormulas.Get())),
				Attr("data-testid", "planning-toggle-formulas"), Title(uistate.T("planning.metricsTitle")),
				OnClick(toggleFormulas), Text(planMetricsLabel(showFormulas.Get()))),
			A(css.Class("btn btn-ghost"), Href(uistate.RoutePath("/recurring")), OnClick(goRecurring), uistate.T("planning.manageRecurring")),
			A(css.Class("btn btn-ghost"), Href(uistate.RoutePath("/networth")), OnClick(goNetworth), uistate.T("debt.linkNetWorth")),
		),
	))
	tiles := []ui.Node{toolbar,
		ui.CreateElement(planCashTile, base),
		ui.CreateElement(planPurchaseTile, base),
		ui.CreateElement(planYearTile, base),
		ui.CreateElement(planList, planListProps{Base: base, OnAdd: func() { adding.Set(true) }}),
		ui.CreateElement(retirementTile, base),
	}
	if showFormulas.Get() {
		tiles = append(tiles, planTile("plan-formula", Fragment(
			P(css.Class("t-caption", tw.TextDim), Style(map[string]string{"margin": "0 0 var(--space-2)"}), uistate.T("planning.formulaHint")),
			ui.CreateElement(FormulaBuilder, FormulaBuilderProps{Title: uistate.T("planning.metricsTitle"), ShowSaved: true}),
		)))
	}
	// The form is a sibling of the tiles, because the transform of a tile would move it off the centre.
	var form ui.Node = Fragment()
	if adding.Get() {
		form = uiw.FlipPanel(uiw.FlipPanelProps{
			Title: uistate.T("plans.addTitle"), Width: uiw.FlipMediumW, Height: "min(90vh, 520px)", NoFooter: true, OnClose: closeForm,
			Back: ui.CreateElement(PlanAddForm, PlanAddFormProps{Base: base, OnDone: closeForm}),
		})
	}
	return Fragment(Div(css.Class("bento bento-planning"), tiles), form)
}

// planMetricsLabel is the plan-metrics toggle label.
func planMetricsLabel(on bool) string {
	if on {
		return uistate.T("planning.metricsHide")
	}
	return uistate.T("planning.metricsShow")
}

// planningAnswer is what the kernel answered to a question about what lies ahead.
type planningAnswer[T any] struct {
	value T
	err   error
}

// askPlanning asks the kernel once for each state of the records, each day, each person and each
// question. A store that is closed has no answer, not even the one from before.
func askPlanning[T any](cache *viewcache.Cache[string, planningAnswer[T]], question string, ask func(context.Context, planningkernel.API) (T, error)) (T, error) {
	if app := appstate.Default; app != nil {
		if err := app.Store().CheckReady(); err != nil {
			var none T
			return none, err
		}
	}
	key := strings.Join([]string{revKey(appstate.Default), time.Now().Format(time.DateOnly), uistate.ActiveIdentityID(), question}, "|")
	read := memoByRev(cache, key, func() (out planningAnswer[T]) {
		host, err := uistate.Kernel()
		if err != nil {
			return planningAnswer[T]{err: err}
		}
		out.value, out.err = ask(context.Background(), host.Planning)
		return out
	})
	return read.value, read.err
}

// withPlanning calls the planning area of the kernel. It returns the wording of what went wrong, or ""
// when it worked. The kernel saves and redraws by itself.
func withPlanning(run func(context.Context, planningkernel.API) error) string {
	host, err := uistate.Kernel()
	if err == nil {
		err = run(context.Background(), host.Planning)
	}
	if err != nil {
		return uistate.KernelProblem(err)
	}
	return ""
}

// planMonth names a month, or the month of a day.
func planMonth(day time.Time) string { return day.Format("Jan 2006") }

// planDay names a day the way the person writes dates.
func planDay(day time.Time) string { return uistate.LoadPrefs().FormatDate(day) }

// planSeries is a line of amounts, labelled with the days or months they are for.
func planSeries(name, color string, days []planningkernel.DayAmount, label func(time.Time) string) chartspec.Series {
	points := make([]chartspec.Point, len(days))
	for i, day := range days {
		points[i] = chartspec.Point{X: float64(i), Y: currency.MajorFromMinor(day.Amount.Amount, day.Amount.Currency), Label: label(day.Day)}
	}
	return chartspec.Series{Name: name, Color: color, Points: points}
}

// planChart draws lines of money over time.
func planChart(base string, lines ...chartspec.Series) chartspec.Spec {
	format := ".3~s"
	if currency.Symbol(base) == "$" {
		format = "$.3~s"
	}
	return chartspec.Spec{Kind: chartspec.Line, Series: lines, Y: chartspec.Axis{Format: format}, Legend: len(lines) > 1}
}

// planLeftOut names the currencies an answer had to leave out.
func planLeftOut(missing []string) ui.Node {
	return If(len(missing) > 0, P(css.Class("muted"), Attr("data-testid", "planning-left-out"),
		uistate.T("planning.leftOut", strings.Join(missing, ", "))))
}

// planText is a quiet sentence in a tile, for example when there is nothing to work out.
func planText(testID, text string) ui.Node {
	return P(css.Class("muted"), Attr("data-testid", testID), text)
}

// planMoney reads an amount from a form. An empty field is no amount.
func planMoney(text, base string) (*money.Money, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, true
	}
	minor, err := money.ParseMinor(text, currency.Decimals(base))
	if err != nil {
		return nil, false
	}
	amount := money.New(minor, base)
	return &amount, true
}

// planPercent reads a percentage from a form in hundredths of a percent. An empty field is none.
func planPercent(text string) (*int, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, true
	}
	hundredths, err := money.ParseMinor(text, 2)
	if err != nil || int64(int(hundredths)) != hundredths {
		return nil, false
	}
	percent := int(hundredths)
	return &percent, true
}

// cadenceLabel localizes a recurring cadence.
func cadenceLabel(c domain.RecurringCadence) string {
	switch c {
	case domain.CadenceWeekly:
		return uistate.T("recurring.cadenceWeekly")
	case domain.CadenceBiweekly:
		return uistate.T("recurring.cadenceBiweekly")
	case domain.CadenceSemimonthly:
		return uistate.T("recurring.cadenceSemimonthly")
	case domain.CadenceFourWeeks:
		return uistate.T("recurring.cadenceFourWeeks")
	case domain.CadenceTwiceAYear:
		return uistate.T("recurring.cadenceTwiceAYear")
	case domain.CadenceQuarterly:
		return uistate.T("recurring.cadenceQuarterly")
	case domain.CadenceYearly:
		return uistate.T("recurring.cadenceYearly")
	default:
		return uistate.T("recurring.cadenceMonthly")
	}
}
