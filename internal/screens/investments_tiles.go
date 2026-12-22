// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/chartspec"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type investPanelProps struct{ App *appstate.App }

// investWidget is the frame of a tile over the whole width.
func investWidget(id string, body ui.Node) ui.Node {
	return uiw.Widget(uiw.WidgetProps{
		ID: id, Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true, Body: body,
	})
}

// investWorthLine explains the total: what the holdings are worth and the cash beside them. An account
// whose balance is behind its holdings is named instead, because then the two do not add up.
func investWorthLine(page investments.OldPage) ui.Node {
	if len(page.Behind) == 0 {
		return P(css.Class("inv-hero-sub", tw.TextDim), Attr("data-testid", "invest-reconcile"),
			uistate.T("investments.reconcileLine", fmtSigned(page.Invested.Amount), fmtSigned(page.Cash.Amount), fmtSigned(page.Total.Amount)))
	}
	return Fragment(MapKeyed(page.Behind,
		func(b investments.Behind) any { return b.AccountID },
		func(b investments.Behind) ui.Node {
			return P(css.Class("inv-hero-sub", tw.TextDim), Attr("data-testid", "invest-behind-"+b.AccountID),
				uistate.T("investments.behindLine", b.Account, fmtSigned(b.Balance), fmtSigned(b.Holdings)))
		}))
}

// --- invest-summary --------------------------------------------------------------

// investGain returns the gain of all holdings with its sign, and its tone.
func investGain(o investments.Opening) (text, tone string) {
	text, tone = fmtSigned(o.Gain.Amount), gainToneClass(0)
	if o.Way == investments.Down {
		return "−" + text, gainToneClass(-1)
	}
	return text, tone
}

// investChips shows what the holdings with a known cost and price gained. There are none without such
// holdings: a zero would say something about nothing.
func investChips(page investments.OldPage) ui.Node {
	switch page.Opening.Way {
	case investments.Up, investments.Down, investments.Same:
	default:
		return Fragment()
	}
	stat := func(label, value, tone string) ui.Node {
		return uiw.StatTile(uiw.StatTileProps{
			Label: label, Value: value, Class: "debt-stat",
			LabelClass: "debt-stat-label " + tw.Fold(tw.TextDim),
			ValueClass: strings.TrimSpace("debt-stat-value " + tw.Fold(tw.FontDisplay) + " " + tone),
		})
	}
	gain, tone := investGain(page.Opening)
	percent := uistate.T("investments.valueUnknown")
	if page.Percent != nil {
		percent = money.FormatMinor(*page.Percent, 2) + "%"
		if page.Opening.Way == investments.Down {
			percent = "−" + percent
		}
	}
	return Fragment(
		Div(css.Class("debt-chips"),
			stat(uistate.T("investments.totalGain"), gain, tw.ColorClass(tone)),
			stat(uistate.T("investments.returnPct"), percent, tw.ColorClass(tone)),
			stat(uistate.T("investments.totalCost"), fmtSigned(page.Cost.Amount), "")),
		If(page.Opening.Unknown > 0, P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "invest-gain-unknown"),
			uistate.T("investments.gainUnknown", page.Opening.Unknown))),
	)
}

// investSummaryWidget is the headline tile: what the investments are worth, which is their balances as
// on Accounts and Net worth, and what the holdings gained.
func investSummaryWidget(props investPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	page, err := readInvestments(props.App, investYear)
	if err != nil {
		return investWidget("invest-summary", P(css.Class("empty"), Attr("role", "alert"), Attr("data-testid", "invest-total-unavailable"), uistate.KernelProblem(err)))
	}
	if page.Empty {
		return Fragment()
	}
	total := uistate.T("investments.totalUnavailable")
	known := page.Opening.Way != investments.NoRates
	if known {
		total = fmtSigned(page.Opening.Worth.Amount)
	}
	body := Div(css.Class("inv-hero"), Attr("id", "sec-overview"),
		Div(css.Class("inv-hero-main"),
			Div(css.Class("inv-hero-label", tw.TextDim), uistate.T("investments.portfolioValue")),
			Div(css.Class("inv-hero-value", tw.FontDisplay), Attr("data-testid", "invest-total"), total),
			If(known && len(page.Holdings) > 0, investWorthLine(page)),
			noRateNote(page.Opening.Worth),
			investOwnerLink("/networth", uistate.T("debt.linkNetWorth")),
		),
		investChips(page),
	)
	return investWidget("invest-summary", body)
}

// --- invest-growth ---------------------------------------------------------------

// growthLabels captions the points of a chart: a month where a new one begins, or a day a week when
// there is a point for each day.
func growthLabels(points []investments.Point, months int) []string {
	out := make([]string, len(points))
	for i, point := range points {
		last := i == len(points)-1
		switch {
		case months == 1 && (len(points)-1-i)%7 == 0:
			out[i] = point.Day.Format("Jan 2")
		case months > 1 && (last || i == 0 || point.Day.Month() != points[i-1].Day.Month()):
			out[i] = point.Day.Format("Jan")
		}
	}
	return out
}

// growthPoints are the balances for a chart.
func growthPoints(points []investments.Point, months int) []chartspec.Point {
	labels := growthLabels(points, months)
	out := make([]chartspec.Point, len(points))
	for i, point := range points {
		out[i] = chartspec.Point{X: float64(i), Y: currency.MajorFromMinor(point.Worth.Amount, point.Worth.Currency), Label: labels[i]}
	}
	return out
}

// growthWindow is the window to show for the one that is chosen, in months.
func growthWindow(months int) int {
	switch months {
	case 1, 6, 12:
		return months
	}
	return investYear
}

// investGrowthWidget charts the balances of the investment accounts with a 1M / 6M / 1Y window toggle,
// and says what of the change was earned and what was paid in.
func investGrowthWidget(props investPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	monthsAtom := uistate.UseInvestGrowthMonths()
	months := growthWindow(monthsAtom.Get())
	_ = uistate.UsePrefs().Get() // re-render when the accent/theme preference changes

	page, err := readInvestments(props.App, months)
	if err != nil || page.Empty {
		return Fragment()
	}
	// Standard Segmented control (role=radiogroup, sliding pill, keyboard nav) for the
	// 1M / 6M / 1Y window — same primitive the rest of the app uses for time-resolution.
	segToggle := uiw.Segmented(uiw.SegmentedProps{
		Label:    uistate.T("investments.growthWindow"),
		Selected: strconv.Itoa(months),
		Options: []uiw.SegOption{
			{Value: "1", Label: uistate.T("investments.win1m"), TestID: "invest-growth-1m"},
			{Value: "6", Label: uistate.T("investments.win6m"), TestID: "invest-growth-6m"},
			{Value: "12", Label: uistate.T("investments.win12m"), TestID: "invest-growth-12m"},
		},
		OnSelect: func(v string) {
			if n, err := strconv.Atoi(v); err == nil {
				monthsAtom.Set(n)
			}
		},
	})
	var chart ui.Node = Fragment()
	if page.Result != nil {
		symbol := currency.Symbol(page.Result.Now.Currency)
		yFmt := ".2~s"
		if symbol == "$" {
			yFmt = "$.2~s"
		}
		chart = uiw.Chart(uiw.ChartProps{
			Spec: chartspec.Spec{Kind: chartspec.Area, Series: []chartspec.Series{
				{Name: uistate.T("investments.portfolioValue"), Color: chartLineColor(uistate.CurrentAccent()), Points: growthPoints(page.Points, months)},
			}, Y: chartspec.Axis{Format: yFmt}},
			Height: "240px", CurrencySymbol: symbol,
			Label: uistate.T("investments.growthChartLabel"),
		})
	}
	body := investSection("sec-growth", uistate.T("investments.growthTitle"), Fragment(),
		Div(css.Class("inv-growth"),
			ui.CreateElement(investGrowthHeadline, investGrowthHeadlineProps{Result: page.Result, WindowControl: segToggle}),
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "invest-growth-caption"),
				Style(map[string]string{"margin": "0 0 var(--space-2)"}), uistate.T("investments.growthCaption")),
			noRateNote(kernel.Total{Missing: page.ResultMissing}),
			chart,
			// FP-T1c: the chart is a balance line. Say what it actually RETURNED,
			// over exactly the window it plots.
			investReturnsReading(page.Result),
			ui.CreateElement(investBenchmarkPanel, benchmarkPanelProps{Page: page})))
	return investWidget("invest-growth", body)
}

// investGrowthHeadline says what the accounts are worth now and what of it was earned in the window. It
// owns no hooks and performs no financial arithmetic.
type investGrowthHeadlineProps struct {
	// Result is nil when it cannot be worked out.
	Result        *investments.Result
	WindowControl ui.Node
}

func investGrowthHeadline(props investGrowthHeadlineProps) ui.Node {
	if props.Result == nil {
		return Div(css.Class("inv-growth-head"),
			Div(css.Class("inv-growth-vals"),
				P(css.Class("inv-growth-now", tw.FontDisplay), Attr("data-testid", "invest-growth-current-unavailable"), uistate.T("investments.growthUnavailable")),
				P(css.Class("inv-growth-delta", tw.TextDim), Attr("data-testid", "invest-growth-change-unavailable"), uistate.T("investments.growthChangeUnavailable"))),
			props.WindowControl)
	}
	r := *props.Result
	return Div(css.Class("inv-growth-head"),
		Div(css.Class("inv-growth-vals"),
			Span(css.Class("inv-growth-now", tw.FontDisplay), Attr("data-testid", "invest-growth-now"), fmtSigned(r.Now)),
			Span(ClassStr("inv-growth-delta "+tw.ColorClass(gainToneClass(r.Earned.Amount))), Attr("data-testid", "invest-growth-delta"),
				uistate.T("investments.growthEarned", growthArrow(r.Earned)+" "+fmtSigned(r.Earned))),
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "invest-growth-paid"),
				uistate.T("investments.growthPaid", fmtSigned(r.In), fmtSigned(r.Out)))),
		props.WindowControl)
}

func growthArrow(earned money.Money) string {
	if earned.IsNegative() {
		return "▼"
	}
	return "▲"
}

// --- invest-toolbar --------------------------------------------------------------

func investToolbarWidget(props investPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	addAtom := uistate.UseInvestAddOpen()
	formulasAtom := uistate.UseInvestShowFormulas()
	openAdd := ui.UseEvent(Prevent(func() { addAtom.Set(true) }))
	toggleFormulas := ui.UseEvent(Prevent(func() { formulasAtom.Set(!formulasAtom.Get()) }))

	formulasLabel := uistate.T("investments.formulaBuilderShow")
	if formulasAtom.Get() {
		formulasLabel = uistate.T("investments.formulaBuilderHide")
	}
	metricsCls := "strip-toggle"
	if formulasAtom.Get() {
		metricsCls += " is-on"
	}

	toolbar := Div(css.Class("filter-strip"),
		Div(css.Class("filter-strip-controls"),
			Button(css.Class(metricsCls), Type("button"), Attr("aria-pressed", ariaBool(formulasAtom.Get())),
				Attr("data-testid", "invest-toggle-formulas"), Title(uistate.T("investments.formulaBuilderTitle")),
				OnClick(toggleFormulas), Text(formulasLabel)),
			A(css.Class("btn btn-ghost"), Href(uistate.RoutePath("/accounts")), uistate.T("debt.linkAccounts")),
		),
		Button(css.Class("btn btn-primary btn-tool", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
			Attr("data-testid", "invest-add"), Title(uistate.T("investments.addHoldingTitle")), OnClick(openAdd),
			uiw.Icon(icon.Plus, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
			Span(uistate.T("investments.addSecurity"))),
		// C376: paste a brokerage export instead of typing every position.
		ui.CreateElement(holdingImportPanel, holdingImportProps{Accounts: investAccountsOf(props.App)}),
	)
	return uiw.Widget(uiw.WidgetProps{
		ID: "invest-toolbar", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: toolbar,
	})
}

// --- invest-securities -----------------------------------------------------------

// investSecuritiesWidget is the per-ticker holdings tile: the security cards (or a first-run
// CTA / "add your first security" hint).
func investSecuritiesWidget(props investPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	page, err := readInvestments(props.App, investYear)
	if err != nil {
		return Fragment() // the summary says why
	}
	var listBody ui.Node
	switch {
	case page.Empty:
		// No investment accounts at all → send the user to add one first.
		listBody = ui.CreateElement(EmptyStateCTA, emptyCTAProps{
			Message: uistate.T("investments.noAccountsBody"), CTALabel: uistate.T("investments.addAccount"),
			AddTarget: "account", Icon: icon.TrendingUp})
	case len(page.Holdings) == 0:
		listBody = P(css.Class("empty"), Attr("data-testid", "invest-no-securities"), uistate.T("investments.emptyHoldings"))
	default:
		listBody = Fragment(
			MapKeyed(page.Unclear,
				func(u investments.Unclear) any { return u.AccountID },
				func(u investments.Unclear) ui.Node {
					return ui.CreateElement(investUnclearPrompt, investUnclearProps{Unclear: u})
				}),
			Div(css.Class("inv-list"), MapKeyed(page.Holdings,
				func(h investments.OldHolding) any { return h.ID },
				func(h investments.OldHolding) ui.Node { return ui.CreateElement(holdingRow, holdingRowProps{H: h}) })))
	}
	// The add-security form is a shell-root flip modal (InvestAddHost), opened by the
	// toolbar's Add button — not rendered inline here.
	return investWidget("invest-securities", investSection("sec-securities", uistate.T("investments.securitiesTitle"),
		investOwnerLink("/accounts", uistate.T("debt.linkAccounts")), listBody))
}

type investUnclearProps struct{ Unclear investments.Unclear }

// investUnclearPrompt asks in which currency the older holdings of an account were entered. Only a
// person can know: the forms showed the household's currency, and the account has another one (#625).
func investUnclearPrompt(props investUnclearProps) ui.Node {
	u := props.Unclear
	say := func(code string) func() {
		return func() {
			changeInvestmentsNoticed(uistate.T("investments.unclearDone", u.Account, code),
				func(ctx context.Context, api investments.API) (kernel.Receipt, error) {
					return api.SetCurrency(ctx, u.AccountID, code)
				})
		}
	}
	entered, own := ui.UseEvent(Prevent(say(u.Entered))), ui.UseEvent(Prevent(say(u.Currency)))
	return Div(css.Class("inv-unclear"), Attr("role", "group"), Attr("data-testid", "invest-unclear-"+u.AccountID),
		P(css.Class("t-caption"), uistate.T("investments.unclearAsk", u.Account)),
		Div(css.Class("inv-price-actions"),
			Button(css.Class("btn"), Type("button"), Attr("data-testid", "invest-unclear-entered-"+u.AccountID), OnClick(entered), u.Entered),
			Button(css.Class("btn"), Type("button"), Attr("data-testid", "invest-unclear-own-"+u.AccountID), OnClick(own), u.Currency)))
}

// investAccountsOf returns the active investment accounts (for the add-holding picker).
func investAccountsOf(app *appstate.App) []domain.Account {
	var out []domain.Account
	for _, a := range app.Accounts() {
		if !a.Archived && a.Type.IsInvestment() {
			out = append(out, a)
		}
	}
	return out
}

// --- invest-allocation -----------------------------------------------------------

// investAllocationWidget shows what the investments are in: by security type, by class, and by industry
// and region once a holding has a word for them.
func investAllocationWidget(props investPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	page, err := readInvestments(props.App, investYear)
	if err != nil || page.ByType == nil {
		return Fragment()
	}
	columns := []any{css.Class("inv-alloc-cols"),
		allocColumn(uistate.T("investments.byType"), *page.ByType, func(id string) string { return securityTypeLabel(domain.SecurityType(id)) })}
	for _, split := range page.Mix.By {
		title, label := uistate.T("investments.byClass"), func(id string) string { return id }
		switch split.Kind {
		case investments.SplitClass:
			label = func(id string) string { return investClassLabel(investments.Class(id)) }
		case investments.SplitIndustry:
			title = uistate.T("investments.bySector")
		case investments.SplitRegion:
			title = uistate.T("investments.byRegion")
		}
		columns = append(columns, allocColumn(title, split, label))
	}
	return investWidget("invest-allocation", investSection("sec-allocation", uistate.T("investments.allocationTitle"), Fragment(),
		Fragment(investFeeLine(page.Fees), Div(columns...))))
}

// partLabel names a part of a division.
func partLabel(part investments.Part, label func(string) string) string {
	switch part.Kind {
	case investments.Uninvested:
		return uistate.T("investments.notInvested")
	case investments.Unnamed:
		return investClassLabel(investments.Unsorted)
	}
	return label(part.ID)
}

// allocColumn renders one titled allocation list (weight bars).
func allocColumn(title string, split investments.Split, label func(string) string) ui.Node {
	return Div(css.Class("inv-alloc-col"),
		Div(css.Class("inv-alloc-title", tw.TextDim), title),
		Div(css.Class("inv-alloc-list"), MapKeyed(split.Parts,
			func(part investments.Part) any { return string(part.Kind) + part.ID },
			func(part investments.Part) ui.Node {
				return Div(css.Class("inv-alloc-row"),
					Div(css.Class("inv-alloc-head"),
						Span(css.Class("inv-alloc-label"), partLabel(part, label)),
						Span(css.Class("inv-alloc-val", tw.TextDim), fmt.Sprintf("%d%% · %s", part.Percent, fmtSigned(part.Value.Amount)))),
					Div(css.Class("inv-alloc-track"),
						Div(css.Class("inv-alloc-fill"), Attr("style", fmt.Sprintf("width:%d%%", part.Percent)))))
			})),
	)
}

// --- invest-rebalance (C379) ------------------------------------------------------

// investRebalanceWidget shows how far the portfolio has drifted from the household's own target
// allocation, and what would close the gap. Nothing here moves money, and the section is silent until
// targets exist.
func investRebalanceWidget(props investPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	page, err := readInvestments(props.App, investYear)
	if err != nil || !page.Mix.HasTargets || len(page.Mix.By) == 0 {
		return Fragment()
	}
	rows := []any{css.Class("inv-alloc-list")}
	for _, part := range page.Mix.By[0].Parts {
		if part.Move != nil && part.Off != nil {
			rows = append(rows, investDrift(part))
		}
	}
	return investWidget("invest-rebalance", investSection("sec-rebalance", uistate.T("investments.rebalanceTitle"), Fragment(),
		Fragment(
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "inv-rebalance-virtual"), uistate.T("investments.rebalanceVirtual")),
			Div(rows...))))
}

// investDrift is one class with what would bring it back to its target.
func investDrift(part investments.Part) ui.Node {
	tone, move := "inv-drift-under", uistate.T("investments.driftOnTarget")
	switch {
	case part.Move.IsPositive():
		tone, move = "inv-drift-over", uistate.T("investments.driftTrim", fmtSigned(*part.Move))
	case part.Move.IsNegative():
		move = uistate.T("investments.driftAdd", strings.TrimPrefix(fmtSigned(*part.Move), "−"))
	}
	return Div(css.Class("inv-alloc-row"), Attr("data-testid", "inv-drift-"+part.ID),
		Div(css.Class("inv-alloc-head"),
			Span(css.Class("inv-alloc-label"), investClassLabel(investments.Class(part.ID))),
			Span(ClassStr("inv-alloc-val "+tone), fmt.Sprintf("%d%%", part.Percent))),
		Div(css.Class("inv-alloc-track"),
			Div(css.Class("inv-alloc-fill"), Attr("style", fmt.Sprintf("width:%d%%", part.Percent)))),
		Span(css.Class("t-caption", tw.TextFaint), move))
}

// --- invest-formula --------------------------------------------------------------

func investFormulaWidget(props investPanelProps) ui.Node {
	body := Div(
		P(css.Class("t-caption", tw.TextDim), Style(map[string]string{"margin": "0 0 var(--space-2)"}), uistate.T("investments.formulaBuilderHint")),
		ui.CreateElement(FormulaBuilder, FormulaBuilderProps{Title: uistate.T("investments.formulaBuilderShow"), ShowSaved: true}),
	)
	return uiw.Widget(uiw.WidgetProps{
		ID: "invest-formula", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: body,
	})
}

// investFeeLine states what the funds cost to hold each year (C378). An expense ratio is deducted inside
// the fund, so no transaction ever shows it. A holding without a fee is unknown and not free.
func investFeeLine(fees investments.Fees) ui.Node {
	if len(fees.Rows) == 0 {
		return Fragment()
	}
	line := uistate.T("investments.feeYearly", fmtSigned(fees.Yearly.Amount))
	if fees.Unknown > 0 {
		line += " " + uistate.T("investments.feeUnknown", fees.Unknown)
	}
	return P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "invest-fee-drag"), line)
}
