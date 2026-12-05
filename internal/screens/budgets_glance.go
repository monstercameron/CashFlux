// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/icon"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type budgetGlanceTableProps struct {
	View     budgetView
	Statuses []budgeting.Status
	OnDrill  func(budgeting.Status, budgeting.Scope, string, string)
}

// budgetGlanceTable renders the compressed single-line adherence view so every
// budget's spend, adherence bar, delta, and status fit in one viewport before
// digging into Compact rows or Full cards.
func budgetGlanceTable(props budgetGlanceTableProps) ui.Node {
	if len(props.Statuses) == 0 {
		return Fragment()
	}
	return Div(css.Class("budget-glance"), Attr("data-testid", "budgets-glance-table"), Attr("role", "table"),
		Div(css.Class("budget-glance-head"), Attr("role", "row"),
			Span(css.Class("budget-glance-th"), Attr("role", "columnheader"), uistate.T("budgetsGlance.glanceColBudget")),
			Span(css.Class("budget-glance-th is-num"), Attr("role", "columnheader"), uistate.T("budgetsGlance.glanceColSpend")),
			Span(css.Class("budget-glance-th"), Attr("role", "columnheader"), uistate.T("budgetsGlance.glanceColBar")),
			Span(css.Class("budget-glance-th is-num"), Attr("role", "columnheader"), uistate.T("budgetsGlance.glanceColDelta")),
			Span(css.Class("budget-glance-th"), Attr("role", "columnheader"), uistate.T("budgetsGlance.glanceColStatus")),
			Span(css.Class("budget-glance-th is-act"), Attr("role", "columnheader"), ""),
		),
		Div(css.Class("budget-glance-rows"), Attr("role", "rowgroup"),
			MapKeyed(props.Statuses,
				func(s budgeting.Status) any { return s.Budget.ID },
				func(s budgeting.Status) ui.Node {
					id := s.Budget.ID
					title := budgetTitle(s.Budget.Name, props.View.CatName[s.Budget.CategoryID])
					row := budgetview.BuildGlanceRow(s, title, props.View.PaceOver[id] != "", props.View.PaceMark[id].MarkerPct)
					return ui.CreateElement(budgetGlanceRow, budgetGlanceRowProps{
						Status:     s,
						Row:        row,
						PeriodFrom: props.View.PeriodFrom[id],
						PeriodTo:   props.View.PeriodTo[id],
						OnDrill:    props.OnDrill,
					})
				},
			),
		),
	)
}

type budgetGlanceRowProps struct {
	Status     budgeting.Status
	Row        budgetview.GlanceRow
	PeriodFrom string
	PeriodTo   string
	OnDrill    func(budgeting.Status, budgeting.Scope, string, string)
}

// budgetGlanceRow owns its own click hooks at stable render positions.
func budgetGlanceRow(props budgetGlanceRowProps) ui.Node {
	row := props.Row
	openEdit := ui.UseEvent(Prevent(func() {
		uistate.SetBudgetEdit(uistate.BudgetEdit{ID: row.ID, Mode: uistate.BudgetEditModeEdit})
	}))
	drillScope := budgetDrillScope(props.Status.Budget)
	canDrill := !drillScope.IsEmpty()
	drill := ui.UseEvent(Prevent(func() {
		if props.OnDrill == nil || !canDrill {
			return
		}
		props.OnDrill(props.Status, drillScope, props.PeriodFrom, props.PeriodTo)
	}))
	// Event props are built here, above the error-row return, so their position
	// in the render never depends on which row shape is drawn.
	onEdit, onDrill := OnClick(openEdit), OnClick(drill)

	rowCls := "budget-glance-row is-" + string(row.Tone)
	if row.HasError {
		return Div(ClassStr(rowCls), Attr("role", "row"), Attr("data-testid", "budget-glance-row-"+row.ID),
			Div(css.Class("budget-glance-name-cell"), Attr("role", "cell"),
				Button(css.Class("budget-glance-name-btn"), Type("button"),
					Attr("aria-label", uistate.T("budgetsGlance.actionEditTitle", row.Title)),
					Title(uistate.T("budgetsGlance.actionEditTitle", row.Title)), onEdit,
					Span(ClassStr("budget-glance-dot is-"+string(row.Tone)), Attr("aria-hidden", "true")),
					Span(css.Class("budget-glance-name"), row.Title),
				),
			),
			Span(css.Class("budget-glance-spend is-err"), Attr("role", "cell"), "—"),
			Span(css.Class("budget-glance-bar-cell"), Attr("role", "cell"), ""),
			Span(css.Class("budget-glance-delta"), Attr("role", "cell"), "—"),
			Span(css.Class("budget-glance-status"), Attr("role", "cell"),
				Span(css.Class("budget-glance-pill is-risk"), uistate.T(row.StatusKey))),
			Div(css.Class("budget-glance-act"), Attr("role", "cell"),
				Button(css.Class("icon-btn budget-glance-iconbtn"), Type("button"),
					Attr("aria-label", uistate.T("budgetsGlance.actionEditTitle", row.Title)),
					Title(uistate.T("budgetsGlance.actionEditTitle", row.Title)), onEdit,
					uiw.Icon(icon.Pencil, css.Class(tw.ShrinkO, tw.W35, tw.H35))),
			),
		)
	}

	deltaText := uistate.T("budgetsGlance.deltaLeft", fmtMoney(row.DeltaAmount))
	deltaCls := "budget-glance-delta fig"
	if row.IsOver {
		deltaText = uistate.T("budgetsGlance.deltaOver", fmtMoney(row.DeltaAmount))
		deltaCls += " is-over"
	}

	var paceMark ui.Node = Fragment()
	if row.PaceMarkerPct > 0 {
		paceMark = Span(css.Class("budget-glance-pace"),
			Style(map[string]string{"left": fmt.Sprintf("%d%%", row.PaceMarkerPct)}),
			Attr("aria-hidden", "true"))
	}

	return Div(ClassStr(rowCls), Attr("role", "row"), Attr("data-testid", "budget-glance-row-"+row.ID),
		Div(css.Class("budget-glance-name-cell"), Attr("role", "cell"),
			Button(css.Class("budget-glance-name-btn"), Type("button"),
				Attr("aria-label", uistate.T("budgetsGlance.actionEditTitle", row.Title)),
				Title(uistate.T("budgetsGlance.actionEditTitle", row.Title)), onEdit,
				Span(ClassStr("budget-glance-dot is-"+string(row.Tone)), Attr("aria-hidden", "true")),
				Span(css.Class("budget-glance-name"), row.Title),
			),
		),
		Div(css.Class("budget-glance-spend fig"), Attr("role", "cell"),
			Span(css.Class("budget-glance-spent"), row.SpentText),
			Span(css.Class("budget-glance-sep"), "/"),
			Span(css.Class("budget-glance-limit"), row.LimitText),
			If(budgetCadenceSuffix(props.Status.Budget.Period) != "",
				Span(css.Class("budget-cadence"), budgetCadenceSuffix(props.Status.Budget.Period))),
		),
		Div(css.Class("budget-glance-bar-cell"), Attr("role", "cell"),
			Div(css.Class("budget-glance-track"),
				Span(ClassStr("budget-glance-fill is-"+string(row.Tone)),
					Style(map[string]string{"width": fmt.Sprintf("%d%%", row.BarWidth)})),
				paceMark,
			),
			Span(css.Class("budget-glance-pct fig"), func() string {
				if row.PercentLabel != "" {
					return row.PercentLabel
				}
				return strconv.Itoa(row.Percent) + "%"
			}()),
		),
		Span(ClassStr(deltaCls), Attr("role", "cell"), deltaText),
		Span(css.Class("budget-glance-status"), Attr("role", "cell"),
			Span(ClassStr("budget-glance-pill is-"+string(row.Tone)), uistate.T(row.StatusKey))),
		Div(css.Class("budget-glance-act"), Attr("role", "cell"),
			If(canDrill, Button(css.Class("icon-btn budget-glance-iconbtn"), Type("button"),
				Attr("data-testid", "budget-glance-txns-"+row.ID),
				Attr("aria-label", uistate.T("budgetsGlance.actionTxnsTitle", row.Title)),
				Title(uistate.T("budgetsGlance.actionTxnsTitle", row.Title)), onDrill,
				uiw.Icon(icon.Receipt, css.Class(tw.ShrinkO, tw.W35, tw.H35)))),
			Button(css.Class("icon-btn budget-glance-iconbtn"), Type("button"),
				Attr("data-testid", "budget-glance-edit-"+row.ID),
				Attr("aria-label", uistate.T("budgetsGlance.actionEditTitle", row.Title)),
				Title(uistate.T("budgetsGlance.actionEditTitle", row.Title)), onEdit,
				uiw.Icon(icon.Pencil, css.Class(tw.ShrinkO, tw.W35, tw.H35))),
		),
	)
}
