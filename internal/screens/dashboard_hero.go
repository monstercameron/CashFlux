// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dashboardview"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/smartai"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// dashboardHero renders the EC4 home band that sits above the bento grid on
// the Dashboard. It delivers an immediate, glanceable summary of the
// household's financial position with no scrolling required.
//
// Two states:
//   - Empty dataset (no accounts, no transactions): a welcoming first-run hero
//     with the app value proposition, a "Load sample" primary CTA, and an
//     "Add your first account" secondary button. This is the commercial first
//     impression — calm, typographic, actionable.
//   - Non-empty dataset: a time-of-day greeting (Good morning/afternoon/evening
//     by local hour), the net-worth hero figure, a compact this-month stats row
//     (income / spending / net / savings rate from the memoized §1.6 selectors),
//     and two quick-action buttons (add transaction, add account).
//
// All text goes through uistate.T for i18n. Every button carries Type("button"),
// aria-label, and is keyboard-reachable (WCAG 2.1.1 / 4.1.2). No business
// logic — pure formatting delegated to the shared format helpers (fmtMoney,
// figTone) and pure-logic functions (ledger.SavingsRate).
func dashboardHero() ui.Node {
	_ = uistate.UseDataRevision().Get() // re-render after import / load-sample / wipe
	app := appstate.Default
	if app == nil {
		return Fragment()
	}

	accounts := app.Accounts()
	txns := app.Transactions()

	// Empty dataset → first-run welcome state, rendered by its own component so
	// its hooks occupy stable positions independent of the non-empty path.
	if len(accounts) == 0 && len(txns) == 0 {
		return ui.CreateElement(heroWelcome, struct{}{})
	}
	return ui.CreateElement(heroFinancialSummary, heroFinancialSummaryProps{App: app, Accounts: accounts, Transactions: txns})
}

type heroFinancialSummaryProps struct {
	App          *appstate.App
	Accounts     []domain.Account
	Transactions []domain.Transaction
}

// heroFinancialSummary owns every populated-state hook so loading or wiping a
// dataset cannot change dashboardHero's hook sequence.
func heroFinancialSummary(p heroFinancialSummaryProps) ui.Node {
	app, accounts, txns := p.App, p.Accounts, p.Transactions
	// Non-empty → compute headline figures from the memoized §1.6 selectors,
	// then delegate to heroSummary so its hooks are at stable positions.
	// The hero and bento tiles share the active account lens. A household-only
	// hero above scoped tiles made the same headline disagree on one screen.
	sc := uistate.UseActiveScope().Get()
	ids := scope.ResolveScope(accounts, sc, func(a domain.Account) string { return a.Institution })
	accounts = scope.ApplyScopeToAccounts(accounts, ids)
	txns = scope.ApplyScopeToTxns(txns, ids)
	scopeSig := fmt.Sprintf("%#v", sc)
	base := app.Settings().BaseCurrency
	if base == "" {
		base = "USD"
	}
	rates := currency.Rates{Base: base, Rates: app.Settings().FXRates}
	nw := useNetWorth(app, accounts, txns, rates)

	w := uistate.UsePeriod().Get()
	activeMember := uistate.UseActiveMember().Get()
	pr := uistate.UsePrefs().Get()
	start, end := w.Range()
	totals := usePeriodTotals(app, txns, start, end, rates, scopeSig)
	// The hero sparkline and budget summary are secondary to the net-worth figure
	// itself. Defer both behind one settle timer so the hero settles in a single
	// re-render instead of firing two back-to-back timers.
	heroReady := useAfterSettle("hero")
	sparkReady := heroReady
	budgetReady := heroReady
	hasMonthlyBudgets := false
	for _, b := range app.Budgets() {
		if b.Period == domain.PeriodMonthly && !b.IsSaving() {
			hasMonthlyBudgets = true
			break
		}
	}
	budgetSummary := heroBudgetSnapshot{HasBudgets: hasMonthlyBudgets, Loading: hasMonthlyBudgets}
	if budgetReady && budgetSummary.HasBudgets {
		budgetSummary = summarizeHeroBudgets(computeBudgetView(app, activeMember, w, pr, false))
	}

	incomeDisplay, spendingDisplay, netDisplay, netTone := "—", "—", "—", "text-dim"
	if totals.Known {
		incomeDisplay, spendingDisplay = fmtMoney(totals.Income), fmtMoney(totals.Expense)
		netDisplay, netTone = fmtMoney(totals.Net), figTone(totals.Net)
		if totals.Net.Amount > 0 {
			netDisplay = "+" + netDisplay
		}
	}

	// A trailing 6-month net-worth series powers the hero sparkline, and the change
	// since the start of the current month becomes the delta chip — both turn the
	// flat figure into a living, contextual headline. Both degrade gracefully: if
	// the series can't be computed the spark/chip simply don't render.
	now := budgetNow()
	trend := ui.UseMemo(func() dashboardview.NetWorthTrend {
		if !sparkReady || !nw.Complete() {
			return dashboardview.NetWorthTrend{}
		}
		return dashboardview.BuildNetWorthTrend(accounts, txns, rates, now)
	}, revKey(app), scopeSig, sparkReady, now.Format(dateutil.Layout))
	spark := trend.Spark
	var delta, deltaTone string
	if trend.Change.Known {
		delta, deltaTone = nwChangeSub(trend.Change)
	}
	// Paged to another period, the "▲ $X this month" chip would sit beside the
	// selected month's income/spending as if it belonged to that month — net
	// worth is position-as-of-today, so the chip says that instead (parity-scan
	// dashboard period contract).
	if now.Before(start) || !now.Before(end) {
		delta, deltaTone = uistate.T("dashboard.netWorthAsOfToday"), "text-dim"
	}

	// #76: a curated Focus view is about the day's few decisions — the hero drops
	// ~30% of its height there (no sparkline, tighter type/spacing via CSS).
	preset := uistate.LoadDashPreset()
	focused := preset != "" && preset != "default"
	netWorthTone := "text-dim"
	if nw.Complete() {
		netWorthTone = figTone(nw.Net)
	}

	return ui.CreateElement(heroSummary, heroSummaryProps{
		NetWorth:     netWorthFigure(nw),
		NetWorthTone: netWorthTone,
		NetWorthNote: netWorthDisclosure(nw),
		Income:       incomeDisplay,
		Spending:     spendingDisplay,
		Net:          netDisplay,
		NetTone:      netTone,
		SavingsPct:   totals.SavingsPercent,
		TotalsKnown:  totals.Known, SavingsKnown: totals.SavingsKnown(),
		PeriodLabel: w.Label(),
		Start:       start,
		End:         end,
		Spark:       spark,
		Delta:       delta,
		DeltaTone:   deltaTone,
		HasAccounts: len(accounts) > 0,
		Focused:     focused,
		Budget:      budgetSummary,
	})
}

type heroBudgetLimit struct {
	Name, Spent, Limit string
	Percent            int
	Hot                bool
}

type heroBudgetSnapshot struct {
	HasBudgets, Loading bool
	Period              string
	OnPace, Measured    int
	Total               int
	Limits              []heroBudgetLimit
}

// summarizeHeroBudgets reads the same effective statuses and daily pace marks as
// /budgets. It never adds category spending together: overlapping category
// budgets could otherwise make a household total count the same charge twice.
func summarizeHeroBudgets(v budgetView) heroBudgetSnapshot {
	pace := make(map[string]bool, len(v.PaceMark))
	for id, mark := range v.PaceMark {
		pace[id] = mark.Hot
	}
	model := dashboardview.SummarizeBudgets(v.Statuses, v.CatName, pace)
	out := heroBudgetSnapshot{HasBudgets: true, OnPace: model.OnPace, Measured: model.Measured, Total: model.Total}
	if !model.Period.IsZero() {
		out.Period = model.Period.Format("Jan 2006")
	}
	for _, limit := range model.Limits {
		name := limit.Name
		if name == "" {
			name = uistate.T("nav.budgets")
		}
		out.Limits = append(out.Limits, heroBudgetLimit{Name: name, Spent: fmtMoney(limit.Spent), Limit: fmtMoney(limit.Limit), Percent: limit.Percent, Hot: limit.Hot})
	}
	return out
}

// ---------------------------------------------------------------------------
// Non-empty summary hero
// ---------------------------------------------------------------------------

// heroSummaryProps carries the pre-formatted display values for the non-empty
// hero so the parent can call memoized selectors before rendering the component.
type heroSummaryProps struct {
	NetWorth                  string
	NetWorthTone              string // color token, e.g. "text-up" or "text-down"
	NetWorthNote              string // availability and intentional exclusion disclosure
	Income                    string
	Spending                  string
	Net                       string // formatted cash-flow net (income − spending)
	NetTone                   string // color token for the net figure
	SavingsPct                int64
	TotalsKnown, SavingsKnown bool
	// PeriodLabel names the window the four stats below cover ("Jul 2026"). The
	// row used to be captioned "this month" in a code comment and nowhere in the
	// UI, so a hero paged to March showed March's savings rate beside a health
	// score averaging the last three months, with nothing to tell them apart
	// (C342/C343).
	PeriodLabel string
	Start, End  time.Time
	Spark       []float64 // trailing 6-month net-worth series for the hero sparkline (nil → no chart)
	Delta       string    // formatted "▲ $X this month" net-worth change ("" → no chip)
	DeltaTone   string    // color token for the delta chip
	// HasAccounts demotes the "Add account" quick action once setup is done (#76):
	// with accounts in place it's a rare admin task that lives on /accounts, not a
	// daily entry point beside Add transaction.
	HasAccounts bool
	// Focused compacts the hero (~30% shorter via .home-hero--focused) while a
	// curated Focus preset is the active view (#76).
	Focused bool
	Budget  heroBudgetSnapshot
}

// heroSummary renders the non-empty hero: a time-of-day greeting, the
// net-worth hero figure, a this-month stats row, and quick-action buttons.
func heroSummary(props heroSummaryProps) ui.Node {
	// Greeting keyed on local wall-clock hour — no UTC offset needed here because
	// Go's time.Now() returns wall clock in the process's local timezone.
	greeting := uistate.T("home.greetingEvening")
	h := time.Now().Hour()
	switch {
	case h < 12:
		greeting = uistate.T("home.greetingMorning")
	case h < 17:
		greeting = uistate.T("home.greetingAfternoon")
	}

	// Quick-action handlers — declared unconditionally for stable hook ordering
	// (On*-hooks-in-loops rule: these hooks must be at fixed positions per render).
	openQuickAdd := ui.UseEvent(func() { uistate.SetQuickAdd(true) })
	openAddAccount := ui.UseEvent(func() { uistate.SetAddTarget("account") })
	nav := router.UseNavigate()
	openBudgets := ui.UseEvent(func() { nav.Navigate(uistate.RoutePath("/budgets")) })
	openAccounts := ui.UseEvent(func() { nav.Navigate(uistate.RoutePath("/accounts")) })
	txFilterAtom := uistate.UseTxFilter()
	openPeriodTxnsWithFlow := func(flow string) {
		f := uistate.TxFilter{Flow: flow}
		if !props.Start.IsZero() && !props.End.IsZero() {
			f.From = props.Start.Format(dateutil.Layout)
			f.To = props.End.AddDate(0, 0, -1).Format(dateutil.Layout)
		}
		nf := f.Normalize()
		txFilterAtom.Set(nf)
		uistate.PersistTxFilter(nf)
		nav.Navigate(uistate.RoutePath("/transactions"))
	}
	openIncome := ui.UseEvent(func() { openPeriodTxnsWithFlow("in") })
	openSpending := ui.UseEvent(func() { openPeriodTxnsWithFlow("out") })
	openTransactions := ui.UseEvent(func() { openPeriodTxnsWithFlow("") })
	openWidgets := ui.UseEvent(func() { nav.Navigate(uistate.RoutePath("/widget-manager")) })

	savingsStr := fmt.Sprintf("%d%%", props.SavingsPct)
	savingsTone := "text-up"
	switch {
	case props.SavingsPct < 0:
		savingsTone = "text-down"
	case props.SavingsPct < 10:
		savingsTone = "text-warn"
	}

	if !props.SavingsKnown {
		savingsStr, savingsTone = "—", "text-dim"
	}
	incomeTone, spendingTone := "text-up", "text-down"
	if !props.TotalsKnown {
		incomeTone, spendingTone = "text-dim", "text-dim"
	}

	// Optional delta chip ("▲ $X this month") and net-worth sparkline.
	var delta ui.Node = Fragment()
	if props.Delta != "" {
		delta = Span(ClassStr("home-hero-delta "+tw.ColorClass(props.DeltaTone)), props.Delta)
	}
	var spark ui.Node = Fragment()
	if len(props.Spark) >= 2 {
		spark = Div(css.Class("home-hero-spark"),
			uiw.AreaChart(uiw.AreaChartProps{
				Values: props.Spark, GradientID: "hero-spark", Width: 260, Height: 72,
				Label: uistate.T("home.netWorth"),
			}),
		)
	}

	heroCls := "home-hero home-hero--summary"
	if props.Budget.HasBudgets {
		heroCls += " home-hero--budgeted"
	}
	if props.Focused {
		heroCls += " home-hero--focused"
	}
	return Div(ClassStr(heroCls),
		// Top command row: greeting + date on left, Focus / Widgets / Edit layout / Add on right.
		Div(css.Class("dash-hero-bar"),
			Div(css.Class("home-hero-top"),
				H2(ClassStr("home-hero-greeting "+tw.Fold(tw.FontDisplay, tw.Font2XL, tw.LeadingTight, tw.TrackingTight)),
					greeting,
				),
				P(css.Class("home-hero-date"), time.Now().Format("Monday, January 2")),
			),
			Div(css.Class("home-hero-actions"),
				ui.CreateElement(dashPresetPicker, struct{}{}),
				Button(css.Class("btn", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
					Attr("data-testid", "dash-open-widgets"),
					Attr("title", uistate.T("dashboard.customize")),
					OnClick(openWidgets),
					uiw.Icon(icon.Sparkles, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
					Span(uistate.T("nav.widgetManager")),
				),
				ui.CreateElement(layoutEditToggle, struct{}{}),
				If(!props.HasAccounts,
					Button(css.Class("btn", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
						Attr("aria-label", uistate.T("home.quickAddAccountAria")),
						Attr("title", uistate.T("home.quickAddAccountAria")),
						Attr("data-testid", "hero-add-account"),
						OnClick(openAddAccount),
						uiw.Icon(icon.CreditCard, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
						Span(uistate.T("home.quickAddAccount")),
					),
				),
				Button(css.Class("btn btn-primary", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
					Attr("aria-label", uistate.T("home.quickAddTxnAria")),
					Attr("title", uistate.T("home.quickAddTxnAria")),
					Attr("data-testid", "hero-add-txn"),
					OnClick(openQuickAdd),
					uiw.Icon(icon.Plus, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
					Span(uistate.T("home.quickAddTxn")),
				),
			),
		),

		// Main glanceable grid: clickable Net worth headline + sparkline on left,
		// 2x2 clickable period KPI strip (Income / Spending / Net / Savings rate) on right.
		Div(css.Class("dash-hero-grid"),
			Div(css.Class("home-hero-main is-clickable"), Attr("role", "button"), Attr("tabindex", "0"),
				Attr("aria-label", uistate.T("home.netWorth")+" — "+props.NetWorth),
				OnClick(openAccounts),
				Div(css.Class("home-hero-nw-block"),
					Div(css.Class("dash-hero-nw-head"),
						Span(css.Class("home-hero-nw-label"),
							uistate.T("home.netWorth"),
							smartTooltipFor(uistate.LoadSmartSettings(), "networth", uistate.T("home.netWorth"), uistate.T("smart.tipNetWorth")),
						),
						Span(css.Class("dash-hero-drill"), Attr("aria-hidden", "true"), uistate.T("nav.accounts")+" →"),
					),
					Div(ClassStr("home-hero-nw-fig fig "+
						tw.Fold(tw.FontDisplay)+" "+
						tw.ColorClass(props.NetWorthTone)),
						Attr("data-countup", ""),
						Attr("data-testid", "hero-networth-value"),
						props.NetWorth,
					),
					delta,
					If(props.NetWorthNote != "", P(css.Class("t-caption", tw.TextDim), Attr("role", "status"), Attr("data-testid", "hero-networth-note"), props.NetWorthNote)),
				),
				spark,
			),
			Div(css.Class("dash-hero-kpis-wrap"),
				P(css.Class("home-hero-stats-window t-caption", tw.TextFaint),
					Attr("data-testid", "hero-stats-window"),
					uistate.T("home.statsWindow", props.PeriodLabel)),
				Div(css.Class("dash-hero-kpis"),
					heroClickableStat(uistate.T("home.income"), props.Income, incomeTone, openIncome),
					heroClickableStat(uistate.T("home.spending"), props.Spending, spendingTone, openSpending),
					heroClickableStat(uistate.T("home.net"), props.Net, props.NetTone, openTransactions),
					heroClickableStat(uistate.T("home.savingsRate"), savingsStr, savingsTone, openTransactions),
				),
			),
		),

		// Integrated monthly budget pace strip when monthly budgets are configured.
		If(props.Budget.HasBudgets,
			heroBudgetPanel(props.Budget, openBudgets),
		),

		If(!props.TotalsKnown, P(css.Class("t-caption", tw.TextDim), Attr("role", "status"), Attr("data-testid", "hero-totals-unavailable"), uistate.T("period.totalsUnavailable"))),
		If(props.TotalsKnown && !props.SavingsKnown, P(css.Class("t-caption", tw.TextDim), Attr("role", "status"), uistate.T("period.savingsUnavailable"))),

		// Quote of the day (opt-in AI Smart+ feature) — a calm footer ribbon.
		ui.CreateElement(heroQuote, struct{}{}),
	)
}

func heroClickableStat(label, value, tone string, onOpen ui.Handler) ui.Node {
	return Button(css.Class("dash-hero-kpi"), Type("button"), OnClick(onOpen),
		Span(css.Class("dash-hero-kpi-label"), label),
		Span(ClassStr("dash-hero-kpi-value fig "+tw.ColorClass(tone)), value),
	)
}

func heroBudgetPanel(p heroBudgetSnapshot, onOpen ui.Handler) ui.Node {
	rows := make([]ui.Node, 0, len(p.Limits))
	for _, limit := range p.Limits {
		pct := limit.Percent
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		fillClass := "home-hero-limit-fill"
		if limit.Hot || limit.Percent > 100 {
			fillClass += " is-hot"
		}
		rows = append(rows, Div(css.Class("home-hero-limit-row"),
			Div(css.Class("home-hero-limit-line"),
				Span(css.Class("home-hero-limit-name"), limit.Name),
				Span(css.Class("home-hero-limit-amount"), limit.Spent+" / "+limit.Limit),
			),
			Div(css.Class("home-hero-limit-track"), Attr("aria-hidden", "true"),
				Div(ClassStr(fillClass), Attr("style", fmt.Sprintf("width:%d%%", pct))),
			),
		))
	}
	pace := "—"
	detail := uistate.T("dashboard.budgetPaceOutside")
	if p.Loading {
		detail = uistate.T("dashboard.budgetPaceLoading")
	} else if p.Measured > 0 {
		pace = fmt.Sprintf("%d / %d", p.OnPace, p.Measured)
		detail = uistate.T("dashboard.budgetPaceDetail")
	} else if p.Total == 0 {
		detail = uistate.T("dashboard.budgetNoMonthly")
	}
	period := uistate.T("dashboard.budgetMonthly")
	if p.Period != "" {
		period += " · " + p.Period
	}
	return Div(css.Class("home-hero-stats-block home-hero-budget"), Attr("data-testid", "dashboard-budget-summary"),
		Div(css.Class("home-hero-budget-pace"),
			Span(css.Class("home-hero-budget-label"), uistate.T("dashboard.budgetPaceTitle")),
			Strong(css.Class("home-hero-budget-count"), pace),
			Span(css.Class("home-hero-budget-detail"), detail),
		),
		Div(css.Class("home-hero-budget-limits"),
			Div(css.Class("home-hero-budget-limits-head"),
				Span(css.Class("home-hero-budget-label"), period),
				Button(css.Class("home-hero-budget-link"), Type("button"),
					OnClick(onOpen), uistate.T("dashboard.budgetViewAll")),
			),
			Div(css.Class("home-hero-budget-rows"), rows),
		),
	)
}

// ---------------------------------------------------------------------------
// First-run welcome hero
// ---------------------------------------------------------------------------

// heroWelcome renders the first-run welcome state for an empty dataset. Its
// own component keeps its hooks at positions independent of the non-empty
// heroSummary (the On*-hooks-in-loops rule: different component = different
// hook sequence, which is fine; same-component conditional hooks are not).
func heroWelcome(_ struct{}) ui.Node {
	rev := uistate.UseDataRevision()
	// Load sample: calls app.LoadSample(), bumps the data revision so the
	// dashboard re-reads the now-populated store, and marks the sample banner
	// active. Mirrors the same action in accounts.go and the Settings panel.
	onLoadSample := ui.UseEvent(func() {
		app := appstate.Default
		if app == nil {
			return
		}
		if err := app.LoadSample(); err != nil {
			uistate.PostNotice(err.Error(), true)
			return
		}
		rev.Set(rev.Get() + 1)
		uistate.SetSampleActive(true)
		// Flush immediately so a reload within the autosave tick can't lose the
		// freshly loaded sample (C2).
		uistate.RequestPersist()
	})
	onAddAccount := ui.UseEvent(func() { uistate.SetAddTarget("account") })

	return Div(css.Class("home-hero home-hero--welcome"),
		// Accessible band heading.
		H2(ClassStr("home-hero-welcome-title "+
			tw.Fold(tw.FontDisplay, tw.Font2XL, tw.LeadingTight, tw.TrackingTight)),
			uistate.T("home.welcomeTitle"),
		),
		// One-line value prop — the commercial first impression.
		P(css.Class("home-hero-welcome-body t-body", tw.TextDim, tw.Mt2),
			uistate.T("home.welcomeBody"),
		),
		Div(css.Class("home-hero-actions", tw.Mt3),
			// Primary CTA: load sample data — fastest path to a populated dashboard.
			Button(css.Class("btn btn-primary"), Type("button"),
				Attr("aria-label", uistate.T("home.loadSampleAria")),
				Attr("title", uistate.T("home.loadSampleAria")),
				Attr("data-testid", "hero-load-sample"),
				OnClick(onLoadSample),
				uistate.T("home.loadSample"),
			),
			// Secondary: start entering real data immediately.
			Button(css.Class("btn"), Type("button"),
				Attr("aria-label", uistate.T("home.addFirstAria")),
				Attr("title", uistate.T("home.addFirstAria")),
				Attr("data-testid", "hero-add-first-account"),
				OnClick(onAddAccount),
				uistate.T("home.addFirst"),
			),
		),
	)
}

// ---------------------------------------------------------------------------
// Shared helper
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Quote of the day (SMART-QUOTE) — an opt-in AI Smart+ feature
// ---------------------------------------------------------------------------

// quoteCode is the SMART series feature code for the daily quote.
const quoteCode = "SMART-QUOTE"

// quoteThemes are the selectable styles. The value is sent verbatim to the model
// as the requested theme, and shown as the option label.
var quoteThemes = []string{"Stoic", "Mindful", "Playful", "Poetic", "Practical", "Bold", "Witty"}

// cleanQuote strips wrapping whitespace and any surrounding quotation marks the
// model may add, so the displayed line is just the quote.
func cleanQuote(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "\"'“”‘’")
	return strings.TrimSpace(s)
}

func quoteSameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// splitQuote separates a "<quote> — <author>" line into its text and attribution.
// It splits on the LAST dash separator so a dash inside the quote doesn't steal
// the author. Returns an empty author when no separator is present.
func splitQuote(s string) (quote, author string) {
	for _, sep := range []string{" — ", " – ", " -- ", " — ", "—", "–"} {
		if i := strings.LastIndex(s, sep); i > 0 {
			return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+len(sep):])
		}
	}
	return strings.TrimSpace(s), ""
}

// heroQuote renders the dashboard "Quote of the day". It is an opt-in AI feature
// (Smart+): when enabled and an OpenAI key (or backend) is configured it generates
// one short money-mindset quote per day in the chosen theme via the user's own
// key, caches it in the SMART Results store (so it shows between renders without
// re-spending), and refreshes when the day rolls over or the theme changes. All
// hooks are called unconditionally (stable positions) before any state-based
// branch in the returned markup.
func heroQuote(_ struct{}) ui.Node {
	app := appstate.Default
	_ = uistate.UseDataRevision().Get()
	prefs := uistate.UsePrefs().Get().Normalize()
	tick := ui.UseState(0)
	_ = tick.Get() // re-render after async generation / setting changes
	loading := ui.UseState(false)
	errored := ui.UseState(false)

	settings := uistate.LoadSmartSettings()
	enabled := app != nil && settings.IsEnabled(quoteCode)
	theme := settings.QuoteThemeOr()
	useContext := settings.QuoteUseContext
	now := time.Now()
	cached := settings.ResultFor(quoteCode)
	last := settings.LastRunAt(quoteCode)
	fresh := cached != "" && quoteSameDay(last, now)

	aiKey, model := "", "gpt-5.4-mini"
	if app != nil {
		aiKey = app.Settings().OpenAIKey
		if m := app.Settings().OpenAIModel; m != "" {
			model = m
		}
	}
	useBackend := uistate.BackendAIActive(prefs)
	hasProvider := aiKey != "" || useBackend

	// Handlers (declared unconditionally for stable hook order).
	enable := ui.UseEvent(func() { uistate.SetSmartFeatureEnabled(quoteCode, true); tick.Set(tick.Get() + 1) })
	onTheme := ui.UseEvent(func(e ui.Event) {
		uistate.SetSmartQuoteTheme(e.GetValue())
		loading.Set(false)
		tick.Set(tick.Get() + 1)
	})
	onNew := ui.UseEvent(func() {
		uistate.SetSmartQuoteTheme(theme)
		loading.Set(false)
		errored.Set(false)
		tick.Set(tick.Get() + 1)
	})
	onContext := ui.UseEvent(func() {
		uistate.SetSmartQuoteContext(!useContext)
		loading.Set(false)
		errored.Set(false)
		tick.Set(tick.Get() + 1)
	})

	// Personalization snapshot (only built — and only sent — when the user opts in).
	context := ""
	if useContext && app != nil {
		context = financialContextString(app)
	}

	// Auto-generate once per (theme, context, day): the key embeds LastRun + today
	// so a "new quote" (which clears LastRun), a theme/context change, and a day
	// rollover all re-fire it, while a fresh same-day cache does not.
	autoKey := fmt.Sprintf("quote|%v|%s|%v|%v|%d|%s", enabled, theme, useContext, hasProvider, last.Unix(), now.Format("2006-01-02"))
	ui.UseEffect(func() func() {
		// errored gates re-entry (QA task #43): a failed generation used to
		// re-fire this effect endlessly — MarkSmartRun changes autoKey on every
		// attempt — hammering the API. Now a failure rests on the calm retry
		// line until the user asks again (↻ / theme change clear errored).
		if !enabled || app == nil || !hasProvider || fresh || loading.Get() || errored.Get() {
			return nil
		}
		loading.Set(true)
		errored.Set(false)
		uistate.MarkSmartRun(quoteCode, now) // stamp before the call to guard re-entry
		req := smartai.QuoteOfDay(theme, context)
		messages := []ai.Message{
			{Role: ai.RoleSystem, Content: req.System},
			{Role: ai.RoleUser, Content: req.User},
		}
		onOK := func(c string, _ ai.Usage) {
			q := cleanQuote(c)
			loading.Set(false)
			if q == "" {
				errored.Set(true)
				tick.Set(tick.Get() + 1)
				return
			}
			uistate.SetSmartResult(quoteCode, q, time.Now())
			tick.Set(tick.Get() + 1)
		}
		onErr := func(_ string) { loading.Set(false); errored.Set(true); tick.Set(tick.Get() + 1) }
		// QA task #43 root cause: 0.85 was sent unconditionally, but the DEFAULT
		// model (gpt-5.4-mini) is a reasoning model that REJECTS a custom
		// temperature on /chat/completions — every quote request 400'd, so the
		// feature never worked out of the box. Mirror the chat assistant's
		// reasoningModel gate: 0 omits the field (temperature,omitempty).
		temp := 0.85
		if reasoningModel(model) {
			temp = 0
		}
		if useBackend {
			ai.SendProxyChat(prefs.ServerURL, uistate.EffectiveServerToken(prefs.ServerToken), model, messages, temp, onOK, onErr)
		} else {
			ai.SendChat(aiKey, ai.DefaultBaseURL, model, messages, temp, onOK, onErr)
		}
		return nil
	}, autoKey)

	if app == nil {
		return Fragment()
	}

	// Disabled → a quiet, discoverable opt-in.
	if !enabled {
		return Div(css.Class("home-hero-quote home-hero-quote--off"),
			Button(css.Class("hero-quote-enable"), Type("button"), OnClick(enable),
				Attr("data-testid", "hero-quote-enable"),
				Span(css.Class("hero-quote-mark"), "✦"),
				uistate.T("home.quoteEnable"),
			),
		)
	}

	// Body: the cited quote, a loading line, a "needs key" hint, or — on a failed
	// generation — a calm retry line (rather than a stuck "Composing…").
	var body ui.Node
	switch {
	case fresh:
		qt, author := splitQuote(cached)
		body = Span(css.Class("hero-quote-text"), Attr("data-testid", "hero-quote-text"),
			qt,
			If(author != "", Span(css.Class("hero-quote-cite"), " — "+author)),
		)
	case !hasProvider:
		body = Span(css.Class("hero-quote-hint"), uistate.T("home.quoteNeedKey"))
	case loading.Get():
		body = Span(css.Class("hero-quote-text hero-quote-loading"), uistate.T("home.quoteLoading"))
	case errored.Get():
		body = Span(css.Class("hero-quote-hint"), uistate.T("home.quoteError"))
	default:
		body = Span(css.Class("hero-quote-text hero-quote-loading"), uistate.T("home.quoteLoading"))
	}

	themeSel := []any{css.Class("hero-quote-theme"),
		Attr("aria-label", uistate.T("home.quoteThemeLabel")), Attr("title", uistate.T("home.quoteThemeLabel")),
		OnChange(onTheme)}
	for _, th := range quoteThemes {
		themeSel = append(themeSel, Option(Value(th), SelectedIf(th == theme), th))
	}

	// Personalize toggle: a pill that includes the user's financial context to
	// steer which quote is chosen. aria-pressed reflects state.
	ctxCls := "hero-quote-ctx"
	if useContext {
		ctxCls += " is-on"
	}

	return Div(css.Class("home-hero-quote"),
		Span(css.Class("hero-quote-mark"), "✦"),
		body,
		Div(css.Class("hero-quote-controls"),
			Button(ClassStr(ctxCls), Type("button"), OnClick(onContext),
				Attr("aria-pressed", fmt.Sprintf("%v", useContext)),
				Attr("data-testid", "hero-quote-context"),
				Attr("title", uistate.T("home.quoteContextTitle")),
				uistate.T("home.quoteContext")),
			If(hasProvider, Button(css.Class("hero-quote-refresh"), Type("button"), OnClick(onNew),
				Attr("aria-label", uistate.T("home.quoteNew")), Attr("title", uistate.T("home.quoteNew")), "↻")),
			Select(themeSel...),
		),
	)
}
