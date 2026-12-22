// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// debtOwnerLink renders a section's "manage this on its own page" link — a quiet anchor to
// the screen that owns the section's data (accounts, net worth, allocate, planning), so a
// user can jump from a read-only debt view to where they edit the underlying records.
func debtOwnerLink(route, label string) ui.Node {
	return A(css.Class("debt-owner-link"), Href(uistate.RoutePath(route)),
		Attr("data-testid", "debt-link-"+route),
		Span(label),
		uiw.Icon(icon.ChevronRight, css.Class(tw.ShrinkO, tw.W3, tw.H3)),
	)
}

// debtSection wraps a debt tile's body with a serif section title (and an optional
// owning-page link on the right) instead of the boxy EntityListSection card — the tile's
// own .w frame is the container, so the panels inside (which build their own grouping cards)
// don't sit in a redundant double frame. The id is the scroll anchor the jump-nav targets.
func debtSection(id, title string, action, body ui.Node) ui.Node {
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

// smoothScrollToSection immediately smooth-scrolls the section with the given id to the top
// of the viewport. Unlike the shared scrollToID (insights.go), it has no 400ms delay and no
// highlight flash — a jump-nav click should move the moment it's pressed and land the
// section heading at the top (scroll-margin-top gives it room under the sticky topbar).
func smoothScrollToSection(id string) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return
	}
	el := doc.Call("getElementById", id)
	if !el.Truthy() {
		return
	}
	el.Call("scrollIntoView", js.ValueOf(map[string]any{"behavior": "smooth", "block": "start"}))
}

// debtJumpItem is one jump-nav link. Its own component so the per-link OnClick hook sits at
// a stable position when the parent maps over a variable-length section list.
type debtJumpProps struct {
	Label    string
	TargetID string
}

func debtJumpItem(props debtJumpProps) ui.Node {
	onClick := ui.UseEvent(Prevent(func() { smoothScrollToSection(props.TargetID) }))
	return Button(css.Class("debt-jump-link"), Type("button"),
		Attr("data-testid", "debt-jump-"+props.TargetID), OnClick(onClick), props.Label)
}

type debtSummaryProps struct{ App *appstate.App }
type debtToolbarProps struct{ App *appstate.App }
type debtListProps struct{ App *appstate.App }
type debtPanelProps struct{ App *appstate.App }

// --- shared debt view -----------------------------------------------------------

// debtView is what the debt tiles share: the kernel's figures about the debts and the saved plan, the
// bands that tint a card, and the engine variables that the formulas are built on.
type debtView struct {
	debt.OldPage
	Cfg  uistate.DebtConfig
	Vars map[string]float64
	Defs []customfields.Def
	// HasCC and HasLoans say which of the other panels have something to show.
	HasCC, HasLoans bool
	// Problem is why there are no figures, in words, or empty.
	Problem string
}

// Currency is the household's base currency.
func (v debtView) Currency() string { return v.Edit.Extra.Currency }

// saved is what the saved order leads to.
func (v debtView) saved() debt.OldOrder {
	if v.Edit.By == debt.ByBalance {
		return v.Balance
	}
	return v.Rate
}

// debtFree is the month in which the saved plan ends, or empty.
func (v debtView) debtFree() string {
	if v.Plan == nil || v.Plan.Chosen.Done.IsZero() {
		return ""
	}
	return v.Plan.Chosen.Done.Format("January 2006")
}

// notCounted names what the totals leave out: currencies without an exchange rate and accounts whose
// balance cannot be worked out.
func (v debtView) notCounted() string {
	return strings.Join(append(slices.Clone(v.Owed.Missing), v.Unknown...), ", ")
}

// debtViewCache keeps the last figures read, so that the tiles of one page do not each read them.
var debtViewCache = newViewCache[debtView]()

// computeDebtView returns them, read again only after something changed. The saved plan is one of the
// values of the household, and saving one does not raise the revision of the data by itself.
func computeDebtView(app *appstate.App) debtView {
	host, err := uistate.Kernel()
	if err != nil {
		return debtView{Problem: uistate.T("debt.unavailable")}
	}
	cfg := uistate.DebtConfigGet()
	key := revKey(app) + "|" + host.Kernel.Today().Format("2006-01-02") + "|" + fmt.Sprintf("%v", cfg)
	if view, ok := debtViewCache.Get(key); ok {
		return view
	}
	page, err := host.OldDebt.OldPage(context.Background())
	if err != nil {
		return debtView{Problem: uistate.T("debt.unavailable")}
	}
	view := debtView{OldPage: page, Cfg: cfg, Vars: liveEngineVars(app), Defs: app.CustomFieldDefsFor("account")}
	for _, d := range page.Debts {
		view.HasCC = view.HasCC || d.Account.Type == domain.TypeCreditCard
		view.HasLoans = view.HasLoans || isInstallmentLoan(d.Account.Type)
	}
	debtViewCache.Set(key, view)
	return view
}

// --- debt-summary ---------------------------------------------------------------

// debtSummaryWidget is the headline tile: the total owed in the display serif, the
// projected debt-free date, and engine-computed ratio chips (credit utilization,
// minimum payments per month, debt-to-asset, debt count). Renders nothing when there are
// no debts (the list tile owns the celebratory empty state).
func debtSummaryWidget(props debtSummaryProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	v := computeDebtView(props.App)
	if v.Problem != "" {
		return debtTile("debt-summary", P(css.Class("err"), Attr("role", "alert"), Attr("data-testid", "debt-problem"), v.Problem))
	}
	if len(v.Debts) == 0 {
		return Fragment()
	}

	// The debt-free date is the plan's date, and the plan covers only the included
	// debts. When something is excluded (a mortgage, by default), pairing the full
	// total with that date reads as "all of it clears by then" — so say the scope
	// out loud: what the plan clears, and how much sits outside it.
	var freeLine ui.Node = Fragment()
	if free := v.debtFree(); free != "" {
		if v.Count < v.owing() {
			freeLine = Fragment(
				P(css.Class("debt-hero-sub", tw.FontDisplay), Attr("data-testid", "debt-plan-scope"),
					uistate.T("debt.planClearsBy", fmtMoney(v.Planned.Amount), free)),
				If(v.Outside.Amount.IsPositive(), P(css.Class("debt-hero-note", tw.TextDim), uistate.T("debt.planExcludes", fmtMoney(v.Outside.Amount)))),
			)
		} else {
			freeLine = P(css.Class("debt-hero-sub", tw.FontDisplay), Attr("data-testid", "debt-plan-scope"),
				uistate.T("debt.debtFreeBy", free))
		}
	}

	// How much of the cards is used still comes from the formula variables; the rest is the kernel's.
	util := v.Vars["credit_utilization"]
	debtHeroStat := func(label, value, extraCls string) ui.Node {
		cls := "debt-stat"
		if extraCls != "" {
			cls += " " + extraCls
		}
		return uiw.StatTile(uiw.StatTileProps{
			Label:      label,
			Value:      value,
			Class:      cls,
			LabelClass: "debt-stat-label " + tw.Fold(tw.TextDim),
			ValueClass: "debt-stat-value " + tw.Fold(tw.FontDisplay),
		})
	}
	chips := Div(css.Class("debt-chips"),
		If(v.Vars["credit_limit_total"] > 0,
			debtHeroStat(uistate.T("debt.creditUtilization"), fmt.Sprintf("%.0f%%", util), "debt-band-"+v.Cfg.UtilizationBand(util))),
		debtHeroStat(uistate.T("debt.minPaymentsMonthly"), fmtMoney(v.Minimums.Amount), ""),
		If(v.Assets.Amount.IsPositive(), debtHeroStat(uistate.T("debt.debtToAsset"), fmt.Sprintf("%d%%", v.Share), "")),
		debtHeroStat(uistate.T("debt.debtsCount"), strconv.Itoa(v.owing()), ""),
	)
	missing, owed := v.notCounted(), fmtMoney(v.Owed.Amount)
	if missing != "" && v.Owed.Amount.IsZero() {
		owed = "—" // nothing could be counted, which is not the same as owing nothing
	}
	return debtTile("debt-summary", Div(css.Class("debt-hero"), Attr("id", "sec-overview"),
		Div(css.Class("debt-hero-main"),
			Div(css.Class("debt-hero-label", tw.TextDim), uistate.T("debt.totalOwed")),
			Div(css.Class("debt-hero-value neg", tw.FontDisplay), Attr("data-testid", "debt-total-owed"), owed),
			If(missing != "", P(css.Class("debt-hero-note", tw.TextDim), Attr("data-testid", "debt-not-counted"), uistate.T("debt.notCounted", missing))),
			freeLine,
			// The Net worth page owns the assets-vs-liabilities picture the debt-to-asset
			// chip summarizes — link there.
			debtOwnerLink("/networth", uistate.T("debt.linkNetWorth")),
		),
		chips,
	))
}

// owing is how many debts something is owed on.
func (v debtView) owing() int {
	count := 0
	for _, d := range v.Debts {
		if d.Owed == nil || d.Owed.IsPositive() {
			count++
		}
	}
	return count
}

// debtTile is the frame of a tile over the whole width of the page.
func debtTile(id string, body ui.Node) ui.Node {
	return uiw.Widget(uiw.WidgetProps{
		ID: id, Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true, Body: body,
	})
}

// --- debt-toolbar ---------------------------------------------------------------

// debtToolbarWidget is the actions row: a "Debt metrics" FormulaBuilder reveal toggle
// (parity with budgets/goals), a link to manage the underlying accounts, and the primary
// "Add debt" action.
func debtToolbarWidget(props debtToolbarProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	formulasAtom := uistate.UseDebtShowFormulas()
	onToggleFormulas := ui.UseEvent(Prevent(func() { formulasAtom.Set(!formulasAtom.Get()) }))
	addDebt := ui.UseEvent(Prevent(func() { uistate.SetAddTarget("debt") }))

	formulasLabel := uistate.T("debt.metricsShow")
	if formulasAtom.Get() {
		formulasLabel = uistate.T("debt.metricsHide")
	}
	metricsCls := "strip-toggle"
	if formulasAtom.Get() {
		metricsCls += " is-on"
	}

	// Jump-nav: a row of section links so a user can skip straight to the widget they want
	// (only the sections that actually render are listed). Each link scrolls its anchor into
	// view. Built as a variable-length list, so each link is its own hook-owning component.
	view := computeDebtView(props.App)
	jumps := []debtJumpProps{{uistate.T("debt.jumpOverview"), "sec-overview"}}
	if len(view.Debts) > 0 {
		jumps = append(jumps,
			debtJumpProps{uistate.T("debt.jumpWatchouts"), "sec-watchouts"},
			debtJumpProps{uistate.T("debt.jumpLadder"), "sec-ladder"},
			debtJumpProps{uistate.T("debt.jumpTune"), "sec-tuner"},
			debtJumpProps{uistate.T("debt.jumpStrategy"), "sec-strategy"})
		if view.HasCC {
			jumps = append(jumps, debtJumpProps{uistate.T("debt.jumpCredit"), "sec-credit"})
		}
		if view.HasLoans {
			jumps = append(jumps, debtJumpProps{uistate.T("debt.jumpLoans"), "sec-loans"})
		}
		jumps = append(jumps, debtJumpProps{uistate.T("debt.jumpCalculator"), "sec-calculator"})
	}
	jumps = append(jumps, debtJumpProps{uistate.T("debt.jumpLearn"), "sec-learn"})
	var jumpNav ui.Node = Fragment()
	if len(jumps) > 1 {
		jumpNav = Div(css.Class("debt-jump"), Attr("aria-label", uistate.T("debt.jumpTo")),
			Span(css.Class("debt-jump-label"), uistate.T("debt.jumpTo")),
			MapKeyed(jumps, func(j debtJumpProps) any { return j.TargetID },
				func(j debtJumpProps) ui.Node { return ui.CreateElement(debtJumpItem, j) }),
		)
	}

	toolbar := Div(css.Class("filter-strip"),
		Div(css.Class("filter-strip-controls"),
			Button(css.Class(metricsCls), Type("button"), Attr("aria-pressed", ariaBool(formulasAtom.Get())),
				Attr("data-testid", "debt-toggle-formulas"), Title(uistate.T("debt.metricsTitle")),
				OnClick(onToggleFormulas), Text(formulasLabel)),
			A(css.Class("btn btn-tool"), Href(uistate.RoutePath("/accounts")),
				uiw.Icon(icon.Landmark, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
				Span(uistate.T("debt.manageAccounts")),
				Span(css.Class("bt-kind"), Attr("aria-hidden", "true"), "↗")),
		),
		Button(css.Class("btn btn-primary btn-tool", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
			Attr("data-testid", "debt-add"), Title(uistate.T("debt.addDebtTitle")), OnClick(addDebt),
			uiw.Icon(icon.Plus, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
			Span(uistate.T("debt.addDebt"))),
	)
	return debtTile("debt-toolbar", Fragment(jumpNav, toolbar))
}

// --- debt-list ------------------------------------------------------------------

// debtListWidget is the payoff-ladder tile: the liability DebtRow cards in payoff order,
// or the celebratory "no debts" empty state. It owns the per-row callbacks (view / edit /
// toggle-in-plan).
func debtListWidget(props debtListProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	app := props.App
	nav := router.UseNavigate()
	txFilter := uistate.UseTxFilter()
	acctEditAtom := uistate.UseAccountEdit()
	v := computeDebtView(app)
	if v.Problem != "" {
		return Fragment() // the summary says why
	}

	if len(v.Debts) == 0 {
		body := debtSection("sec-ladder", uistate.T("debt.whatYouOwe"),
			debtOwnerLink("/accounts", uistate.T("debt.linkAccounts")),
			P(css.Class("empty"), Attr("data-testid", "debt-empty"), uistate.T("debt.noDebts")))
		return debtTile("debt-list", body)
	}

	txns := app.Transactions()
	// viewBills drills to the transactions the user marked as bill payments toward a
	// liability — the "proof of payment" linkage shown on each debt card.
	onViewBills := func(accountID string) {
		f := uistate.TxFilter{BillAccount: accountID}.Normalize()
		txFilter.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	}

	onView := func(accountID string) {
		f := uistate.TxFilter{Account: accountID}.Normalize()
		txFilter.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	}
	onEdit := func(accountID string) {
		acctEditAtom.Set(uistate.AccountEdit{ID: accountID, Mode: uistate.AcctEditModeEdit})
	}
	onTogglePay := func(accountID string, include bool) {
		host, err := uistate.Kernel()
		if err == nil {
			_, err = host.Debt.SetInPlan(context.Background(), accountID, include)
		}
		if err != nil {
			uistate.PostNotice(uistate.KernelProblem(err), true)
		}
	}

	rows := MapKeyed(v.Debts, func(d debt.OldDebt) any { return d.Account.ID }, func(d debt.OldDebt) ui.Node {
		return ui.CreateElement(DebtRow, debtRowProps{
			Debt: d, Band: v.Cfg.UtilizationBand(float64(d.Used)), Defs: v.Defs,
			OnEdit: onEdit, OnView: onView, OnTogglePay: onTogglePay,
			BillPayment: ledger.BillPaymentForAccount(d.Account.ID, txns), OnViewBills: onViewBills,
		})
	})

	body := debtSection("sec-ladder", uistate.T("debt.payoffLadder"),
		debtOwnerLink("/accounts", uistate.T("debt.linkAccounts")),
		Div(css.Class("debt-list"), rows))
	return debtTile("debt-list", body)
}

// --- panel-wrapping tiles -------------------------------------------------------

// debtStrategyWidget hosts the shared snowball-vs-avalanche planner as a surface tile.
func debtStrategyWidget(props debtPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	view := computeDebtView(props.App)
	if view.Problem != "" {
		return Fragment() // the summary says why
	}
	return debtTile("debt-strategy", Div(Attr("id", "sec-strategy"), debtStrategyPanel(view)))
}

// debtCreditWidget hosts the credit-card health panel (shown only when a card exists).
func debtCreditWidget(props debtPanelProps) ui.Node {
	// C359: the SUMMARY, not the whole panel. /debt was rendering /credit's page
	// verbatim, so two surfaces showed identical content and neither declared
	// what it was for. This page's question is "in what order do I pay these
	// off"; the card-habits score is context for that, and its own page is one
	// click away.
	body := debtSection("sec-credit", uistate.T("nav.credit"), debtOwnerLink("/accounts", uistate.T("debt.linkCards")), Fragment(
		P(css.Class("muted"), uistate.T("debt.creditSummarySub")),
		ui.CreateElement(CreditHealthPanel, CreditHealthPanelProps{Summary: true}),
	))
	return debtTile("debt-credit", body)
}

// debtLoansWidget hosts the installment-loans panel (shown only when a loan exists).
func debtLoansWidget(props debtPanelProps) ui.Node {
	body := debtSection("sec-loans", uistate.T("nav.loans"), debtOwnerLink("/accounts", uistate.T("debt.linkLoans")), Fragment(
		P(css.Class("muted"), uistate.T("screen.loansSub")),
		ui.CreateElement(LoansPanel, LoansPanelProps{}),
	))
	return debtTile("debt-loans", body)
}

// debtPayoffWidget hosts the manual single-debt payoff what-if calculator.
func debtPayoffWidget(props debtPanelProps) ui.Node {
	return debtTile("debt-payoff", Div(Attr("id", "sec-calculator"), ui.CreateElement(PayoffCalculatorPanel, props)))
}

// debtFormulaWidget is the opt-in "Debt metrics" tile (revealed by the toolbar toggle):
// the reusable FormulaBuilder over the live engine surface, so the debt_* variables (owed
// / APR / utilization / min payment), the debt aggregate atoms, and account custom fields
// (cf_acct_<key>) can all be computed over.
func debtFormulaWidget(props debtPanelProps) ui.Node {
	body := Div(
		P(css.Class("t-caption", tw.TextDim), Style(map[string]string{"margin": "0 0 var(--space-2)"}), uistate.T("debt.formulaHint")),
		ui.CreateElement(FormulaBuilder, FormulaBuilderProps{Title: uistate.T("debt.metricsTitle"), ShowSaved: true}),
	)
	return debtTile("debt-formula", body)
}

// debtSourceError is an error as the title of the figure that it left empty.
func debtSourceError(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// majorMoney converts a base-currency major-unit engine value into a money.Money, rounding
// to the currency's minor unit. The health analysis still reads its income that way.
func majorMoney(v float64, base string) money.Money {
	dec := currency.Decimals(base)
	mult := 1.0
	for i := 0; i < dec; i++ {
		mult *= 10
	}
	return money.New(int64(math.Round(v*mult)), base)
}
