// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/chartspec"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/investincome"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/portfolio"
	"github.com/monstercameron/CashFlux/internal/taxlot"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type investPanelProps struct{ App *appstate.App }

// investHasReconcile reports whether there is a securities-vs-account-balance
// relationship worth spelling out — i.e. some tracked securities exist. With no
// tracked securities there are not two competing "investment value" figures to
// reconcile, so the reconciliation copy is suppressed.
func investHasReconcile(v investView) bool {
	return v.ReconcileKnown && v.Reconcile.SecuritiesMinor != 0
}

// investReconcileLine builds the one-line reconciliation equation shared by the
// /investments hero and the accounts investment banner: tracked securities plus
// cash & untracked balance equals the investment-account total that net worth uses.
// When recorded balances lag the holdings' market value it states that honestly
// instead of showing a negative "cash & untracked" figure.
func investReconcileLine(v investView) string {
	r := v.Reconcile
	sec := fmtSignedMoney(r.SecuritiesMinor, v.Sym, v.Dec)
	total := fmtSignedMoney(r.AccountsTotalMinor, v.Sym, v.Dec)
	if r.BalanceBehind {
		return uistate.T("investments.reconcileBehindLine", sec, total, fmtSignedMoney(-r.UntrackedMinor, v.Sym, v.Dec))
	}
	return uistate.T("investments.reconcileLine", sec, fmtSignedMoney(r.UntrackedMinor, v.Sym, v.Dec), total)
}

// investReconcileTitle builds the per-account reconciliation breakdown surfaced as
// the hover/title popover on the reconciliation line, one line per account.
func investReconcileTitle(v investView) string {
	lines := make([]string, 0, len(v.Reconcile.Accounts)+1)
	lines = append(lines, uistate.T("investments.reconcileTitle"))
	for _, a := range v.Reconcile.Accounts {
		name := a.Name
		if name == "" {
			name = uistate.T("investments.reconcileUnnamed")
		}
		if a.BalanceBehind {
			lines = append(lines, uistate.T("investments.reconcileAcctBehind",
				name, fmtSignedMoney(a.SecuritiesMinor, v.Sym, v.Dec), fmtSignedMoney(-a.UntrackedMinor, v.Sym, v.Dec)))
			continue
		}
		lines = append(lines, uistate.T("investments.reconcileAcctLine",
			name, fmtSignedMoney(a.SecuritiesMinor, v.Sym, v.Dec),
			fmtSignedMoney(a.UntrackedMinor, v.Sym, v.Dec), fmtSignedMoney(a.BalanceMinor, v.Sym, v.Dec)))
	}
	return strings.Join(lines, "\n")
}

// --- invest-summary --------------------------------------------------------------

// investSummaryWidget is the headline tile: total portfolio value in the display serif, the
// securities/traditional split, and gain / return / cost-basis chips (securities-based).
func investSummaryWidget(props investPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	v := computeInvestView(props.App)
	if !v.HasAny {
		return Fragment()
	}
	gainTone := gainToneClass(v.SecSummary.TotalGainMinor)

	// C360: with no tracked holdings the securities KPIs are all zero, and a
	// "RETURN 0.00% · GAIN/LOSS $0.00" row sitting beside a "▲ +11.5%" growth
	// figure reads as a contradiction rather than as an absence. A household
	// whose investment accounts are balance-tracked has no positions to summarise;
	// the row goes away rather than reporting zeroes about nothing.
	var chips ui.Node = Fragment()
	if len(v.Securities) > 0 {
		chips = Div(css.Class("debt-chips"),
			Div(css.Class("debt-stat"),
				Div(css.Class("debt-stat-label", tw.TextDim), uistate.T("investments.totalGain")),
				Div(ClassStr("debt-stat-value "+tw.Fold(tw.FontDisplay)+" "+tw.ColorClass(gainTone)),
					fmtSignedMoney(v.SecSummary.TotalGainMinor, v.Sym, v.Dec))),
			Div(css.Class("debt-stat"),
				Div(css.Class("debt-stat-label", tw.TextDim), uistate.T("investments.returnPct")),
				Div(ClassStr("debt-stat-value "+tw.Fold(tw.FontDisplay)+" "+tw.ColorClass(gainTone)),
					fmt.Sprintf("%.2f%%", v.SecSummary.ReturnPct))),
			Div(css.Class("debt-stat"),
				Div(css.Class("debt-stat-label", tw.TextDim), uistate.T("investments.totalCost")),
				Div(css.Class("debt-stat-value", tw.FontDisplay), fmtSignedMoney(v.SecSummary.TotalCostMinor, v.Sym, v.Dec))),
		)
	}

	body := Div(css.Class("inv-hero"), Attr("id", "sec-overview"),
		Div(css.Class("inv-hero-main"),
			Div(css.Class("inv-hero-label", tw.TextDim), uistate.T("investments.portfolioValue")),
			Div(css.Class("inv-hero-value", tw.FontDisplay), Attr("data-testid", "invest-total"),
				IfElse(v.TotalKnown, Text(fmtSignedMoney(v.TotalValueMinor, v.Sym, v.Dec)), Text(uistate.T("investments.totalUnavailable")))),
			If(investHasReconcile(v),
				Fragment(
					P(css.Class("inv-hero-sub", tw.TextDim), Attr("data-testid", "invest-reconcile"),
						Title(investReconcileTitle(v)), investReconcileLine(v)),
					P(css.Class("t-caption", tw.TextDim), Style(map[string]string{"margin": "var(--space-1) 0 0"}),
						uistate.T("investments.reconcileNetWorthNote")),
				)),
			If(v.TotalKnown && len(v.Securities) > 0 && !v.ReconcileKnown,
				P(css.Class("inv-hero-sub", tw.TextDim), Attr("data-testid", "invest-reconcile-unavailable"), uistate.T("investments.reconcileUnavailable"))),
			If(!v.TotalKnown,
				P(css.Class("inv-hero-sub", tw.TextDim), Attr("data-testid", "invest-total-unavailable"), uistate.T("investments.totalUnavailableDetail"))),
			If(v.TotalKnown && !investHasReconcile(v),
				P(css.Class("inv-hero-sub", tw.TextDim),
					uistate.T("investments.splitLine",
						fmtSignedMoney(v.SecSummary.TotalValueMinor, v.Sym, v.Dec),
						fmtSignedMoney(v.TradValueMinor, v.Sym, v.Dec)))),
			investOwnerLink("/networth", uistate.T("debt.linkNetWorth")),
		),
		chips,
	)
	return uiw.Widget(uiw.WidgetProps{
		ID: "invest-summary", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: body,
	})
}

// --- invest-growth ---------------------------------------------------------------

// growthCutoffs returns the timeline points (and their captions) for the growth chart over
// the given window: weekly points for a 1-month view, monthly points for 6/12 months. The
// last cutoff is now+1 day so today's activity is included in the final value.
func growthCutoffs(now time.Time, months int) ([]time.Time, []string) {
	if months <= 1 {
		cs := make([]time.Time, 0, 5)
		labels := make([]string, 0, 5)
		for i := 4; i >= 1; i-- {
			d := now.AddDate(0, 0, -7*i)
			cs = append(cs, d)
			labels = append(labels, d.Format("Jan 2"))
		}
		cs = append(cs, now.AddDate(0, 0, 1))
		labels = append(labels, now.Format("Jan 2"))
		return cs, labels
	}
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	cs := make([]time.Time, 0, months+1)
	labels := make([]string, 0, months+1)
	for i := months; i >= 0; i-- {
		m := first.AddDate(0, -i, 0)
		cs = append(cs, m)
		labels = append(labels, m.Format("Jan"))
	}
	cs[len(cs)-1] = now.AddDate(0, 0, 1)
	labels[len(labels)-1] = now.Format("Jan")
	return cs, labels
}

// investGrowthWidget charts the investment portfolio's value over time with a 1M / 6M / 1Y
// window toggle. The series is the investment accounts' recorded value at each point (via
// the ledger), so it reflects contributions and value updates — the honest growth history.
func investGrowthWidget(props investPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	monthsAtom := uistate.UseInvestGrowthMonths()
	months := monthsAtom.Get()
	if months != 1 && months != 6 && months != 12 {
		months = 12
	}

	app := props.App
	v := computeInvestView(app)
	if !v.HasAny {
		return Fragment()
	}
	base := v.Base
	rates := currency.Rates{Base: base, Rates: app.Settings().FXRates}
	var investAccts []domain.Account
	for _, a := range app.Accounts() {
		if !a.Archived && a.Type.IsInvestment() {
			investAccts = append(investAccts, a)
		}
	}
	now := time.Now()
	cutoffs, labels := growthCutoffs(now, months)
	series, seriesErr := ledger.AccountNetValueSeries(investAccts, app.Transactions(), cutoffs, rates)
	growth := portfolio.GrowthChangeFor(series)

	pts := make([]chartspec.Point, len(series))
	valueLabels := make([]string, len(series))
	for i, m := range series {
		pts[i] = chartspec.Point{X: float64(i), Y: currency.MajorFromMinor(m.Amount, base), Label: labels[i]}
		valueLabels[i] = fmtSignedMoney(m.Amount, v.Sym, v.Dec)
	}

	yFmt := ".2~s"
	if v.Sym == "$" {
		yFmt = "$.2~s"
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

	head := ui.CreateElement(investGrowthHeadline, investGrowthHeadlineProps{
		Change: growth, SeriesErr: seriesErr != nil, Symbol: v.Sym, Decimals: v.Dec,
		WindowControl: segToggle,
	})

	_ = uistate.UsePrefs().Get() // re-render when the accent/theme preference changes
	accent := chartLineColor(uistate.CurrentAccent())
	var chart ui.Node = Fragment()
	if seriesErr == nil && len(series) > 0 {
		chart = uiw.Chart(uiw.ChartProps{
			Spec: chartspec.Spec{Kind: chartspec.Area, Series: []chartspec.Series{
				{Name: uistate.T("investments.portfolioValue"), Color: accent, Points: pts},
			}, Y: chartspec.Axis{Format: yFmt}},
			Height: "240px", CurrencySymbol: v.Sym,
			Label: uistate.T("investments.growthChartLabel"),
		})
	}
	_ = valueLabels

	// C380: the growth line has no reference on its own. A user-imported
	// comparison series — the app has no market feed and is not getting one —
	// turns it into a comparison, stated in words rather than left as a gap the
	// reader has to eyeball between two lines.
	benchDates := make([]time.Time, 0, len(cutoffs))
	benchVals := make([]float64, 0, len(series))
	for i := range series {
		if seriesErr != nil {
			break
		}
		if i < len(cutoffs) {
			benchDates = append(benchDates, cutoffs[i])
			benchVals = append(benchVals, currency.MajorFromMinor(series[i].Amount, base))
		}
	}

	body := investSection("sec-growth", uistate.T("investments.growthTitle"), Fragment(),
		Div(css.Class("inv-growth"), head,
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "invest-growth-caption"),
				Style(map[string]string{"margin": "0 0 var(--space-2)"}), uistate.T("investments.growthCaption")),
			If(seriesErr != nil, P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "invest-growth-unavailable"), uistate.T("investments.growthUnavailable"))),
			chart,
			// FP-T1c: the chart is a balance line. Say what it actually RETURNED,
			// over exactly the window it plots.
			investReturnsReading(investAccts, app.Transactions(), cutoffs, series, base),
			ui.CreateElement(investBenchmarkPanel, benchmarkPanelProps{
				Dates: benchDates, Values: benchVals,
			})))
	return uiw.Widget(uiw.WidgetProps{
		ID: "invest-growth", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: body,
	})
}

// investGrowthHeadline renders the already-prepared portfolio growth facts. It
// owns no hooks and performs no financial arithmetic.
type investGrowthHeadlineProps struct {
	Change        portfolio.GrowthChange
	SeriesErr     bool
	Symbol        string
	Decimals      int
	WindowControl ui.Node
}

func investGrowthHeadline(props investGrowthHeadlineProps) ui.Node {
	current := ui.Node(P(css.Class("inv-growth-now", tw.FontDisplay), Attr("data-testid", "invest-growth-current-unavailable"), uistate.T("investments.growthUnavailable")))
	if !props.SeriesErr && props.Change.CurrentKnown {
		if value, err := formatGrowthMoney(props.Change.End.Amount, props.Symbol, props.Decimals); err == nil {
			current = Span(css.Class("inv-growth-now", tw.FontDisplay), Attr("data-testid", "invest-growth-now"), value)
		}
	}
	var change ui.Node = P(css.Class("inv-growth-delta", tw.TextDim), Attr("data-testid", "invest-growth-change-unavailable"), uistate.T("investments.growthChangeUnavailable"))
	if !props.SeriesErr && props.Change.DeltaKnown {
		delta, err := formatGrowthMoney(props.Change.Delta.Amount, props.Symbol, props.Decimals)
		if err == nil {
			arrow := "▲"
			if props.Change.Delta.Amount < 0 {
				arrow = "▼"
			}
			text := arrow + " " + delta
			if props.Change.PercentKnown {
				text = fmt.Sprintf("%s (%+.1f%%)", text, props.Change.Percent)
			} else {
				text += " · " + uistate.T("investments.growthPercentUnavailable")
			}
			tone := gainToneClass(props.Change.Delta.Amount)
			change = Span(ClassStr("inv-growth-delta "+tw.ColorClass(tone)), Attr("data-testid", "invest-growth-delta"), text)
		}
	}
	return Div(css.Class("inv-growth-head"),
		Div(css.Class("inv-growth-vals"), current, change), props.WindowControl)
}

// formatGrowthMoney keeps the chart's signed currency style while safely
// formatting every int64 value, including MinInt64.
func formatGrowthMoney(minor int64, symbol string, decimals int) (string, error) {
	formatted, err := money.FormatAccountingChecked(minor, decimals, symbol)
	if err != nil || minor >= 0 {
		return formatted, err
	}
	return "−" + strings.TrimSuffix(strings.TrimPrefix(formatted, "("), ")"), nil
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
		ui.CreateElement(holdingImportPanel, holdingImportProps{Accounts: props.App.Accounts()}),
	)
	return uiw.Widget(uiw.WidgetProps{
		ID: "invest-toolbar", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: toolbar,
	})
}

// --- invest-securities -----------------------------------------------------------

// investSecuritiesWidget is the per-ticker holdings tile: the security cards (or a first-run
// CTA / "add your first security" hint), plus the reveal-on-demand add-holding form.
func investSecuritiesWidget(props investPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	app := props.App
	v := computeInvestView(app)

	// No investment accounts at all → send the user to add one first.
	if !v.HasAny {
		body := investSection("sec-securities", uistate.T("investments.securitiesTitle"),
			investOwnerLink("/accounts", uistate.T("debt.linkAccounts")),
			ui.CreateElement(EmptyStateCTA, emptyCTAProps{
				Message: uistate.T("investments.noAccountsBody"), CTALabel: uistate.T("investments.addAccount"),
				AddTarget: "account", Icon: icon.TrendingUp}))
		return uiw.Widget(uiw.WidgetProps{
			ID: "invest-securities", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
			Body: body,
		})
	}

	holdingName := func(holdingID string) string {
		for _, h := range v.Securities {
			if h.ID == holdingID && h.Name != "" {
				return h.Name
			}
		}
		return uistate.T("investments.thisHolding")
	}
	onDelete := func(holdingID string) {
		name := holdingName(holdingID)
		uistate.ConfirmModal(uistate.T("investments.deleteConfirm", name), true, func(ok bool) {
			if !ok {
				return
			}
			if err := app.DeleteHolding(holdingID); err != nil {
				uistate.PostNotice(err.Error(), true)
				return
			}
			uistate.BumpDataRevision()
		})
	}
	// Closing is the sold-the-position path: same removal, but framed (and
	// confirmed) as a close, with a nudge to record the sale proceeds so the
	// account's cash reflects it.
	onClose := func(holdingID string) {
		name := holdingName(holdingID)
		uistate.ConfirmModalLabeled(uistate.T("investments.closeConfirm", name), uistate.T("investments.closeConfirmBtn"), false, func(ok bool) {
			if !ok {
				return
			}
			if err := app.DeleteHolding(holdingID); err != nil {
				uistate.PostNotice(err.Error(), true)
				return
			}
			uistate.PostNotice(uistate.T("investments.closedNotice", name), false)
			uistate.BumpDataRevision()
		})
	}

	// FP-T2c: record a new price and the date it was true. Replace-by-ID through
	// PutHolding, so every other field on the position survives untouched — the
	// old path (delete and re-add) lost the cost basis, the sector and the
	// expense ratio every time somebody updated a number.
	onPrice := func(h domain.Holding, priceMinor int64, asOf time.Time) {
		h.CurrentPriceMinorPerShare = priceMinor
		h.PriceAsOf = asOf
		if err := app.PutHolding(h); err != nil {
			uistate.PostNotice(err.Error(), true)
			return
		}
		uistate.BumpDataRevision()
	}

	// FP-T1f: what each position has paid out. Gathered once for the whole list
	// rather than per row — a per-row scan of every transaction would be the same
	// work repeated for each holding.
	invAcctIDs := make(map[string]bool, 4)
	for _, a := range app.Accounts() {
		if !a.Archived && a.Type.IsInvestment() {
			invAcctIDs[a.ID] = true
		}
	}
	incomeRates := currency.Rates{Base: v.Base, Rates: app.Settings().FXRates}
	// Five years back: long enough that a yield-on-cost means something, short
	// enough that a position's ancient history does not dominate a reading about
	// what it pays now.
	incomeSummary := investincome.Gather(app.Transactions(), invAcctIDs,
		time.Now().AddDate(-5, 0, 0), time.Now().AddDate(0, 0, 1), incomeRates)

	// FP-T1f: record a payout as a real income transaction, tagged to the
	// position. A tag, not a separate ledger: the money genuinely arrived in the
	// account, and a parallel record of it would drift from the balance.
	onRecordIncome := func(h domain.Holding, amountMinor int64, when time.Time, note string) {
		desc := uistate.T("income.defaultDesc", h.Name)
		if note != "" {
			desc = note
		}
		t := domain.Transaction{
			ID: id.NewWithPrefix("txn"), AccountID: h.AccountID, HoldingID: h.ID,
			Date: when, Desc: desc, Payee: h.Name,
			Amount: money.New(amountMinor, v.Base), Source: domain.TxnSourceManual,
		}
		if err := app.PutTransaction(t); err != nil {
			uistate.PostNotice(err.Error(), true)
			return
		}
		uistate.PostNotice(uistate.T("income.recorded",
			fmtSignedMoney(amountMinor, v.Sym, v.Dec), h.Name), false)
		uistate.BumpDataRevision()
	}

	// FP-T1d: persist a changed purchase history.
	onSaveHolding := func(h domain.Holding) {
		if err := app.PutHolding(h); err != nil {
			uistate.PostNotice(err.Error(), true)
			return
		}
		uistate.BumpDataRevision()
	}

	// FP-T1d: record a disposal. The sale is written FIRST, because it is the
	// record that has to survive — the position it came from is routinely deleted
	// a line later, and a crash between the two should lose the position, not the
	// only account of what it earned.
	onSell := func(h domain.Holding, sale taxlot.Sale, remaining []taxlot.Lot,
		when time.Time, method taxlot.Method) {

		rec := domain.RealizedSale{
			ID: id.NewWithPrefix("sale"), AccountID: h.AccountID, HoldingID: h.ID,
			// Name and ticker are COPIED, not referenced: the holding is usually
			// gone afterwards, and a sale that cannot say what was sold is not a
			// record of anything.
			Ticker: h.Ticker, Name: h.Name, Date: when, Shares: sale.SharesSold,
			ProceedsMinor: sale.ProceedsMinor, BasisMinor: sale.BasisMinor,
			GainMinor:          sale.GainMinor,
			ShortTermGainMinor: sale.ShortTermGainMinor,
			LongTermGainMinor:  sale.LongTermGainMinor,
			Method:             string(method),
		}
		if err := app.PutRealizedSale(rec); err != nil {
			uistate.PostNotice(err.Error(), true)
			return
		}
		next := portfolio.ApplyLots(h, remaining)
		if next.Shares <= 0 {
			if err := app.DeleteHolding(h.ID); err != nil {
				uistate.PostNotice(err.Error(), true)
				return
			}
		} else if err := app.PutHolding(next); err != nil {
			uistate.PostNotice(err.Error(), true)
			return
		}
		uistate.PostNotice(uistate.T("sell.recorded", h.Name,
			fmtSignedMoney(sale.GainMinor, v.Sym, v.Dec)), false)
		uistate.BumpDataRevision()
	}

	var listBody ui.Node
	if len(v.Securities) == 0 {
		listBody = P(css.Class("empty"), Attr("data-testid", "invest-no-securities"), uistate.T("investments.emptyHoldings"))
	} else {
		total := v.SecSummary.TotalValueMinor
		rows := MapKeyed(v.Securities, func(h domain.Holding) any { return h.ID }, func(h domain.Holding) ui.Node {
			weight := 0.0
			if total != 0 {
				weight = float64(portfolio.HoldingValueMinor(portfolio.FromDomain(h))) / float64(total) * 100
			}
			return ui.CreateElement(holdingRow, holdingRowProps{H: h, Sym: v.Sym, Dec: v.Dec, WeightPct: weight, OnClose: onClose, OnDelete: onDelete, OnPrice: onPrice,
				Base: v.Base, OnSaveHolding: onSaveHolding, OnSell: onSell,
				Income: incomeSummary.ByHolding[h.ID], OnRecordIncome: onRecordIncome})
		})
		listBody = Div(css.Class("inv-list"), rows)
	}

	// The add-security form is a shell-root flip modal (InvestAddHost), opened by the
	// toolbar's Add button — not rendered inline here.
	body := investSection("sec-securities", uistate.T("investments.securitiesTitle"),
		investOwnerLink("/accounts", uistate.T("debt.linkAccounts")),
		listBody)
	return uiw.Widget(uiw.WidgetProps{
		ID: "invest-securities", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: body,
	})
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

// investAllocationWidget shows the securities allocation two ways: by security type and by
// asset class, as labelled weight bars.
func investAllocationWidget(props investPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	v := computeInvestView(props.App)
	if len(v.Securities) == 0 {
		return Fragment()
	}
	body := investSection("sec-allocation", uistate.T("investments.allocationTitle"), Fragment(),
		Fragment(
			// C378: the one portfolio cost that never appears as a transaction — the
			// fund deducts it internally, so nothing in the ledger will ever show it.
			// Silent when no ratio is recorded anywhere: an unrated portfolio is
			// unknown, not free, and printing "$0/yr" would say the opposite.
			investFeeLine(v),
			Div(css.Class("inv-alloc-cols"),
				allocColumn(uistate.T("investments.byType"), v.AllocType, v.Sym, v.Dec, true),
				allocColumn(uistate.T("investments.byClass"), v.AllocClass, v.Sym, v.Dec, false),
				// C377: sector and geography. Shown only once at least one holding
				// carries the dimension — a column that is 100% "unclassified" tells
				// the reader nothing they did not already know, and four columns of
				// which two are empty is worse than two.
				If(allocClassified(v.AllocSector),
					allocColumn(uistate.T("investments.bySector"), v.AllocSector, v.Sym, v.Dec, false)),
				If(allocClassified(v.AllocRegion),
					allocColumn(uistate.T("investments.byRegion"), v.AllocRegion, v.Sym, v.Dec, false)),
			)))
	return uiw.Widget(uiw.WidgetProps{
		ID: "invest-allocation", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: body,
	})
}

// allocColumn renders one titled allocation list (weight bars). When typed, the label is
// mapped through the security-type i18n labels; otherwise the raw asset-class label is shown.
func allocColumn(title string, weights []portfolio.Weight, sym string, dec int, typed bool) ui.Node {
	rows := []any{css.Class("inv-alloc-list")}
	for _, w := range weights {
		label := w.Label
		if typed {
			label = securityTypeLabel(domain.SecurityType(w.Label))
		} else if label == "other" || label == "" {
			label = uistate.T("investments.assetClassOther")
		}
		pct := w.Pct
		if pct > 100 {
			pct = 100
		}
		rows = append(rows, Div(css.Class("inv-alloc-row"),
			Div(css.Class("inv-alloc-head"),
				Span(css.Class("inv-alloc-label"), label),
				Span(css.Class("inv-alloc-val", tw.TextDim), fmt.Sprintf("%.1f%% · %s", w.Pct, fmtSignedMoney(w.ValueMinor, sym, dec)))),
			Div(css.Class("inv-alloc-track"),
				Div(css.Class("inv-alloc-fill"), Attr("style", fmt.Sprintf("width:%.1f%%", pct)))),
		))
	}
	return Div(css.Class("inv-alloc-col"),
		Div(css.Class("inv-alloc-title", tw.TextDim), title),
		Div(rows...),
	)
}

// --- invest-rebalance (C379) ------------------------------------------------------

// investRebalanceWidget shows how far the portfolio has drifted from the
// household's own target allocation, and what would close the gap.
//
// Every figure here is VIRTUAL, in the same sense as the goals set-asides: the
// app has no brokerage connection and will never place a trade, so a "move" is a
// sentence about what could be done, never an instruction it carries out. The
// copy says so once, plainly, rather than leaving the reader to infer it from
// the absence of a button.
//
// The section is silent until targets exist. An empty target set is not "target
// everything at zero" — showing 100% drift against nothing would be an alarm
// about a decision the household has not made yet.
func investRebalanceWidget(props investPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	v := computeInvestView(props.App)
	targets := uistate.LoadRebalanceTargets()
	if len(v.Securities) == 0 || len(targets) == 0 {
		return Fragment()
	}
	plan := portfolio.Rebalance(portfolio.FromDomainSlice(v.Securities), targets)

	rows := []any{css.Class("inv-alloc-list")}
	for _, d := range plan.Drifts {
		label := d.AssetClass
		if label == "other" || label == "" {
			label = uistate.T("investments.assetClassOther")
		}
		// The bar shows the CURRENT weight with a tick at the target, the same
		// value-on-a-scale reading the health factors use — a bar whose length was
		// the drift would make "on target" render as nothing at all.
		cur := d.CurrentPct
		if cur > 100 {
			cur = 100
		}
		tick := d.TargetPct
		if tick > 100 {
			tick = 100
		}
		tone := "inv-drift-under"
		if d.Overweight() {
			tone = "inv-drift-over"
		}
		move := uistate.T("investments.driftOnTarget")
		if d.DeltaMinor != 0 {
			key := "investments.driftAdd"
			if d.Overweight() {
				key = "investments.driftTrim"
			}
			move = uistate.T(key, fmtSignedMoney(absMinor(d.DeltaMinor), v.Sym, v.Dec))
		}
		rows = append(rows, Div(css.Class("inv-alloc-row"), Attr("data-testid", "inv-drift-"+nameSlug(d.AssetClass)),
			Div(css.Class("inv-alloc-head"),
				Span(css.Class("inv-alloc-label"), label),
				Span(ClassStr("inv-alloc-val "+tone),
					fmt.Sprintf("%.1f%% / %.0f%%", d.CurrentPct, d.TargetPct))),
			Div(css.Class("inv-alloc-track"),
				Div(css.Class("inv-alloc-fill"), Attr("style", fmt.Sprintf("width:%.1f%%", cur))),
				Div(css.Class("inv-drift-tick"), Attr("style", fmt.Sprintf("left:%.1f%%", tick)))),
			Span(css.Class("t-caption", tw.TextFaint), move),
		))
	}

	body := investSection("sec-rebalance", uistate.T("investments.rebalanceTitle"), Fragment(),
		Fragment(
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "inv-rebalance-virtual"),
				uistate.T("investments.rebalanceVirtual")),
			Div(rows...),
			P(css.Class("t-caption", tw.TextFaint), Attr("data-testid", "inv-rebalance-total"),
				uistate.T("investments.rebalanceTotal",
					fmtSignedMoney(plan.TotalMinor, v.Sym, v.Dec),
					fmt.Sprintf("%.1f", plan.MaxDriftPct))),
		))
	return uiw.Widget(uiw.WidgetProps{
		ID: "invest-rebalance", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: body,
	})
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

// allocClassified reports whether an allocation dimension has anything in it
// beyond the unclassified bucket (C377).
//
// Sector and region are filled in by hand — nothing classifies a position
// automatically — so a household that has not touched them would otherwise get
// two columns reading "unclassified 100%", which says nothing they did not
// already know and crowds out the two columns that do.
func allocClassified(ws []portfolio.Weight) bool {
	for _, w := range ws {
		if w.Label != portfolio.Unclassified {
			return true
		}
	}
	return false
}

// investFeeLine states what the funds cost to hold each year (C378).
//
// An expense ratio is deducted inside the fund, so it never reaches the ledger
// and no amount of categorising will surface it — a household can hold an
// expensive fund for a decade with nothing anywhere saying so. The line is
// silent when no holding carries a ratio, because an unrated portfolio is
// UNKNOWN rather than free, and it qualifies itself when the ratios cover only
// part of the portfolio: a weighted average over a third of the value is not a
// portfolio-wide figure, and showing one without saying so invites reading it
// as though it were.
func investFeeLine(v investView) ui.Node {
	if !v.Fees.Known() {
		return Fragment()
	}
	line := uistate.T("investments.feeDrag",
		fmtSignedMoney(v.Fees.AnnualMinor, v.Sym, v.Dec),
		fmt.Sprintf("%.2f", v.Fees.WeightedBps/100))
	if !v.Fees.Complete() {
		line += " " + uistate.T("investments.feeDragPartial", int(v.Fees.CoveragePct()+0.5))
	}
	return P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "invest-fee-drag"), line)
}
