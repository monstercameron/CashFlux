// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package screens — recurring.go holds the unified Bills & Recurring surface (the
// "month's rhythm" page). It replaces the old Scheduled | Bills | Subscriptions
// tabs with ONE full-width stack — a tideline hero, an overdue strip, a review
// strip, the up-next agenda (compact | calendar), the lineup roster, and a
// findings strip — served on /recurring, /bills, and /subscriptions alike. The
// vocabulary is from-scratch (rhy-*, internal/styles/rules_rhythm.go); this file
// owns the page shell, the shared render model, and the sections without
// per-row hooks. Interactive rows live in their own components
// (recurring_rows.go / _agenda.go / _roster.go / _review.go / _findings.go).
package screens

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	recurringkernel "github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
	"github.com/monstercameron/CashFlux/internal/recurringview"
	"github.com/monstercameron/CashFlux/internal/runway"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// recurCadence localizes a recurring cadence (local to the recurring surface so it
// has no dependency on other screens' helpers).
func recurCadence(c domain.RecurringCadence) string {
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

// recurOccurrence is one concrete due date derived from a flow's schedule.
type recurOccurrence struct {
	R               domain.Recurring
	Date            time.Time
	Overdue         bool
	Amount          money.Money
	AmountAvailable bool
	AmountError     error
	// Paid is true when this occurrence carries a durable bill-match link (TX9) —
	// a real transaction settled it. Variance is that payment's actual magnitude
	// minus the expected amount (signed; positive = ran over), valid only when
	// Paid.
	Paid     bool
	Variance int64
}

// recurView is the derived render model the roster/agenda/hero share. Pure —
// built once per render from the live store.
type recurView struct {
	Base                    string
	Dec                     int
	Flows                   []domain.Recurring // sorted soonest-due first
	MonthlyIn               int64              // Σ positive monthly equivalents
	MonthlyOut              int64              // Σ |negative| monthly equivalents (positive figure)
	MonthlyNet              int64
	MonthlyAvailable        bool
	MonthlyError            error
	MonthlyMissing          []string
	MonthlyByID             map[string]recurringview.FlowFact
	Upcoming                []recurOccurrence // overdue + next 30 days, sorted by date
	UpcomingIn              int64
	UpcomingOut             int64
	UpcomingTotalsAvailable bool
	UpcomingTotalsError     error
	UpcomingMissing         []string
	Rates                   currency.Rates
	// VarPrefixByID maps a flow ID to its engine-variable prefix ("recurring_<slug>_")
	// — the flow's stable formula identity. Computed over the flows in STORE order
	// (the same order the engine disambiguates in), so the name shown on a row is
	// exactly the name the formula surface exposes.
	VarPrefixByID map[string]string
	// BudgetedCats holds the category IDs that have a budget, so a flow can offer a
	// "View budget" jump when its category is budgeted.
	BudgetedCats map[string]bool
}

// computeRecurView builds the shared model: monthly-equivalent totals, the derived
// due dates for the next 30 days (overdue included, capped per flow so a stale
// schedule can't flood the list), and the detected-but-unplanned charges.
func computeRecurView(app *appstate.App, now time.Time) recurView {
	settings, settingsErr := app.Store().GetSettings()
	base := settings.BaseCurrency
	if settingsErr != nil {
		base = app.Settings().BaseCurrency
	}
	if base == "" {
		base = "USD"
	}
	rates := settings.RatesIn(base)
	v := recurView{Base: base, Dec: currency.Decimals(base), Rates: rates}

	flows := app.Recurring()
	var flowsErr error
	if flowsErr != nil {
		// Keep saved definitions visible and manageable, but do not present their
		// cached values as checked financial facts.
		flows = app.Recurring()
	}
	// Formula identities are disambiguated in store order (matching the engine) —
	// capture them BEFORE the display sort so a row shows the exact variable name
	// the formula surface exposes.
	v.VarPrefixByID = map[string]string{}
	for _, b := range engineenv.RecurringVarBases(flows) {
		v.VarPrefixByID[b.Recurring.ID] = b.Prefix
	}
	model := recurringview.Build(cancelwatch.Mark(flows, app.Cancellations()), now, base, rates)
	v.MonthlyIn, v.MonthlyOut, v.MonthlyNet = model.MonthlyIn, model.MonthlyOut, model.MonthlyNet
	v.MonthlyAvailable = model.MonthlyAvailable && settingsErr == nil && flowsErr == nil
	v.MonthlyError = errors.Join(model.MonthlyError, settingsErr, flowsErr)
	v.MonthlyMissing = model.MonthlyMissing
	v.MonthlyByID = make(map[string]recurringview.FlowFact, len(model.Flows))
	for _, fact := range model.Flows {
		if settingsErr != nil || flowsErr != nil {
			fact.MonthlyAvailable = false
			fact.ShareAvailable = false
			fact.MonthlyError = errors.Join(fact.MonthlyError, settingsErr, flowsErr)
		}
		v.MonthlyByID[fact.Recurring.ID] = fact
		v.Flows = append(v.Flows, fact.Recurring)
	}
	v.UpcomingIn, v.UpcomingOut = model.UpcomingIn, model.UpcomingOut
	v.UpcomingTotalsAvailable = model.UpcomingTotalsAvailable && settingsErr == nil && flowsErr == nil
	v.UpcomingTotalsError = errors.Join(model.UpcomingTotalsError, settingsErr, flowsErr)
	v.UpcomingMissing = model.UpcomingMissing
	for _, fact := range model.Occurrences {
		if settingsErr != nil || flowsErr != nil {
			fact.AmountAvailable = false
			fact.AmountError = errors.Join(fact.AmountError, settingsErr, flowsErr)
		}
		occ := recurOccurrence{
			R: fact.Recurring, Date: fact.Date, Overdue: fact.Overdue,
			Amount: fact.Amount, AmountAvailable: fact.AmountAvailable, AmountError: fact.AmountError,
		}
		if fact.Recurring.Amount.IsNegative() {
			occ.Paid = rhySettled(app, fact.Recurring, fact.Date)
			if _, ok := app.BillMatchForOccurrence(fact.Recurring.ID, fact.Date); ok {
				if variance, vok := app.BillMatchVariance(fact.Recurring.ID, fact.Date, fact.Recurring.Amount.Amount); vok {
					occ.Variance = variance
				}
			}
		}
		v.Upcoming = append(v.Upcoming, occ)
	}
	// Model.Build preserves source order on equal dates; these facts are already
	// stable-sorted by NextDue and occurrence date respectively.
	v.BudgetedCats = map[string]bool{}
	for _, bg := range app.Budgets() {
		if bg.CategoryID != "" {
			v.BudgetedCats[bg.CategoryID] = true
		}
	}
	return v
}

// recurTile wraps a tile body in the shared Widget chrome + the full-width bento
// column. Retained for the bills/subscriptions helper tiles that still compose
// with the recurring smart-schedule modal.
func recurTile(tid string, body ui.Node) ui.Node {
	return uiw.Widget(uiw.WidgetProps{
		ID: tid, Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: body,
	})
}

// recurSection wraps a tile body with a serif section title + optional action.
// Retained for the shared bills/subscriptions helper tiles.
func recurSection(sid, title string, action, body ui.Node) ui.Node {
	args := []any{css.Class("debt-section")}
	if sid != "" {
		args = append(args, Attr("id", sid))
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

// recurStatChip renders one headline figure (reuses the debt-stat chrome).
func recurStatChip(label, value, valueCls string) ui.Node {
	return uiw.StatTile(uiw.StatTileProps{
		Label:      label,
		Value:      value,
		Class:      "debt-stat",
		LabelClass: "debt-stat-label " + tw.Fold(tw.TextDim),
		ValueClass: "debt-stat-value " + tw.Fold(tw.FontDisplay) + valueCls,
	})
}

// addRecurringButton is the tiny isolated subscriber that opens the add-flow modal
// (only it + the host re-render on open/close, never the surface).
func addRecurringButton() ui.Node {
	edit := uistate.UseRecurringEditID()
	return uiw.ActionButton(uiw.ActionButtonProps{
		Label:   uistate.T("recurring.addFlow"),
		Icon:    icon.Plus,
		Kind:    uiw.ActionPrimary,
		Class:   "btn-tool",
		TestID:  "recurring-add",
		Title:   uistate.T("recurring.addFlowTitle"),
		OnClick: func() { edit.Set("new") },
	})
}

// ─── The unified surface ─────────────────────────────────────────────────────

// rhythmView is everything the "month's rhythm" page renders, gathered once per
// render from the tested engine (computeRecurView + runway.Tideline +
// recurdiscover.Discover + findings), so the sections stay declarative.
type rhythmView struct {
	recurView
	Now         time.Time
	PayCycle        runway.PayCycle
	Tide            []cashflow.Event
	ForecastErr     error
	ForecastMissing []string
	Overdue         []recurOccurrence
	Agenda      []recurOccurrence
	Discover    recurdiscover.Result
	LateCharges []subscriptions.LateCharge
	// Cancellations and Txns feed the post-cancellation watch (WF12): whether a
	// cancelled subscription actually stopped charging.
	Cancellations []domain.SubscriptionCancellation
	Txns          []domain.Transaction
	Stopped       []recurdiscover.StopSignal
	LiquidMinor   int64
	Rates         currency.Rates
}

// computeRhythm assembles the whole surface model from the store and the pure
// engine. Deterministic and hook-free.
//
// withDiscovery gates the discovery pipeline — the one genuinely expensive stage
// (a signature quarantine, fuzzy clustering, rhythm scoring and cost clustering
// over the entire transaction history). Everything it feeds lives below the fold:
// the review strip and the "seems stopped" findings. On first paint it is skipped
// so the hero, the overdue strip and the agenda — what the user came for — paint
// immediately; the caller re-renders with it on once the page has settled.
func computeRhythm(app *appstate.App, now time.Time, withDiscovery bool) rhythmView {
	rv := rhythmView{recurView: recurViewOf(app, now), Now: now}
	rv.Rates = rv.recurView.Rates

	// Split the derived occurrences: overdue lives in its own honest strip, the
	// rest are the forward agenda.
	for _, occ := range rv.Upcoming {
		if occ.Overdue && !occ.Paid {
			rv.Overdue = append(rv.Overdue, occ)
		} else {
			rv.Agenda = append(rv.Agenda, occ)
		}
	}

	// Forecast: read from the kernel so overdue bills, debt minimums, early
	// payments, and future-dated entries match the rest of the app (#534).
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if page, err := recurringPage(app, today, today); err != nil {
		rv.ForecastErr = err
	} else {
		rv.LiquidMinor = page.Forecast.Start.Amount.Amount - page.Forecast.Overdrawn.Amount.Amount
		rv.PayCycle, rv.Tide, rv.ForecastMissing = payCycleFromForecast(page.Forecast)
	}

	// Discovery: evidence-carrying candidates + the cluster matches that belong to
	// existing commitments (for the review strip + death detection).
	if withDiscovery {
		rv.Discover = rhyDiscover(app, rv.Rates, now)
	}

	// Findings: charged-after-cancel + "seems stopped" (from the cycle matches'
	// last-seen, so the death check reuses the engine's own rhythm). The
	// charged-after-cancel scan is cheap and stays on the first paint; the stopped
	// check rides on discovery and so arrives with it.
	cancellations := app.Cancellations()
	txns := app.Transactions()
	rv.LateCharges, _ = subscriptions.ChargedAfterCancel(txns, cancellations, rv.Rates)
	rv.Cancellations, rv.Txns = cancellations, txns
	for _, cm := range rv.Discover.CycleMatches {
		if ss, ok := recurdiscover.DetectStopped(cm.CommitmentID, cm.Evidence.Cadence, cm.Evidence.LastSeen, now, 7); ok {
			rv.Stopped = append(rv.Stopped, ss)
		}
	}
	return rv
}

// rhythmFocus is the deep-link intent: /recurring lands neutrally, /bills favours
// the agenda, /subscriptions opens the roster's Subscriptions lens.
type rhythmFocus int

const (
	focusAll rhythmFocus = iota
	focusAgenda
	focusSubs
)

// rhythmSurfaceProps carries the deep-link focus into the page component.
type rhythmSurfaceProps struct {
	Focus rhythmFocus
}

// RhythmSurface is the unified Bills & Recurring page. One component owns the
// page-level handlers + hooks; the stateful sections (review, agenda, roster) and
// every interactive row are their own components so hooks stay stable.
func RhythmSurface(props rhythmSurfaceProps) ui.Node {
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	_ = uistate.UseDataRevision().Get()

	nav := router.UseNavigate()
	edit := uistate.UseRecurringEditID()
	txFilter := uistate.UseTxFilter()
	showMetrics := ui.UseState(false)
	toggleMetrics := ui.UseEvent(Prevent(func() { showMetrics.Set(!showMetrics.Get()) }))
	postMsg := ui.UseState("")
	postDue := ui.UseEvent(Prevent(func() {
		n, problem := postDueRecurring()
		if problem != "" {
			postMsg.Set(problem)
			return
		}
		postMsg.Set(uistate.T("recurring.posted", plural(n, "transaction")))
	}))

	// The page's reason to exist — the tideline hero, the overdue strip and the
	// agenda — paints on mount. The review strip and the roster are below the fold
	// and the discovery pipeline behind the review strip is the page's single
	// largest cost, so both wait for the page to settle (~300ms) and then fill in.
	settled := useAfterSettle("rhythm")
	rv := computeRhythm(app, time.Now(), settled)

	acts := rhyActions{
		OnEdit: func(rid string) { edit.Set(rid) },
		OnDelete: func(rid string) {
			name := ""
			for _, r := range app.Recurring() {
				if r.ID == rid {
					name = r.Label
					break
				}
			}
			uistate.ConfirmModal(uistate.T("recurring.deleteConfirm", name), true, func(ok bool) {
				if ok {
					doRecurring(func(ctx context.Context, api recurringkernel.API) error {
						_, err := api.Remove(ctx, rid)
						return err
					})
				}
			})
		},
		OnPauseToggle: func(r domain.Recurring) {
			doRecurring(func(ctx context.Context, api recurringkernel.API) error {
				_, err := api.Pause(ctx, r.ID, !r.Paused)
				return err
			})
		},
		OnCancelWatch: func(r domain.Recurring) {
			if problem := cancelSubscriptions(r.Label); problem != "" {
				uistate.PostNotice(problem, true)
			}
		},
		OnCopyVar: func(v string) {
			copyToClipboard(v, uistate.T("rhythm.copiedVar", v))
		},
		OnViewAccount: func(accountID string) { nav.Navigate(uistate.RoutePath("/accounts")) },
		OnViewTxns: func(r domain.Recurring) {
			f := uistate.TxFilter{Account: r.AccountID, Text: strings.TrimSpace(r.Label)}
			if f.Text == "" {
				f.Category = r.CategoryID
			}
			nf := f.Normalize()
			txFilter.Set(nf)
			uistate.PersistTxFilter(nf)
			nav.Navigate(uistate.RoutePath("/transactions"))
		},
		OnViewBudget: func(domain.Recurring) { nav.Navigate(uistate.RoutePath("/budgets")) },
		OnMarkPaid: func(occ recurOccurrence) {
			payRecurring(recurringkernel.Payment{ID: occ.R.ID, Due: occ.Date})
		},
	}

	addIncome := ui.UseEvent(Prevent(func() { edit.Set("new") }))
	csv := ui.UseEvent(rhyCsvExport(rv))

	// data-settled says whether the deferred sections have arrived. It is stated
	// rather than inferred because a deferred section may legitimately render
	// nothing (no review candidates, no commitments) — so "has content" cannot tell
	// "nothing to show" apart from "not here yet", which is precisely the
	// distinction anything waiting on this page needs. Same idea as the shell's
	// data-app-ready for boot.
	return Div(css.Class("rhy"), Attr("data-settled", ariaBool(settled)),
		// XC9: payday pre-flight ritual card keeps a quiet slot at the top.
		ui.CreateElement(paydayPreflightCard),
		rhyHeroSection(rv, addIncome),
		rhyOverdueSection(rv, acts),
		// Both deferred sections mount INSIDE a slot that exists from the first
		// paint. A late-mounting component whose placeholder was an empty Fragment
		// appends itself to the end of the container, which would land the review
		// strip below the toolbar; a real (display:contents, so layout-neutral)
		// element pins the position instead.
		rhySlot(If(settled, ui.CreateElement(rhyReviewSection, rhyReviewProps{}))),
		ui.CreateElement(rhyAgendaSection, rhyAgendaProps{Focus: props.Focus, Acts: acts}),
		// LF-7: the same occurrences as a month grid, on the shared uiw.Calendar
		// primitive. Fed from rv.Agenda rather than recomputed, so the grid and the
		// list beside it cannot disagree about what is due when.
		ui.CreateElement(rhyCalendarSection, rhyCalendarProps{Occurrences: rv.Agenda}),
		rhySlot(If(settled, ui.CreateElement(rhyRosterSection, rhyRosterProps{Focus: props.Focus, Acts: acts}))),
		rhyFindingsSection(rv, acts),
		rhyToolbar(rv, postMsg.Get(), showMetrics.Get(), postDue, toggleMetrics, csv),
		ui.If(showMetrics.Get(), func() ui.Node {
			return Div(css.Class("rhy-section"),
				P(css.Class("t-caption", tw.TextDim), Style(map[string]string{"margin": "0 0 var(--space-2)"}), uistate.T("recurring.formulaHint")),
				ui.CreateElement(FormulaBuilder, FormulaBuilderProps{Title: uistate.T("recurring.metricsTitle"), ShowSaved: true}),
			)
		}),
	)
}

// rhyActions bundles the page-level callbacks the sections and rows invoke.
type rhyActions struct {
	OnEdit        func(string)
	OnDelete      func(string)
	OnPauseToggle func(domain.Recurring)
	OnCancelWatch func(domain.Recurring)
	OnCopyVar     func(string)
	OnViewAccount func(string)
	OnViewTxns    func(domain.Recurring)
	OnViewBudget  func(domain.Recurring)
	OnMarkPaid    func(recurOccurrence)
}

// rhySlot reserves a deferred section's position in the page stack. It is
// display:contents, so it adds nothing to the flex column's layout or gaps —
// while empty it occupies no space, and when its section arrives the section
// becomes the flex item, exactly as if it had been rendered there all along.
// Its only job is to exist in the DOM from the first paint so a late mount lands
// here rather than being appended after the last child.
//
// It carries no data-testid: it is a position holder, not a control, and the
// coverage manifest's per-route testid inventory should not gain entries for
// scaffolding. Readiness is reported once on the page root instead (data-settled).
func rhySlot(body ui.Node) ui.Node {
	return Div(css.Class("rhy-slot"), body)
}

// rhySection is the from-scratch section chrome: a titled card that fills the
// content column. flush drops the card frame for the hero (which draws its own).
func rhySection(id, title, note string, action, body ui.Node) ui.Node {
	head := Fragment()
	if title != "" || action != nil {
		head = Div(css.Class("rhy-sec-head"),
			If(title != "", H2(css.Class("rhy-sec-title"), title)),
			If(action != nil, action),
		)
	}
	args := []any{css.Class("rhy-section")}
	if id != "" {
		args = append(args, Attr("id", id))
	}
	args = append(args, head)
	if note != "" {
		args = append(args, P(css.Class("rhy-sec-note"), note))
	}
	args = append(args, body)
	return Div(args...)
}

// rhyHeroSection is the tideline hero: the SVG pay-cycle band + pinch caption
// beside the compact net/in/out stat rail. onAddIncome is a stable page-level
// handler (the no-income degradation prompts to add a paycheck).
func rhyHeroSection(rv rhythmView, onAddIncome any) ui.Node {
	netTone := " " + tw.ColorClass("text-up")
	if rv.MonthlyAvailable && rv.MonthlyNet < 0 {
		netTone = " " + tw.ColorClass("text-down")
	}
	net, income, outflow := uistate.T("common.notReady"), uistate.T("common.notReady"), uistate.T("common.notReady")
	if rv.MonthlyAvailable {
		net = fmtMoney(money.New(rv.MonthlyNet, rv.Base))
		income = fmtMoney(money.New(rv.MonthlyIn, rv.Base))
		outflow = fmtMoney(money.New(rv.MonthlyOut, rv.Base))
	}
	stats := Div(css.Class("rhy-stats"),
		rhyStat(uistate.T("rhythm.statNet"), net, netTone, "recurring-net"),
		rhyStat(uistate.T("rhythm.statIn"), income, " "+tw.ColorClass("text-up"), ""),
		rhyStat(uistate.T("rhythm.statOut"), outflow, " "+tw.ColorClass("text-down"), ""),
		If(!rv.MonthlyAvailable && len(rv.MonthlyMissing) > 0,
			P(css.Class("muted"), Attr("role", "status"), Attr("data-testid", "rhy-monthly-missing"),
				uistate.T("rhythm.noRate", strings.Join(rv.MonthlyMissing, ", ")))),
	)
	// The household's own "keep at least this much" floor (from the smart pay
	// schedule) is the honest threshold for calling a cycle tight.
	keepFloor := uistate.BillsSmartConfigGet().MinKeepMinor
	band := Div(css.Class("rhy-tide"),
		If(rv.ForecastErr != nil,
			P(css.Class("muted"), Attr("role", "status"), Attr("data-testid", "rhy-forecast-err"),
				uistate.KernelProblem(rv.ForecastErr))),
		If(rv.ForecastErr == nil, Fragment(
			rhyTideline(rv.PayCycle, rv.Tide, rv.Base, rv.Dec, rv.Now),
			rhyPinchNote(rv.PayCycle, rv.Base, keepFloor),
			If(len(rv.ForecastMissing) > 0,
				P(css.Class("muted"), Attr("role", "status"), Attr("data-testid", "rhy-forecast-missing"),
					uistate.T("rhythm.noRate", strings.Join(rv.ForecastMissing, ", ")))),
			If(!rv.PayCycle.HasIncome,
				Button(css.Class("btn btn-sm", tw.Mt2), Type("button"), Attr("data-testid", "rhy-add-income"),
					OnClick(onAddIncome), uistate.T("rhythm.tideAddIncome"))),
		)),
	)
	return rhySection("sec-overview", uistate.T("rhythm.heroTitle"), uistate.T("rhythm.heroNote"), nil,
		Div(css.Class("rhy-hero"), band, stats))
}

// rhyStat renders one compact stat in the hero rail.
func rhyStat(label, value, tone, testid string) ui.Node {
	valArgs := []any{ClassStr("rhy-stat-value " + tw.Fold(tw.FontDisplay) + tone)}
	if testid != "" {
		valArgs = append(valArgs, Attr("data-testid", testid))
	}
	valArgs = append(valArgs, value)
	return Div(css.Class("rhy-stat"),
		Div(css.Class("rhy-stat-label"), label),
		Div(valArgs...),
	)
}

// rhyOverdueSection is the honest overdue strip — rendered ONLY when something is
// overdue, never folded into the forward agenda.
func rhyOverdueSection(rv rhythmView, acts rhyActions) ui.Node {
	if len(rv.Overdue) == 0 {
		return Fragment()
	}
	total := int64(0)
	totalAvailable := true
	var missing []string
	for _, occ := range rv.Overdue {
		if occ.R.Amount.IsNegative() {
			if !occ.AmountAvailable {
				totalAvailable = false
				if errors.Is(occ.AmountError, currency.ErrUnknownRate) && occ.R.Amount.Currency != "" {
					missing = append(missing, strings.ToUpper(strings.TrimSpace(occ.R.Amount.Currency)))
				}
				continue
			}
			magnitude, err := money.Abs(occ.Amount.Amount)
			if err != nil {
				totalAvailable = false
				continue
			}
			total, err = money.Add(total, magnitude)
			if err != nil {
				totalAvailable = false
			}
		}
	}
	slices.Sort(missing)
	missing = slices.Compact(missing)
	rows := []any{}
	for _, occ := range rv.Overdue {
		o := occ
		rows = append(rows, ui.CreateElement(rhyOverdueRow, rhyOverdueRowProps{Occ: o, Base: rv.Base, OnMarkPaid: acts.OnMarkPaid}))
	}
	totalLabel := uistate.T("common.notReady")
	if totalAvailable {
		totalLabel = fmtMoney(money.New(total, rv.Base))
	}
	head := Div(css.Class("rhy-overdue-head"),
		uiw.Icon(icon.AlertTriangle, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
		Span(uistate.T("rhythm.overdueSummary", plural(len(rv.Overdue), "item"), totalLabel)),
		If(!totalAvailable && len(missing) > 0,
			Span(css.Class("muted"), Attr("role", "status"), Attr("data-testid", "rhy-overdue-missing"),
				" · "+uistate.T("rhythm.noRate", strings.Join(missing, ", ")))),
	)
	body := append([]any{css.Class("rhy-section rhy-overdue"), Attr("data-testid", "rhy-overdue"), head}, rows...)
	return Div(body...)
}

// rhyFindingsSection surfaces charged-after-cancel, price creep (via the existing
// accept flow), and "seems stopped" — each with a one-click verb.
func rhyFindingsSection(rv rhythmView, acts rhyActions) ui.Node {
	var rows []any
	// WF12: a verdict per cancellation, not a row per charge. ChargedAfterCancel
	// lists EVERY charge after the cancellation date, which flags the expected
	// final charge as a problem — and a warning that is usually wrong is one
	// people learn to dismiss. cancelwatch separates "one last charge, as
	// expected" from "this never stopped".
	watched := cancelwatch.Check(rv.Cancellations, rv.Txns, time.Now())
	acting := map[string]bool{}
	for _, w := range cancelwatch.StillCharging(watched) {
		acting[strings.ToLower(strings.TrimSpace(w.Name))] = true
		rows = append(rows, ui.CreateElement(rhyFindingRow, rhyFindingRowProps{
			Kind: findingCharged, Name: w.Name, Base: rv.Base,
			Text: stillChargingText(w, rv.Rates),
		}))
	}
	for _, lc := range rv.LateCharges {
		c := lc
		if acting[strings.ToLower(strings.TrimSpace(c.SubName))] {
			// Already reported above as a pattern rather than as one loose charge.
			continue
		}
		rows = append(rows, ui.CreateElement(rhyFindingRow, rhyFindingRowProps{
			Kind: findingCharged, Name: c.SubName, Base: rv.Base,
			Text: uistate.T("rhythm.findCharged", c.SubName, fmtMoney(money.New(c.Amount, rv.Base))),
			Late: c,
		}))
	}
	for _, ss := range rv.Stopped {
		name := ss.CommitmentID
		for _, r := range rv.Flows {
			if r.ID == ss.CommitmentID {
				name = r.Label
				break
			}
		}
		s := ss
		rows = append(rows, ui.CreateElement(rhyFindingRow, rhyFindingRowProps{
			Kind: findingStopped, Name: name, CommitmentID: s.CommitmentID,
			Text:          uistate.T("rhythm.findStopped", name, s.MissedCount),
			OnPauseToggle: acts.OnPauseToggle, Flows: rv.Flows,
		}))
	}
	// Price creep keeps its own in-place accept flow (XC5), rendered inline.
	creep := ui.CreateElement(priceCreepNotices)
	if len(rows) == 0 {
		return rhySection("sec-findings", "", "", nil, creep)
	}
	// role="list" wraps ONLY the finding rows: each declares role="listitem", which
	// ARIA requires to have a list parent, and a list may not own anything else — so
	// the price-creep block stays a sibling rather than becoming a stray non-item
	// inside it. Latent until now: the strip only renders when the engine actually
	// produces a finding, so the a11y baseline recorded zero while the seeded data
	// happened to produce none.
	listArgs := append([]any{Attr("role", "list")}, rows...)
	return rhySection("sec-findings", uistate.T("rhythm.findingsTitle"), "", nil,
		Fragment(Div(listArgs...), creep))
}

// rhyToolbar is the quiet utilities row: Add recurring (primary), Post due, the
// schedule-metrics toggle, Detection preferences, Smart pay schedule, and a
// demoted CSV download — no permanent nag banner.
func rhyToolbar(rv rhythmView, postMsg string, showMetrics bool, onPostDue, onToggleMetrics, onCsv any) ui.Node {
	dueNow := 0
	for _, r := range rv.Flows {
		if r.Active() && r.Autopost && !r.NextDue.After(time.Now()) {
			dueNow++
		}
	}
	metricsCls := "strip-toggle"
	metricsLabel := uistate.T("rhythm.toolsMetrics")
	if showMetrics {
		metricsCls += " is-on"
		metricsLabel = uistate.T("rhythm.toolsMetricsHide")
	}
	tools := Div(css.Class("rhy-tools"),
		ui.CreateElement(addRecurringButton),
		Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "recurring-post-due"),
			Title(uistate.T("recurring.postDueTitle")), OnClick(onPostDue),
			fmt.Sprintf("%s (%d)", uistate.T("recurring.postDue"), dueNow)),
		ui.CreateElement(rhyDetectPrefsButton),
		ui.CreateElement(rhySmartPayButton),
		Button(ClassStr(metricsCls+" btn-sm"), Type("button"), Attr("aria-pressed", ariaBool(showMetrics)),
			Attr("data-testid", "recurring-toggle-formulas"), Title(uistate.T("recurring.metricsTitle")),
			OnClick(onToggleMetrics), Text(metricsLabel)),
		Span(css.Class("rhy-tools-spacer")),
		If(postMsg != "", Span(css.Class("muted"), Attr("data-testid", "recurring-post-msg"), Attr("role", "status"), postMsg)),
		Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "rhy-download-csv"),
			Title(uistate.T("bills.downloadCsvTitle")), OnClick(onCsv), uistate.T("rhythm.toolsCsv")),
	)
	return Div(css.Class("rhy-section"), tools)
}

// rhyDetectPrefsButton opens the subscription-detection preferences modal.
func rhyDetectPrefsButton() ui.Node {
	open := uistate.UseSubsPrefsOpen()
	click := ui.UseEvent(Prevent(func() { open.Set(true) }))
	return Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "subs-detect-prefs-toggle"),
		Title(uistate.T("rhythm.toolsDetection")), OnClick(click), uistate.T("rhythm.toolsDetection"))
}

// rhySmartPayButton opens the smart pay-schedule modal.
func rhySmartPayButton() ui.Node {
	open := uistate.UseBillsSmartOpen()
	click := ui.UseEvent(Prevent(func() { open.Set(true) }))
	return Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "bills-smart-open"),
		Title(uistate.T("bills.smartEnableTitle")), OnClick(click), uistate.T("bills.smartTitle"))
}

// rhyCsvExport builds the agenda-download callback (demoted to a quiet toolbar
// action, not a permanent nag banner).
func rhyCsvExport(rv rhythmView) func() {
	return func() {
		dues := make([]bills.Due, len(rv.Agenda))
		for i, occ := range rv.Agenda {
			dues[i] = bills.Due{Day: occ.Date, Name: occ.R.Label, Amount: occ.R.Amount}
		}
		downloadBytes("recurring.csv", "text/csv", bills.DueCSV(dues, rv.Dec))
	}
}

// postingMode classifies how a commitment gets paid, for the agenda/roster badge.
func postingMode(r domain.Recurring) (label, hint, cls string) {
	switch {
	case r.Autopost:
		return uistate.T("rhythm.modeAuto"), uistate.T("rhythm.modeAutoHint"), "is-auto"
	case r.Autopay:
		return uistate.T("rhythm.modeWatch"), uistate.T("rhythm.modeWatchHint"), "is-watch"
	default:
		return uistate.T("rhythm.modeManual"), uistate.T("rhythm.modeManualHint"), ""
	}
}

// rhyModeBadge renders the posting-mode badge (display-only).
func rhyModeBadge(r domain.Recurring) ui.Node {
	label, hint, cls := postingMode(r)
	return uiw.Pill(uiw.PillProps{
		Label: label,
		Title: hint,
		Tone:  uiw.PillNeutral,
		Class: "rhy-badge " + cls,
	})
}

// Recurring is the /recurring route — the unified Bills & Recurring surface. The
// /bills and /subscriptions thin shells (Bills()/Subscriptions(), in
// bills_screen.go / subscriptions_screen.go) render the same surface with their
// deep-link focus.
func Recurring() ui.Node {
	return ui.CreateElement(RhythmSurface, rhythmSurfaceProps{Focus: focusAll})
}

// rhythmSurfaceFocused renders the unified surface for a deep-link route.
func rhythmSurfaceFocused(f rhythmFocus) ui.Node {
	return ui.CreateElement(RhythmSurface, rhythmSurfaceProps{Focus: f})
}

// stillChargingText phrases a still-charging verdict.
//
// A single charge gets its own wording. "charged you 1 times" is the kind of
// seam that makes a reader trust the finding less than it deserves — and this
// finding is asking them to go argue with a company, so it has to read like
// somebody wrote it.
func stillChargingText(w cancelwatch.Status, rates currency.Rates) string {
	total, missing, err := w.TotalInBase(rates)
	amount := uistate.T("common.notReady")
	if err == nil && !(len(missing) > 0 && total.IsZero()) {
		amount = fmtMoney(total)
	}
	when := uistate.LoadPrefs().FormatDate(w.LastChargeOn)
	text := uistate.T("rhythm.findStillCharging", w.Name, w.ChargesSince, amount, when)
	if w.ChargesSince == 1 {
		text = uistate.T("rhythm.findStillChargingOne", w.Name, amount, when)
	}
	if len(missing) > 0 {
		text += " · " + uistate.T("rhythm.noRate", strings.Join(missing, ", "))
	}
	return text
}

func recurringPage(app *appstate.App, from, to time.Time) (recurringkernel.Page, error) {
	var host *apphost.Host
	var err error
	if app == appstate.Default {
		host, err = uistate.Kernel()
	} else {
		host, err = apphost.New(app, apphost.Options{})
	}
	if err != nil {
		return recurringkernel.Page{}, err
	}
	return host.Recurring.Page(context.Background(), recurringkernel.View{From: from, To: to})
}

func missingFromTotals(lists ...[]string) []string {
	var out []string
	for _, list := range lists {
		out = append(out, list...)
	}
	if len(out) == 0 {
		return nil
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func payCycleFromForecast(f recurringkernel.Forecast) (runway.PayCycle, []cashflow.Event, []string) {
	missing := missingFromTotals(f.Start.Missing, f.Overdrawn.Missing, f.In.Missing, f.Out.Missing)
	if len(f.Days) == 0 {
		return runway.PayCycle{NextIncomeDay: -1}, nil, missing
	}
	today := f.Days[0].Day
	windowDays := max(len(f.Days)-1, 1)
	nextIncomeDay := -1
	if !f.NextIncome.IsZero() {
		nextIncomeDay = max(0, int(f.NextIncome.Sub(today).Hours()/24))
	}
	pc := runway.PayCycle{
		WindowDays:    windowDays,
		NextIncomeDay: nextIncomeDay,
		HasIncome:     !f.NextIncome.IsZero(),
		StartMinor:    f.Start.Amount.Amount - f.Overdrawn.Amount.Amount,
		Cushion:       make([]cashflow.DailyBalance, len(f.Days)),
	}
	for i, d := range f.Days {
		pc.Cushion[i] = cashflow.DailyBalance{Day: i, Balance: d.Amount.Amount}
	}
	pc.Pinch = runway.Pinch{
		Day:         max(0, int(f.Low.Day.Sub(today).Hours()/24)),
		Date:        f.Low.Day,
		AmountMinor: f.Low.Amount.Amount,
		Negative:    f.Low.Amount.IsNegative(),
	}
	events := make([]cashflow.Event, 0, len(f.Events))
	for _, e := range f.Events {
		if e.Value == nil {
			continue
		}
		events = append(events, cashflow.Event{
			Day:    max(0, int(e.Day.Sub(today).Hours()/24)),
			Amount: e.Value.Amount,
			Label:  e.Name,
		})
	}
	return pc, events, missing
}
