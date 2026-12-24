// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"strings"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/debtcoach"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// --- shared coaching model ------------------------------------------------------

// coachAlerts hands the coach the kernel's figures: each debt in its own currency, and what the plan
// takes in the base currency.
func coachAlerts(v debtView) []debtcoach.Alert {
	in := debtcoach.Input{
		Assets: v.Assets.Amount.Amount, Liabilities: v.Owed.Amount.Amount,
		CreditUtilPct: float64(max(0, creditUse())),
		MinOnlyMonths: v.Alone, MinOnlyOK: v.Alone > 0,
		WarnUtilPct: v.Cfg.WarnUtilizationPct, HighUtilPct: v.Cfg.HighUtilizationPct,
	}
	if v.Plan != nil {
		in.MinPaymentsTotal, in.MonthlyInterestTotal = v.Plan.Minimums.Amount, v.Plan.Interest.Amount
	}
	for _, d := range v.Debts {
		if d.Owed == nil {
			continue
		}
		line := debtcoach.DebtLine{Name: d.Account.Name, Balance: d.Owed.Amount, AprPercent: d.Account.RateAPROrZero(),
			Interest: d.Interest.Amount, Unbooked: d.Unbooked.Amount, MinPayment: d.Minimum.Amount, Currency: d.Owed.Currency}
		if d.Free != nil && d.Account.CreditLimit.Currency == d.Owed.Currency {
			line.Limit, line.Revolving = d.Account.CreditLimit.Amount, true
		}
		in.Debts = append(in.Debts, line)
	}
	return debtcoach.Evaluate(in)
}

// --- debt-alerts: the "Watch-outs" tile -----------------------------------------

// debtAlertsWidget renders the debtcoach alerts as a ranked, glanceable list: a
// severity-banded rail, a plain-English headline, why it matters, and a link to the
// place you'd act on it. When nothing fires it shows a calm all-clear instead of a
// blank tile — the "you're on top of this" read is itself worth showing.
func debtAlertsWidget(props debtPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	v := computeDebtView(props.App)
	if v.Problem != "" {
		return Fragment() // the summary says why
	}
	alerts := coachAlerts(v)

	var body ui.Node
	if len(alerts) == 0 {
		body = Div(css.Class("debt-allclear"), Attr("data-testid", "debt-allclear"),
			Span(css.Class("debt-allclear-icon"), Attr("aria-hidden", "true"),
				uiw.Icon(icon.CheckCircle, css.Class(tw.W5, tw.H5))),
			Div(
				Div(css.Class("debt-allclear-title", tw.FontDisplay), uistate.T("debt.alerts.allClearTitle")),
				P(css.Class("debt-allclear-text", tw.TextDim), uistate.T("debt.alerts.allClearBody")),
			),
		)
	} else {
		body = Div(css.Class("debt-alerts"), Attr("role", "list"),
			MapKeyed(alerts,
				func(a debtcoach.Alert) any { return a.Kind + "|" + a.Subject },
				func(a debtcoach.Alert) ui.Node { return debtAlertRow(a, v.Currency()) },
			),
		)
	}

	sec := debtSection("sec-watchouts", uistate.T("debt.alerts.title"), nil, body)
	return debtTile("debt-alerts", sec)
}

// debtAlertRow renders one watch-out. No hooks (the action is a plain anchor), so it
// is safe to map over a variable-length alert list.
func debtAlertRow(a debtcoach.Alert, base string) ui.Node {
	title, text := alertCopy(a, base)
	sev := a.Severity.String()
	var glyph = icon.AlertCircle
	switch a.Severity {
	case debtcoach.Critical:
		glyph = icon.AlertTriangle
	case debtcoach.Info:
		glyph = icon.Sparkles
	}
	return Div(ClassStr("debt-alert debt-alert-"+sev), Attr("role", "listitem"),
		Attr("data-testid", "debt-alert-"+a.Kind),
		Div(css.Class("debt-alert-rail"), Attr("aria-hidden", "true")),
		Span(css.Class("debt-alert-icon"), Attr("aria-hidden", "true"),
			uiw.Icon(glyph, css.Class(tw.W4, tw.H4))),
		Div(css.Class("debt-alert-body"),
			Div(css.Class("debt-alert-title"), title),
			P(css.Class("debt-alert-text", tw.TextDim), text),
			alertAction(a),
		),
	)
}

// alertCopy maps an alert kind to its headline and explanation, formatting the
// numeric fields the copy needs. All wording lives in the i18n catalog.
func alertCopy(a debtcoach.Alert, base string) (title, text string) {
	// Per-debt money (e.g. a card's monthly interest) is in the debt's own currency;
	// portfolio figures fall back to the base. Format with whichever the alert carries.
	cur := base
	if a.Currency != "" {
		cur = a.Currency
	}
	amt := func() string { return fmtMoney(money.New(a.Amount, cur)) }
	more := ""
	if a.Count > 1 {
		more = " " + uistate.T("debt.alerts.more", a.Count-1)
	}
	switch a.Kind {
	case "over-limit":
		return uistate.T("debt.alert.overLimit.title"),
			uistate.T("debt.alert.overLimit.body", a.Subject, a.Pct) + more
	case "min-missing":
		return uistate.T("debt.alert.noMin.title"),
			uistate.T("debt.alert.noMin.body", a.Subject, amt())
	case "min-underwater":
		return uistate.T("debt.alert.underwater.title"),
			uistate.T("debt.alert.underwater.body", a.Subject) + more
	case "wrong-balance":
		return uistate.T("debt.alert.wrongBalance.title"),
			uistate.T("debt.alert.wrongBalance.body", a.Subject, amt())
	case "utilization-high":
		return uistate.T("debt.alert.utilHigh.title"),
			uistate.T("debt.alert.utilHigh.body", fmt.Sprintf("%.0f", a.Pct))
	case "utilization-warn":
		return uistate.T("debt.alert.utilWarn.title"),
			uistate.T("debt.alert.utilWarn.body", fmt.Sprintf("%.0f", a.Pct))
	case "debt-over-assets":
		return uistate.T("debt.alert.overAssets.title"),
			uistate.T("debt.alert.overAssets.body", fmt.Sprintf("%.0f", a.Pct))
	case "high-apr":
		return uistate.T("debt.alert.highApr.title"),
			uistate.T("debt.alert.highApr.body", a.Subject, a.Pct) + more
	case "interest-heavy":
		return uistate.T("debt.alert.interestHeavy.title"),
			uistate.T("debt.alert.interestHeavy.body", fmt.Sprintf("%.0f", a.Pct), amt())
	case "slow-payoff":
		return uistate.T("debt.alert.slow.title"),
			uistate.T("debt.alert.slow.body", fmtMonthsHuman(a.Months))
	}
	return a.Kind, ""
}

// alertAction returns the "go fix it" link for an alert, or an empty node when the
// fix is right here on the page (e.g. the slow-payoff nudge points at the tuner).
func alertAction(a debtcoach.Alert) ui.Node {
	switch a.Kind {
	case "min-missing", "wrong-balance":
		return debtOwnerLink("/accounts", uistate.T("debt.linkAccounts"))
	case "over-limit", "utilization-high", "utilization-warn":
		return debtOwnerLink("/accounts", uistate.T("debt.linkCards"))
	case "min-underwater", "interest-heavy":
		return debtOwnerLink("/allocate", uistate.T("debt.linkAllocate"))
	case "debt-over-assets":
		return debtOwnerLink("/networth", uistate.T("debt.linkNetWorth"))
	}
	return Fragment()
}

// --- debt-planbar: the sticky at-a-glance plan summary --------------------------

// debtPlanBarWidget is a compact strip that stays pinned below the header as you
// scroll this long page, so the active plan is always in view: which method, how
// much extra, what's in the plan, and the debt-free date. It reads the same
// canonical DebtConfig + view as everything else, so it never disagrees. Rendered
// as a plain sticky element (not a draggable Widget, whose transform would break
// position: sticky).
func debtPlanBarWidget(props debtPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	// Publish the measured header height so the bar sticks flush below it (the sticky
	// global header + sample banner vary in height — a hardcoded top would tuck under
	// them; see the /networth measured-offset lesson).
	publishDebtHeaderOffset()
	v := computeDebtView(props.App)
	if v.Problem != "" || len(v.Debts) == 0 {
		return Fragment()
	}
	free := v.debtFree()
	switch {
	case v.Plan == nil:
		free = "—"
	case free == "":
		free = uistate.T("debt.neverPaidOff")
	}
	item := func(label, val string) ui.Node {
		return Div(css.Class("debt-planbar-item"),
			Span(css.Class("debt-planbar-label", tw.TextDim), label),
			Span(css.Class("debt-planbar-value", tw.FontDisplay), val))
	}
	return Div(css.Class("debt-planbar"), Attr("data-testid", "debt-planbar"), Attr("aria-label", uistate.T("debt.planbar.aria")),
		item(uistate.T("debt.planbar.method"), methodName(v.Edit.By)),
		item(uistate.T("debt.planbar.extra"), fmtMoney(v.Edit.Extra)),
		item(uistate.T("debt.planbar.inPlan"), fmtMoney(v.Planned.Amount)),
		item(uistate.T("debt.planbar.free"), free),
	)
}

// debtHeaderVar is the CSS custom property the sticky plan bar's `top` reads — the
// measured height of the global sticky header (topbar + any banner).
const debtHeaderVar = "--debt-header"

// publishDebtHeaderOffset measures the sticky header and writes its height to
// --debt-header on the document root, re-measuring on resize. Mirrors the proven
// /networth approach so the plan bar never parks behind the header.
func publishDebtHeaderOffset() {
	ui.UseEffect(func() func() {
		doc := js.Global().Get("document")
		win := js.Global().Get("window")
		if !doc.Truthy() || !win.Truthy() {
			return nil
		}
		write := func() {
			h := 101.0
			if el := doc.Call("querySelector", ".topbar"); el.Truthy() {
				if v := el.Call("getBoundingClientRect").Get("height").Float(); v > 0 {
					h = v
				}
			}
			doc.Get("documentElement").Get("style").Call("setProperty", debtHeaderVar, fmt.Sprintf("%.0fpx", h))
		}
		write()
		cb := js.FuncOf(func(js.Value, []js.Value) any { write(); return nil })
		win.Call("addEventListener", "resize", cb)
		return func() {
			win.Call("removeEventListener", "resize", cb)
			cb.Release()
		}
	}, "debt-planbar")
}

// --- debt-tuner: the interactive strategy tuner ---------------------------------

// debtTunerWidget is the page's control surface: pick a payoff method and set an
// extra monthly payment, and the whole page — the ladder order, the summary's
// debt-free date, the burn-down — recomputes to match, because those all read the
// same persisted DebtConfig this tile writes. A live readout shows the resulting
// plan and what the extra buys versus paying only the minimums.
func debtTunerWidget(props debtPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	app := props.App

	// Handlers sit at fixed positions (the control set is fixed, never a loop). Each one reads the
	// saved plan again, so that quick clicks add up, and saves it as a command of the kernel.
	commit := func(change func(v debtView, edit *debt.PlanEdit)) {
		now := computeDebtView(app)
		if now.Problem != "" {
			return
		}
		edit := now.Edit
		change(now, &edit)
		edit.Extra.Amount = max(0, edit.Extra.Amount)
		host, err := uistate.Kernel()
		if err == nil {
			_, err = host.Debt.SetPlan(context.Background(), edit)
		}
		if err != nil {
			uistate.PostNotice(uistate.KernelProblem(err), true)
		}
	}
	// $25 in the smallest unit of the currency — the stepper increment.
	step := func(v debtView) int64 {
		out := int64(25)
		for range currency.Decimals(v.Currency()) {
			out *= 10
		}
		return out
	}
	setSnow := ui.UseEvent(Prevent(func() { commit(func(_ debtView, e *debt.PlanEdit) { e.By = debt.ByBalance }) }))
	setAval := ui.UseEvent(Prevent(func() { commit(func(_ debtView, e *debt.PlanEdit) { e.By = debt.ByRate }) }))
	incExtra := ui.UseEvent(Prevent(func() { commit(func(v debtView, e *debt.PlanEdit) { e.Extra.Amount += step(v) }) }))
	decExtra := ui.UseEvent(Prevent(func() { commit(func(v debtView, e *debt.PlanEdit) { e.Extra.Amount -= step(v) }) }))
	clearExtra := ui.UseEvent(Prevent(func() { commit(func(_ debtView, e *debt.PlanEdit) { e.Extra.Amount = 0 }) }))
	suggestExtra := ui.UseEvent(Prevent(func() {
		commit(func(v debtView, e *debt.PlanEdit) {
			if v.Plan != nil {
				e.Extra = v.Suggested
			}
		})
	}))
	onExactExtra := ui.UseEvent(func(text string) {
		commit(func(v debtView, e *debt.PlanEdit) {
			if minor, err := money.ParseMinor(strings.TrimSpace(text), currency.Decimals(v.Currency())); err == nil {
				e.Extra.Amount = minor
			}
		})
	})

	view := computeDebtView(app)
	if view.Problem != "" {
		return Fragment() // the summary says why
	}
	base := view.Currency()
	isSnow := view.Edit.By == debt.ByBalance
	segSnow := "seg-btn"
	segAval := "seg-btn"
	if isSnow {
		segSnow += " is-active"
	} else {
		segAval += " is-active"
	}

	// Segmented method picker with a one-line "what this means" under each choice.
	methodPick := Div(css.Class("debt-tuner-block"),
		Span(css.Class("debt-tuner-label", tw.TextDim), uistate.T("debt.tuner.methodLabel")),
		Div(css.Class("seg"), Attr("role", "group"), Attr("aria-label", uistate.T("debt.tuner.methodLabel")),
			Button(ClassStr(segSnow), Type("button"), Attr("aria-pressed", ariaBool(isSnow)),
				Attr("data-testid", "debt-tuner-snowball"), OnClick(ui.Handler(setSnow)),
				Span(css.Class("seg-btn-title"), uistate.T("planning.snowball")),
				Span(css.Class("seg-btn-sub"), uistate.T("debt.tuner.snowballSub"))),
			Button(ClassStr(segAval), Type("button"), Attr("aria-pressed", ariaBool(!isSnow)),
				Attr("data-testid", "debt-tuner-avalanche"), OnClick(ui.Handler(setAval)),
				Span(css.Class("seg-btn-title"), uistate.T("planning.avalanche")),
				Span(css.Class("seg-btn-sub"), uistate.T("debt.tuner.avalancheSub"))),
		),
	)

	// Extra-payment stepper: a big tappable −/value/+ with an exact field and quick
	// "suggested"/"clear" chips beside it.
	extraStr := money.FormatMinor(view.Edit.Extra.Amount, currency.Decimals(base))
	extraPick := Div(css.Class("debt-tuner-block"),
		Span(css.Class("debt-tuner-label", tw.TextDim), uistate.T("debt.tuner.extraLabel", base)),
		Div(css.Class("debt-stepper"),
			Button(css.Class("debt-step-btn"), Type("button"), Attr("data-testid", "debt-extra-dec"),
				Attr("aria-label", uistate.T("debt.tuner.decrease")), OnClick(ui.Handler(decExtra)), "−"),
			Input(css.Class("field debt-step-input"), Type("number"), Attr("min", "0"), Step("1"),
				Attr("data-testid", "debt-extra-input"), Attr("aria-label", uistate.T("debt.tuner.extraLabel", base)),
				Value(extraStr), OnChange(ui.Handler(onExactExtra))),
			Button(css.Class("debt-step-btn"), Type("button"), Attr("data-testid", "debt-extra-inc"),
				Attr("aria-label", uistate.T("debt.tuner.increase")), OnClick(ui.Handler(incExtra)), "+"),
		),
		Div(css.Class("debt-tuner-chips"),
			Button(css.Class("chip-btn"), Type("button"), Attr("data-testid", "debt-extra-suggest"),
				Title(uistate.T("planning.fillSensibleTitle")), Disabled(view.Plan == nil), OnClick(ui.Handler(suggestExtra)), uistate.T("debt.tuner.suggest")),
			If(view.Edit.Extra.IsPositive(),
				Button(css.Class("chip-btn"), Type("button"), Attr("data-testid", "debt-extra-clear"),
					OnClick(ui.Handler(clearExtra)), uistate.T("debt.tuner.clear"))),
		),
	)

	body := debtSection("sec-tuner", uistate.T("debt.tuner.title"),
		debtOwnerLink("/allocate", uistate.T("debt.linkAllocate")),
		Fragment(
			P(css.Class("muted"), uistate.T("debt.tuner.hint")),
			Div(css.Class("debt-tuner-grid"), methodPick, extraPick),
			debtTunerReadout(view),
		))
	return debtTile("debt-tuner", body)
}

// debtTunerReadout shows what the saved plan leads to, and names the debts that are missing from it.
func debtTunerReadout(v debtView) ui.Node {
	if v.Plan == nil {
		text := uistate.T("debt.nothingPlanned")
		if v.owing() == 0 {
			text = uistate.T("debt.noDebts")
		}
		return Fragment(P(css.Class("debt-tuner-impact muted"), Attr("data-testid", "debt-tuner-no-plan"), text), debtLeftOut(v))
	}
	order, chosen := v.saved(), v.Plan.Chosen
	if !order.Ends {
		return Fragment(P(css.Class("debt-tuner-impact muted"), Attr("data-testid", "debt-tuner-not-viable"), uistate.T("planning.strategyNotViable")), debtLeftOut(v))
	}
	stats := Div(css.Class("debt-tuner-stats"),
		Attr("data-testid", "debt-tuner-stats"),
		tunerStat(uistate.T("debt.debtFreeLabel"), order.Done.Format("Jan 2006")),
		tunerStat(uistate.T("debt.tuner.timeToFree"), fmtMonthsHuman(order.Months)),
		tunerStat(uistate.T("debt.totalInterestLabel"), fmtMoney(order.Interest)),
	)

	// What the plan does compared with every debt by itself at its minimum. Handing the payment of a
	// debt that is gone to the next one saves something even without an extra.
	impact := func(text string) ui.Node {
		return P(css.Class("debt-tuner-impact"), Attr("data-testid", "debt-tuner-impact"), text)
	}
	var does ui.Node = Fragment()
	switch chosen.Effect {
	case debt.Sooner:
		does = impact(uistate.T("debt.tuner.impact", fmtSpan(chosen.By), fmtMoney(chosen.Saves)))
	case debt.Cheaper:
		does = impact(uistate.T("debt.tuner.impactCheaper", fmtMoney(chosen.Saves)))
	case debt.Ends:
		does = impact(uistate.T("debt.tuner.impactEnds"))
	}
	var hint ui.Node = Fragment()
	if chosen.Extra.IsZero() {
		hint = P(css.Class("debt-tuner-impact muted"), uistate.T("debt.tuner.addExtraHint"))
	}
	return Fragment(stats, does, hint, debtLeftOut(v))
}

// tunerStat is one label/value pair in the readout row.
func tunerStat(label, value string) ui.Node {
	return uiw.StatTile(uiw.StatTileProps{
		Label:      label,
		Value:      value,
		Class:      "debt-stat",
		LabelClass: "debt-stat-label " + tw.Fold(tw.TextDim),
		ValueClass: "debt-stat-value " + tw.Fold(tw.FontDisplay),
	})
}

// --- debt-learn: the teaching accordion -----------------------------------------

// debtLearnWidget is the "understand debt" panel: native disclosure cards that
// explain the strategies, the minimum-payment trap, utilization, the order to
// tackle debt, and when consolidating helps. Native <details> so it's keyboard-
// and screen-reader-friendly with no extra hook state. The first card is open.
func debtLearnWidget(props debtPanelProps) ui.Node {
	learn := func(id, q, aKey string, open bool) ui.Node {
		args := []any{css.Class("debt-learn-item"), Attr("data-testid", "debt-learn-"+id)}
		if open {
			args = append(args, Open(true))
		}
		args = append(args,
			Summary(css.Class("debt-learn-q"), Span(q)),
			P(css.Class("debt-learn-a", tw.TextDim), uistate.T(aKey)),
		)
		return Details(args...)
	}
	body := debtSection("sec-learn", uistate.T("debt.learn.title"), nil, Fragment(
		P(css.Class("muted"), uistate.T("debt.learn.hint")),
		Div(css.Class("debt-learn"),
			learn("methods", uistate.T("debt.learn.methodsQ"), "debt.learn.methodsA", true),
			learn("trap", uistate.T("debt.learn.trapQ"), "debt.learn.trapA", false),
			learn("utilization", uistate.T("debt.learn.utilQ"), "debt.learn.utilA", false),
			learn("order", uistate.T("debt.learn.orderQ"), "debt.learn.orderA", false),
			learn("consolidate", uistate.T("debt.learn.consolidateQ"), "debt.learn.consolidateA", false),
		),
	))
	return debtTile("debt-learn", body)
}

// --- shared helpers -------------------------------------------------------------

// fmtMonthsHuman renders a month count compactly (e.g. "3 yr 4 mo", "8 mo"), routed
// through the i18n catalog so no copy is hardcoded in view code.
func fmtMonthsHuman(months int) string {
	if months <= 0 {
		return uistate.T("debt.dur.now")
	}
	y, m := months/12, months%12
	switch {
	case y > 0 && m > 0:
		return uistate.T("debt.dur.yearsMonths", y, m)
	case y > 0:
		return uistate.T("debt.dur.years", y)
	default:
		return uistate.T("debt.dur.months", m)
	}
}
