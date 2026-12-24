// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// liveHealthInputs derives the financial-health signals through the SINGLE
// shared pure derivation (engineenv.HealthInputs) — the same one the health_*
// engine variables and the health_score formula molecule are computed from —
// so the reports and the formula surface can never disagree with the page.
func liveHealthInputs(app *appstate.App, now time.Time) healthscore.Inputs {
	return engineenv.HealthInputs(liveHealthData(app, now))
}

// liveHealthData returns the records behind the score.
func liveHealthData(app *appstate.App, now time.Time) engineenv.Data {
	settings := app.Settings()
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	return engineenv.Data{
		Ledger:   budgetLedgerForApp(app),
		Accounts: app.Accounts(), Transactions: app.Transactions(),
		Budgets: app.Budgets(), Categories: app.Categories(), Recurring: app.Recurring(),
		Rates: settings.RatesIn(base), HouseholdMethod: budgeting.ParseMethodology(settings.BudgetMethodology),
		Now: now,
	}.WithPreferences(uistate.LoadPrefs())
}

// healthReading is what the kernel answered for Health.
type healthReading struct {
	page health.Page
	err  error
}

var healthReadings = newViewCache[healthReading](1)

// readHealth asks the kernel once for each state of the records and each day.
func readHealth(app *appstate.App) (health.Page, error) {
	key := revKey(app) + "|" + time.Now().Format(time.DateOnly)
	read := memoByRev(healthReadings, key, func() healthReading {
		host, err := uistate.Kernel()
		if err != nil {
			return healthReading{err: err}
		}
		page, err := host.Health.Page(context.Background())
		return healthReading{page: page, err: err}
	})
	return read.page, read.err
}

// healthKeys are the names of the factors in copy, formulas and test ids.
var healthKeys = map[health.FactorKind]string{
	health.KeptFactor: "savings", health.ReserveFactor: "emergency", health.PaymentsFactor: "debt",
	health.BudgetsFactor: "budget", health.CardsFactor: "utilization", health.WorthFactor: "nw-trend",
}

func healthName(kind health.FactorKind) string { return uistate.T("health.name." + healthKeys[kind]) }
func healthGoal(kind health.FactorKind) string { return uistate.T("health.goal." + healthKeys[kind]) }

// healthHue maps a 0–100 score to a continuous red→amber→green hue (HSL), so the
// score ring shifts smoothly with the number rather than snapping at band edges.
// The band label carries the categorical meaning; the hue is the analog cue.
func healthHue(score int) int { return score * 13 / 10 } // 0 → 0 (red), 100 → 130 (green)

// healthColor is the ring/figure stroke for a score (a vivid HSL), or a calm dim
// grey for the "not enough data" state.
func healthColor(score *health.Score) string {
	if score == nil {
		return "var(--text-dim)"
	}
	return fmt.Sprintf("hsl(%d, 64%%, 52%%)", healthHue(score.Points))
}

// healthBandName is the name of the band, or that there is too little for a score.
func healthBandName(score *health.Score) string {
	if score == nil {
		return uistate.T("health.band.none")
	}
	return uistate.T("health.band." + string(score.Band))
}

// healthTextTone maps a band to one of the app's semantic tone classes for the
// band label and figure text.
func healthTextTone(b health.Band) string {
	switch b {
	case health.Excellent, health.Good:
		return "text-up"
	case health.Fair:
		return "text-warn"
	case health.Critical, health.Weak:
		return "text-down"
	default:
		return "text-dim"
	}
}

func healthScoreTone(score *health.Score) string {
	if score == nil {
		return "text-dim"
	}
	return healthTextTone(score.Band)
}

// healthValue is the current value of a factor that counts, and the time it is about.
func healthValue(page health.Page, kind health.FactorKind) (value, window string) {
	percent := func(hundredths int) string { return fmt.Sprintf("%d%%", hundredths/100) }
	window = uistate.T("healthx.windowTrailing3mo")
	switch kind {
	case health.KeptFactor:
		switch page.Kept.Case {
		case health.Overspends:
			return uistate.T("health.value.overspent", fmtMoney(page.Kept.Left)), window
		case health.NothingIn:
			return uistate.T("health.value.noIncome"), window
		}
		return percent(page.Kept.Percent), window
	case health.ReserveFactor:
		return uistate.T("health.value.months", healthMonths(page.Reserve.Tenths)), window
	case health.PaymentsFactor:
		switch page.Payments.Case {
		case health.NoDebts:
			return uistate.T("health.value.noDebt"), window
		case health.PaysFromNothing:
			return uistate.T("health.value.noIncome"), window
		}
		return percent(page.Payments.Percent), window
	case health.BudgetsFactor:
		value = uistate.T("health.value.budgets", page.Budgets.Kept, page.Budgets.Count)
		if page.Budgets.Last {
			return value, uistate.T("healthx.windowPriorPeriod")
		}
		return value, uistate.T("healthx.windowCurrentPeriod")
	case health.CardsFactor:
		return percent(page.Cards.Percent), uistate.T("healthx.windowAsOfToday")
	default:
		sign := map[health.Way]string{health.Up: "+", health.Down: "−"}[page.Worth.Way]
		return fmt.Sprintf("%s%d.%d%%", sign, page.Worth.Percent/100, page.Worth.Percent%100/10), uistate.T("healthx.windowSixMonths")
	}
}

// healthMonths writes tenths of a month with one decimal.
func healthMonths(tenths int64) string { return fmt.Sprintf("%d.%d", tenths/10, tenths%10) }

// healthBarTone maps a factor score to a progress-bar background tone.
func healthBarTone(score int) string {
	switch {
	case score >= 60:
		return "bg-up"
	case score >= 40:
		return "bg-warn"
	default:
		return "bg-down"
	}
}

// healthMeterBar renders a factor value meter: a track with a fill whose width is the
// value (fill 0..1) and a slim tick at the target (tick 0..1). Fill color is the factor's
// status tone (good/warn/bad by score), so bar LENGTH and COLOR carry complementary facts.
func healthMeterBar(fill, tick float64, score int, label string) ui.Node {
	tone := "is-bad"
	switch {
	case score >= 60:
		tone = "is-good"
	case score >= 40:
		tone = "is-warn"
	}
	return Div(css.Class("hlt-meter"),
		Attr("role", "meter"), Attr("aria-label", label),
		Attr("aria-valuemin", "0"), Attr("aria-valuemax", "100"),
		Attr("aria-valuenow", fmt.Sprintf("%d", int(fill*100+0.5))),
		Div(ClassStr("hlt-meter-fill "+tone), Attr("aria-hidden", "true"),
			Style(map[string]string{"width": fmt.Sprintf("%.1f%%", fill*100)})),
		Div(css.Class("hlt-meter-tick"), Attr("aria-hidden", "true"),
			Title(uistate.T("health.meterTarget")),
			Style(map[string]string{"left": fmt.Sprintf("%.1f%%", tick*100)})),
	)
}

// healthRing renders the circular score gauge as an SVG: a faint full track plus a
// stroked arc whose length is the score and whose color is the continuous hue. The
// score figure is overlaid in the display font (and picks up the count-up tween via
// the `fig` class). size is the outer pixel diameter.
func healthRing(score *health.Score, size int) ui.Node {
	// R52/R64 a11y: the ring is the primary score visual, so give it a real
	// screen-reader name (role=img + a one-sentence label with the score and band)
	// rather than hiding it; the overlay number below is then aria-hidden so the
	// score isn't announced twice.
	points, figure, label := 0, "—", uistate.T("health.ringLabelNoData")
	if score != nil {
		points, figure = score.Points, fmt.Sprintf("%d", score.Points)
		label = uistate.T("health.ringLabel", points, healthBandName(score))
	}
	center := Div(ClassStr("fig "+tw.Fold(tw.FontDisplay, tw.LeadingNone)+" "+tw.ColorClass(healthScoreTone(score))),
		Style(map[string]string{"font-size": fmt.Sprintf("%dpx", size/3)}), figure)
	below := Div(css.Class("t-caption", tw.TextFaint), Style(map[string]string{"margin-top": "var(--space-1)"}), uistate.T("health.outOf100"))
	return scoreRingNode(float64(points), healthColor(score), size, label, center, below)
}

// healthDeltaLine renders the change since the end of last month, or a calm note when there is nothing
// to compare with.
func healthDeltaLine(change health.Change) ui.Node {
	switch change.Way {
	case health.Up:
		return Div(ClassStr("t-caption "+tw.ColorClass("text-up")), uistate.T("health.deltaUp", change.Points))
	case health.Down:
		return Div(ClassStr("t-caption "+tw.ColorClass("text-down")), uistate.T("health.deltaDown", change.Points))
	case health.Same:
		return Div(css.Class("t-caption", tw.TextDim), uistate.T("health.deltaFlat"))
	default:
		return Div(css.Class("t-caption", tw.TextFaint), uistate.T("health.firstReading"))
	}
}

// healthWaiting says what the first score is waiting for.
func healthWaiting(page health.Page) string {
	if page.Ready.IsZero() {
		return uistate.T("health.noDataHint")
	}
	return uistate.T("health.ready", uistate.LoadPrefs().FormatDate(page.Ready))
}

// healthWidgetNode is the dashboard "Financial health" bento tile (R27). It is a component (rendered
// via ui.CreateElement) so it can own its hooks safely from the dashboard's widget map, where calling
// hooks inline would violate the stable-position rule.
func healthWidgetNode(struct{}) ui.Node {
	nav := router.UseNavigate()
	openSteps := ui.UseEvent(func() { nav.Navigate(uistate.RoutePath("/health")) })
	message := func(text string) ui.Node {
		return uiw.Widget(uiw.WidgetProps{ID: "health", Title: uistate.T("dashboard.healthScore"), Body: P(css.Class("empty"), text)})
	}
	app := appstate.Default
	if app == nil {
		return message(uistate.T("common.notReady"))
	}
	_ = uistate.UseDataRevision().Get() // re-render on any data mutation
	page, err := readHealth(app)
	if err != nil {
		return message(uistate.KernelProblem(err))
	}

	var right ui.Node
	if page.Score == nil {
		right = Div(css.Class(tw.Flex1),
			Div(ClassStr("t-figure "+tw.Fold(tw.FontDisplay)+" "+tw.ColorClass("text-dim")), healthBandName(nil)),
			P(css.Class("t-caption", tw.TextFaint, tw.Mt1), healthWaiting(page)),
		)
	} else {
		weakLine := Fragment()
		if gap := page.Score.Gap; gap != "" {
			value, window := healthValue(page, gap)
			weakLine = Div(css.Class("t-caption", tw.TextDim, tw.Mt2),
				Span(css.Class(tw.TextFaint), uistate.T("health.weakestLabel")),
				Text(healthName(gap)+" "+value+" → "+healthGoal(gap)),
				Span(css.Class(tw.TextFaint), " · "+window))
		}
		right = Div(css.Class(tw.Flex1, tw.Flex, tw.FlexCol, tw.JustifyCenter),
			Div(ClassStr("t-figure "+tw.Fold(tw.FontDisplay)+" "+tw.ColorClass(healthScoreTone(page.Score))), healthBandName(page.Score)),
			healthDeltaLine(page.Change),
			weakLine,
			Div(css.Class(tw.Mt2, tw.Flex, tw.ItemsCenter, tw.Gap2),
				Button(css.Class("btn-link"), OnClick(openSteps), uistate.T("health.viewSteps")),
				// AG7: ask the assistant to explain how this score is derived.
				ExplainChip(ExplainChipProps{VarName: "health_score", Label: "health score"})),
		)
	}

	return uiw.Widget(uiw.WidgetProps{
		ID: "health", Title: uistate.T("dashboard.healthScore"),
		Draggable: true, Resizable: true, GridColumn: "1 / span 2", GridRow: "8",
		Body: Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap5), healthRing(page.Score, 110), right),
	})
}

// hltTile wraps a tile body in the shared Widget chrome at an explicit bento
// column placement ("1 / span 4" full-width, "span 2" for a half-width pair).
func hltTile(tid, col string, body ui.Node) ui.Node {
	return uiw.Widget(uiw.WidgetProps{
		ID: tid, Title: "", GridColumn: col, Draggable: false, Resizable: false, Preview: true,
		Body: body,
	})
}

// hltSection wraps a tile body with the shared serif section-title chrome.
func hltSection(sid, title string, action, body ui.Node) ui.Node {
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

// healthFactorVarName mirrors engineenv's factor-key → variable mapping for the
// per-factor variable chips (the "addressable" identity of each factor).
func healthFactorVarName(key string) string {
	if key == "nw-trend" {
		return "health_trend"
	}
	return "health_" + key
}

// healthFactorTileProps drives one factor tile; its own component so the drill OnClick hook sits at a
// stable position. MolFormula maps molecule name → formula so the tile can show a factor's live
// composition (molecule = atoms) for the molecule-backed factors.
type healthFactorTileProps struct {
	Page       health.Page
	Kind       health.FactorKind
	Route      string
	OnOpen     func()
	MolFormula map[string]string
}

// healthFactorEq returns a factor's underlying value variable, the right-hand side
// of its composition, and whether that value variable is a real engine MOLECULE.
// Molecule-backed factors (savings_rate, credit_utilization, net_worth) show their
// live formula pulled from the engine; the rest are Go-scored on-device, so their
// composition is the conceptual expression over the atoms that feed it.
func healthFactorEq(key string, molF map[string]string) (lhs, rhs string, isMol bool) {
	switch key {
	case "savings":
		return "savings_rate", molF["savings_rate"], true
	case "utilization":
		return "credit_utilization", molF["credit_utilization"], true
	case "nw-trend":
		return "net_worth", molF["net_worth"], true
	case "emergency":
		return "health_emergency_months", "liquid_cash ÷ avg_monthly_cost", false
	case "debt":
		return "health_obligation_pct", "Σ minimum_payments ÷ monthly_income", false
	case "budget":
		return "health_budget", "budgets_within_limit ÷ total_budgets × 100", false
	}
	return healthFactorVarName(key), "", false
}

// healthFactorTile renders one factor in depth: the current value vs its target, the points it has, WHY
// the factor matters, the plain-English scoring curve, its live engine-variable identity, and an "Act on
// this" drill to the screen where the user improves it.
func healthFactorTile(p healthFactorTileProps) ui.Node {
	open := ui.UseEvent(Prevent(func() { p.OnOpen() }))
	key, name := healthKeys[p.Kind], healthName(p.Kind)
	why := P(css.Class("muted", tw.Mt2), uistate.T("health.f."+key+".why"))
	for _, left := range p.Page.NotCounted {
		if left.Kind == p.Kind {
			reason := uistate.T("health.left." + string(left.Reason))
			if left.Reason == health.NoRate {
				reason = uistate.T("health.left.noRate", strings.Join(left.Missing, ", "))
			}
			return hltSection("sec-hf-"+key, name, nil, Fragment(P(css.Class("empty"), Attr("data-testid", "hf-na-"+key), reason), why))
		}
	}
	var f health.Factor
	for _, factor := range p.Page.Factors {
		if factor.Kind == p.Kind {
			f = factor
		}
	}

	var act ui.Node = Fragment()
	if p.Route != "" {
		act = Button(css.Class("btn", "btn-sm"), Type("button"), Attr("data-testid", "hf-act-"+key),
			Attr("aria-label", uistate.T("health.stepOpen", name)), OnClick(open), uistate.T("health.act"))
	}
	// ONE number story per tile: the current value fused with its target into a single met/unmet
	// statement, and the meter as the only score visual.
	goal := healthGoal(p.Kind)
	target := Span(css.Class("t-caption", tw.TextDim), Attr("data-testid", "hf-unmet-"+key), uistate.T("health.target", goal))
	if f.Rating == health.OnTarget {
		target = Span(ClassStr("t-caption "+tw.ColorClass("text-up")), Attr("data-testid", "hf-met-"+key), uistate.T("health.onTarget", goal))
	}
	value, window := healthValue(p.Page, p.Kind)
	return hltSection("sec-hf-"+key, name, nil, Fragment(
		Div(css.Class("hlt-factor-head"),
			Span(ClassStr("hlt-factor-value "+tw.Fold(tw.FontDisplay)+" "+tw.ColorClass(healthTextTone(healthBandForScore(f.Percent)))), value),
			target,
		),
		P(css.Class("t-caption", tw.TextFaint), Attr("data-testid", "hf-period-"+key), window),
		// The bar is the part of its points the factor has, and the tick is where it begins to be good.
		healthMeterBar(float64(f.Percent)/100, float64(f.GoodFrom)/100, f.Percent, name),
		If(len(f.Missing) > 0, P(css.Class("t-caption", tw.TextDim), uistate.T("health.missing", strings.Join(f.Missing, ", ")))),
		why,
		healthCurve(key, name, f, p.MolFormula),
		Div(css.Class("hlt-factor-foot"), Span(), act),
	))
}

// healthCurve is the disclosure with how a factor is measured and scored.
func healthCurve(key, name string, f health.Factor, molecules map[string]string) ui.Node {
	varName := healthFactorVarName(key)
	eqLHS, eqRHS, eqIsMol := healthFactorEq(key, molecules)
	eqNote := uistate.T("health.derivedNote")
	if eqIsMol {
		eqNote = uistate.T("health.molNote")
	}
	return Details(css.Class("hlt-curve"),
		Summary(Attr("aria-label", uistate.T("healthx.curveAria", name)), uistate.T("health.curveSummary")),
		// Composition: plain-language formula, then the actual equation — a live molecule for the
		// molecule-backed factors, else the on-device composition over atoms.
		Div(css.Class("hlt-detail"),
			Span(css.Class("hlt-detail-label"), uistate.T("health.formulaLabel")),
			P(css.Class("t-caption", tw.TextFaint), uistate.T("health.f."+key+".formula")),
			If(eqRHS != "", Fragment(
				Code(css.Class("hlt-eq"), Attr("data-testid", "hf-eq-"+key), eqLHS+" = "+eqRHS),
				Span(css.Class("hlt-eq-note", tw.TextFaint), eqNote),
			)),
		),
		Div(css.Class("hlt-detail"),
			Span(css.Class("hlt-detail-label"), uistate.T("health.scoringLabel")),
			P(css.Class("t-caption", tw.TextFaint), uistate.T("health.f."+key+".curve")),
			If(f.Of > 0, P(css.Class("t-caption", tw.TextFaint), uistate.T("health.points", f.Points, f.Of))),
			Div(css.Class("hlt-varchip"), Attr("data-testid", "hf-var-"+key),
				Title(uistate.T("health.varChipTitle")),
				Code(varName), Span(css.Class(tw.TextDim), fmt.Sprintf(" · %d", f.Percent)),
			),
		),
		Div(css.Class("hlt-detail"),
			Span(css.Class("hlt-detail-label"), uistate.T("health.exampleLabel")),
			P(css.Class("t-caption", tw.TextFaint), uistate.T("health.f."+key+".example")),
		),
	)
}

// HealthScreen is the full /health page, a widgetized bento surface: the hero (score ring + band +
// change + the score's FORMULA identity), what would happen if something went wrong, six factor tiles,
// where money leaks, where to focus next, the score at the end of each month, and an opt-in
// FormulaBuilder. Every figure comes from the health area of the kernel.
func HealthScreen() ui.Node {
	nav := router.UseNavigate()
	showFormulas := ui.UseState(false)
	toggleFormulas := ui.UseEvent(Prevent(func() { showFormulas.Set(!showFormulas.Get()) }))
	// When the metrics workspace is revealed it mounts at the bottom of a long page —
	// scroll it into view so the toggle visibly does something (review finding #1).
	ui.UseEffect(func() func() {
		if showFormulas.Get() {
			smoothScrollToSection("sec-health-formulas")
		}
		return nil
	}, showFormulas.Get())
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	_ = uistate.UseDataRevision().Get()
	page, err := readHealth(app)
	if err != nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.KernelProblem(err))})
	}
	if page.Empty {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("health.noDataHint"))})
	}

	// The score's formula identity: the health_score molecule as persisted (a user
	// edit under Formulas travels here too — the page reads what the engine reads).
	molecules := make(map[string]string)
	for _, m := range app.Molecules() {
		molecules[m.Name] = m.Formula
	}
	open := func(kind health.FactorKind) func() {
		return func() { nav.Navigate(uistate.RoutePath(healthStepRoute(healthKeys[kind]))) }
	}
	tiles := []ui.Node{healthHero(page, molecules["health_score"], showFormulas.Get(), toggleFormulas)}
	if len(page.Shocks) > 0 {
		tiles = append(tiles, ui.CreateElement(healthStressTile, healthStressProps{Page: page}))
	}
	for _, kind := range []health.FactorKind{health.KeptFactor, health.ReserveFactor, health.PaymentsFactor, health.BudgetsFactor, health.CardsFactor, health.WorthFactor} {
		key := healthKeys[kind]
		tiles = append(tiles, hltTile("hlt-"+key, "span 2", ui.CreateElement(healthFactorTile, healthFactorTileProps{
			Page: page, Kind: kind, Route: healthStepRoute(key), MolFormula: molecules, OnOpen: open(kind),
		})))
	}
	if page.Kept != nil {
		tiles = append(tiles, ui.CreateElement(healthLeaksTile, healthLeaksProps{Kept: *page.Kept}))
	}
	if steps := healthSteps(page, open); steps != nil {
		tiles = append(tiles, steps)
	}
	if len(page.History) >= 2 {
		tiles = append(tiles, healthHistory(page))
	}
	if showFormulas.Get() {
		tiles = append(tiles, hltTile("hlt-formula-builder", "1 / span 4", Div(Attr("id", "sec-health-formulas"),
			P(css.Class("t-caption", tw.TextDim), Style(map[string]string{"margin": "0 0 var(--space-2)"}), uistate.T("health.formulaHint")),
			ui.CreateElement(FormulaBuilder, FormulaBuilderProps{Title: uistate.T("health.metricsShow"), Initial: "health_score", ShowSaved: true}),
		)))
	}
	return Div(css.Class("bento bento-health"), tiles)
}

// healthHero is the score with its band, its change, what it is made of and its formula.
func healthHero(page health.Page, formula string, formulas bool, toggle ui.Handler) ui.Node {
	class, label := "strip-toggle", uistate.T("health.metricsShow")
	if formulas {
		class, label = class+" is-on", uistate.T("health.metricsHide")
	}
	button := Button(ClassStr(class), Type("button"), Attr("aria-pressed", ariaBool(formulas)),
		Attr("data-testid", "health-toggle-formulas"), Title(uistate.T("health.metricsTitle")), OnClick(toggle), Text(label))
	spaced := Style(map[string]string{"margin-top": "var(--space-2)"})
	runway, deficit, missing := Fragment(), Fragment(), Fragment()
	if page.Reserve != nil {
		runway = Div(ClassStr("t-caption "+tw.Fold(tw.FontDisplay)+" "+tw.ColorClass("text-dim")), Attr("data-testid", "health-runway-hero"), spaced,
			uistate.T("healthx.runwayHero", uistate.T("health.value.months", healthMonths(page.Reserve.Tenths))))
	}
	if page.Kept != nil && page.Kept.Case != health.Keeps {
		deficit = Div(ClassStr("t-caption "+tw.ColorClass("text-down")), spaced, uistate.T("health.deficitWarning"))
	}
	if len(page.Missing) > 0 {
		missing = Div(css.Class("t-caption", tw.TextDim), spaced, uistate.T("health.missing", strings.Join(page.Missing, ", ")))
	}
	under := healthDeltaLine(page.Change)
	if page.Score == nil {
		under = Div(css.Class("t-caption", tw.TextFaint), healthWaiting(page))
	}
	return hltTile("hlt-hero", "1 / span 4", hltSection("sec-health-hero", uistate.T("health.title"), button, Fragment(
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap5, tw.FlexWrap),
			healthRing(page.Score, 150),
			Div(css.Class(tw.Flex1, tw.Flex, tw.FlexCol, tw.JustifyCenter),
				Div(ClassStr("t-figure-lg "+tw.Fold(tw.FontDisplay)+" "+tw.ColorClass(healthScoreTone(page.Score))), healthBandName(page.Score)),
				under, runway, deficit, missing,
			),
		),
		healthContribBar(page),
		// The score IS a formula: the live molecule folds behind a quiet
		// disclosure so the hero stays glanceable, one click from the audit.
		If(formula != "", Details(css.Class("hlt-formula"), Attr("data-testid", "health-formula"),
			Summary(css.Class("t-caption", tw.TextDim), uistate.T("health.formulaTitle")),
			Code(css.Class("hlt-formula-code"), "health_score = "+formula),
			P(css.Class("t-caption", tw.TextFaint), uistate.T("health.formulaNote")),
		)),
	)))
}

// healthSteps lists at most three factors that are not good yet, the one that cost most points first.
func healthSteps(page health.Page, open func(health.FactorKind) func()) ui.Node {
	if page.Score == nil {
		return nil
	}
	rows := []any{css.Class(tw.Flex, tw.FlexCol, tw.Gap3)}
	for _, factor := range page.Factors {
		if factor.Rating == health.OnTarget || len(rows) > 3 {
			continue
		}
		key := healthKeys[factor.Kind]
		rows = append(rows, ui.CreateElement(healthStepRow, healthStepRowProps{
			Factor: healthName(factor.Kind), Action: uistate.T("health.step." + key), Target: healthGoal(factor.Kind),
			Route: healthStepRoute(key), OnOpen: open(factor.Kind),
		}))
	}
	if len(rows) == 1 {
		return nil
	}
	return hltTile("hlt-steps", "1 / span 4", hltSection("sec-health-steps", uistate.T("health.stepsTitle"), nil, Fragment(
		Div(rows...),
		P(css.Class("t-caption", tw.TextFaint, tw.Mt2), uistate.T("health.privacy")),
	)))
}

// healthHistory charts the score at the end of each month, worked out from the records.
func healthHistory(page health.Page) ui.Node {
	values, labels, texts := make([]float64, len(page.History)), make([]string, len(page.History)), make([]string, len(page.History))
	for i, reading := range page.History {
		values[i], labels[i], texts[i] = float64(reading.Points), reading.Day.Format("Jan"), fmt.Sprintf("%d", reading.Points)
	}
	last := page.History[len(page.History)-1].Points
	takeaway := uistate.T("health.historyFlat", last)
	switch change := last - page.History[0].Points; {
	case change > 0:
		takeaway = uistate.T("health.historyUp", change, len(values))
	case change < 0:
		takeaway = uistate.T("health.historyDown", -change, len(values))
	}
	return hltTile("hlt-history", "1 / span 4", hltSection("sec-health-history", uistate.T("health.historyTitle"), nil, Fragment(
		P(ClassStr("rpt-takeaway "+tw.Fold(tw.FontDisplay)), Attr("data-testid", "health-history-takeaway"), takeaway),
		uiw.AreaChart(uiw.AreaChartProps{
			Values: values, Stroke: chartLineColor(uistate.CurrentAccent()), GradientID: "hlt-history",
			Label: uistate.T("health.historyTitle"), Labels: labels, ValueLabels: texts,
		}),
	)))
}

// healthStepRoute maps a health-factor key to the screen where the user acts on
// it, so a "Where to focus next" step becomes a one-click drill-down. Returns ""
// for keys with no natural destination (the step then renders non-clickable).
func healthStepRoute(key string) string {
	switch key {
	case "savings":
		return "/transactions" // trim spending — review where the money goes
	case "emergency":
		return "/goals" // build an emergency-fund goal
	case "debt":
		return "/debt" // the debt-payoff planner
	case "budget":
		return "/budgets" // bring over-budget categories back in line
	case "utilization":
		return "/credit" // pay down card balances
	case "nw-trend":
		return "/networth" // the dedicated net-worth page (assets vs liabilities over time)
	default:
		return ""
	}
}

type healthStepRowProps struct {
	Factor, Action, Target, Route string
	OnOpen                        func()
}

// healthStepRow renders one prioritized "focus next" step. When a Route exists
// the whole row is a button that drills to that screen (R52 decision→action); it
// is its own component so the OnClick hook sits at a stable position (steps render
// in a variable-length loop — the framework no-hooks-in-loops rule).
func healthStepRow(p healthStepRowProps) ui.Node {
	open := ui.UseEvent(Prevent(func() { p.OnOpen() }))
	body := Fragment(
		Div(ClassStr("t-body "+tw.Fold(tw.FontMedium)), p.Factor),
		Div(css.Class("t-caption", tw.TextDim), p.Action),
		Div(css.Class("t-caption", tw.TextFaint), uistate.T("health.targetLabel", p.Target)),
	)
	if p.Route == "" {
		return Div(css.Class("row", tw.Flex, tw.FlexCol, tw.Gap1), body)
	}
	// A clickable step: lay the text beside a chevron so it reads as an action, not a
	// static note (review finding #8).
	return Button(css.Class("row", "hlt-step-row", tw.Flex, tw.ItemsCenter, tw.JustifyBetween, tw.Gap3, tw.TextLeft, tw.WFull, tw.HoverBgHover),
		Type("button"), Attr("data-testid", "health-step"),
		Attr("aria-label", uistate.T("health.stepOpen", p.Factor)),
		OnClick(open),
		Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1), body),
		uiw.Icon(icon.ChevronRight, css.Class(tw.ShrinkO, tw.W4, tw.H4, tw.TextFaint)),
	)
}

// healthBandForScore gives the tone of a factor by the bands of the score.
func healthBandForScore(score int) health.Band {
	switch {
	case score >= 80:
		return health.Excellent
	case score >= 60:
		return health.Good
	case score >= 40:
		return health.Fair
	case score >= 25:
		return health.Weak
	default:
		return health.Critical
	}
}
