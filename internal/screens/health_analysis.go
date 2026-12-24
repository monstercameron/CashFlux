// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"strconv"
	"strings"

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

// contribTone maps a factor score to the contribution-bar segment class.
func contribTone(score int) string {
	switch {
	case score >= 60:
		return "is-good"
	case score >= 40:
		return "is-warn"
	default:
		return "is-bad"
	}
}

// healthContribBar answers "why this number?" at a glance: a single 0–100 bar segmented by the points
// each factor has, coloured by how strong it is, with the empty tail showing the points that are lost.
// The points add up to the score, less what overspending takes off.
func healthContribBar(page health.Page) ui.Node {
	if page.Score == nil {
		return Fragment()
	}
	bars := make([]ui.Node, 0, len(page.Factors))
	legend := make([]ui.Node, 0, len(page.Factors)+1)
	key := func(tone, name string, points int) ui.Node {
		return Span(css.Class("hlt-contrib-key"),
			Span(ClassStr("hlt-contrib-dot "+tone), Attr("aria-hidden", "true")),
			Span(css.Class("hlt-contrib-name"), name),
			Span(css.Class("hlt-contrib-pts", tw.TextDim), fmt.Sprintf("%+d", points)))
	}
	for _, f := range page.Factors {
		name, tone := healthName(f.Kind), contribTone(f.Percent)
		if f.Points > 0 {
			bars = append(bars, Div(ClassStr("hlt-contrib-seg "+tone), Attr("title", fmt.Sprintf("%s +%d", name, f.Points)),
				Style(map[string]string{"width": fmt.Sprintf("%d%%", f.Points)})))
		}
		legend = append(legend, key(tone, name, f.Points))
	}
	if page.Score.Deducted > 0 {
		legend = append(legend, key("is-bad", uistate.T("healthx.deducted"), -page.Score.Deducted))
	}
	return Div(css.Class("hlt-contrib"),
		Span(css.Class("hlt-detail-label"), uistate.T("healthx.whyScore")),
		Div(withNodes([]any{css.Class("hlt-contrib-bar"), Attr("role", "img"), Attr("aria-label", uistate.T("healthx.whyScoreAria", page.Score.Points))}, bars)...),
		Div(withNodes([]any{css.Class("hlt-contrib-legend")}, legend)...),
	)
}

type healthStressProps struct{ Page health.Page }

// healthChipProps is one selectable value chip in the stress controls; its own
// component so the per-chip OnClick hook sits at a stable position.
type healthChipProps struct {
	Label  string
	Aria   string // full accessible name (the bare "10%" doesn't say which shock)
	Active bool
	Key    string
	OnPick func()
}

func healthStressChip(p healthChipProps) ui.Node {
	on := ui.UseEvent(Prevent(func() { p.OnPick() }))
	cls := "chip-btn"
	if p.Active {
		cls += " is-active"
	}
	args := []any{ClassStr(cls), Type("button"), Attr("aria-pressed", ariaBool(p.Active)),
		Attr("data-testid", "stress-chip-"+p.Key), OnClick(on)}
	if p.Aria != "" {
		args = append(args, Attr("aria-label", p.Aria))
	}
	args = append(args, p.Label)
	return Button(args...)
}

// healthStressTile is the what-if surface: pick a size of a shock and read what it would do.
func healthStressTile(props healthStressProps) ui.Node {
	cut, bill, rates := ui.UseState(-1), ui.UseState(-1), ui.UseState(-1)
	shocks := map[health.ShockKind]health.Shock{}
	for _, shock := range props.Page.Shocks {
		shocks[shock.Kind] = shock
	}
	runway := uistate.T("healthx.stressUnavailable")
	if reserve := props.Page.Reserve; reserve != nil {
		runway = uistate.T("healthx.runwayLead", fmtMoney(reserve.Cash), uistate.T("health.value.months", healthMonths(reserve.Tenths)))
		for _, factor := range props.Page.Factors {
			if factor.Kind == health.ReserveFactor {
				runway = healthWithout(runway, factor.Missing)
			}
		}
	}
	row := func(shock health.Shock, picked int, pick func(int), label, testid string) ui.Node {
		if picked < 0 || picked >= len(shock.Sizes) {
			picked = shock.Standard
		}
		chips, out := []any{css.Class("hlt-stress-chips")}, uistate.T("healthx.stressUnavailable")
		for i, size := range shock.Sizes {
			chip := healthChipProps{Active: i == picked, OnPick: func() { pick(i) }}
			chip.Label, chip.Aria, chip.Key = healthShockSize(shock.Kind, size)
			chips = append(chips, ui.CreateElement(healthStressChip, chip))
			if chip.Active {
				out = healthWithout(healthOutcome(size), shock.Missing)
			}
		}
		return Div(css.Class("hlt-stress-row"),
			Div(css.Class("hlt-stress-ctrl"), Span(css.Class("hlt-stress-label", tw.TextDim), uistate.T(label)), Div(chips...)),
			P(css.Class("hlt-stress-out"), Attr("data-testid", testid), out),
		)
	}
	return hltTile("hlt-stress", "1 / span 4", hltSection("sec-health-stress", uistate.T("healthx.stressTitle"), nil, Fragment(
		P(css.Class("muted"), uistate.T("healthx.stressHint")),
		P(css.Class("hlt-stress-lead"), Attr("data-testid", "stress-runway"), runway),
		row(shocks[health.PayCut], cut.Get(), func(i int) { cut.Set(i) }, "healthx.dropLabel", "stress-drop"),
		row(shocks[health.Bill], bill.Get(), func(i int) { bill.Set(i) }, "healthx.surpriseLabel", "stress-surprise"),
		row(shocks[health.Rates], rates.Get(), func(i int) { rates.Set(i) }, "healthx.rateLabel", "stress-rate"),
	)))
}

// healthWithout adds to a sentence which currencies its figures leave out.
func healthWithout(text string, missing []string) string {
	if len(missing) == 0 {
		return text
	}
	return text + " " + uistate.T("health.missing", strings.Join(missing, ", "))
}

// healthShockSize names one size of a shock, briefly, in full, and for tests.
func healthShockSize(kind health.ShockKind, size health.Outcome) (label, aria, key string) {
	percent := strconv.Itoa(size.Percent)
	switch kind {
	case health.PayCut:
		return percent + "%", uistate.T("healthx.dropAria", size.Percent), "drop-" + percent
	case health.Bill:
		amount := fmtMoney(size.Bill)
		return amount, uistate.T("healthx.surpriseAria", amount), "sur-" + strconv.FormatInt(size.Bill.Amount, 10)
	default:
		return "+" + percent, uistate.T("healthx.rateAria", size.Percent), "rate-" + percent
	}
}

// healthOutcome says what one size of a shock would do.
func healthOutcome(size health.Outcome) string {
	switch size.Case {
	case health.Spares:
		return uistate.T("healthx.dropOk", size.Percent, fmtMoney(size.Amount))
	case health.Lasts:
		return uistate.T("healthx.dropNegative", size.Percent, uistate.T("health.value.months", healthMonths(size.Tenths)))
	case health.NoCash:
		return uistate.T("healthx.dropNoCash", size.Percent)
	case health.Leaves:
		return uistate.T("healthx.surpriseOk", fmtMoney(size.Bill), fmtMoney(size.Amount))
	case health.Owes:
		if size.Interest == nil {
			return uistate.T("healthx.surpriseDebtOnly", fmtMoney(size.Bill), fmtMoney(size.Amount))
		}
		return uistate.T("healthx.surpriseDebt", fmtMoney(size.Bill), fmtMoney(size.Amount), fmtMoney(*size.Interest))
	case health.CostsMore:
		return uistate.T("healthx.rateOut", size.Percent, fmtMoney(size.Amount), fmtMoney(size.Year))
	default:
		return uistate.T("healthx.rateNoCards")
	}
}

type healthLeaksProps struct{ Kept health.Kept }

// healthLeaksTile shows the money that quietly leaves every month: what the repeating payments cost, and
// the categories that cost more lately than they usually do.
func healthLeaksTile(props healthLeaksProps) ui.Node {
	nav := router.UseNavigate()
	txFilter := uistate.UseTxFilter()
	// Drill a creep category to its contributing transactions (review finding #4).
	openCategory := func(id string) {
		f := uistate.TxFilter{Category: id}.Normalize()
		txFilter.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	}
	load := P(css.Class("empty"), uistate.T("healthx.noRecurring"))
	if bills := props.Kept.Bills; !bills.Amount.IsZero() {
		load = Div(css.Class("hlt-leak-head"),
			Span(ClassStr("hlt-leak-figure "+tw.Fold(tw.FontDisplay)), uistate.T("healthx.recurringPerMo", fmtMoney(bills.Amount))))
	}
	creep := P(css.Class("t-caption", tw.TextFaint), uistate.T("healthx.noCreep"))
	if len(props.Kept.Higher) > 0 {
		rows := make([]ui.Node, 0, len(props.Kept.Higher))
		for _, habit := range props.Kept.Higher {
			rows = append(rows, ui.CreateElement(healthCreepRow, healthCreepRowProps{
				Name:   habit.Name,
				Detail: uistate.T("healthx.creepDetail", fmtMoney(habit.Recent), fmtMoney(habit.Usual)),
				OnOpen: func() { openCategory(habit.CategoryID) },
			}))
		}
		creep = Fragment(withNodes(nil, rows)...)
	}
	return hltTile("hlt-leaks", "1 / span 4", hltSection("sec-health-leaks", uistate.T("healthx.leaksTitle"),
		debtOwnerLink("/recurring", uistate.T("healthx.manageRecurring")), Fragment(
			Div(css.Class("hlt-leak-block"),
				Span(css.Class("hlt-detail-label"), uistate.T("healthx.recurringSubtitle")),
				load,
			),
			Div(css.Class("hlt-leak-block", tw.Mt3),
				Span(css.Class("hlt-detail-label"), uistate.T("healthx.creepSubtitle")),
				P(css.Class("muted"), uistate.T("healthx.creepHint")),
				creep,
			),
		)))
}

// healthCreepRowProps drives one spending-creep row; its own component so the
// per-row drill hook sits at a stable position (rows render in a loop).
type healthCreepRowProps struct {
	Name, Detail string
	OnOpen       func()
}

// healthCreepRow renders a creep finding as a button that drills to the category's
// contributing transactions — turning the insight into an action (review finding #4).
func healthCreepRow(p healthCreepRowProps) ui.Node {
	open := ui.UseEvent(Prevent(func() { p.OnOpen() }))
	return Button(css.Class("hlt-creep-row", tw.WFull, tw.TextLeft, tw.HoverBgHover), Type("button"),
		Attr("data-testid", "health-creep-row"),
		Attr("aria-label", uistate.T("healthx.creepAria", p.Name)), OnClick(open),
		Span(css.Class("hlt-creep-name", tw.Fold(tw.FontMedium)), p.Name),
		Span(css.Class("t-caption", tw.TextDim), p.Detail),
		uiw.Icon(icon.ChevronRight, css.Class("hlt-creep-chev", tw.ShrinkO, tw.W4, tw.H4, tw.TextFaint)),
	)
}

// withNodes appends a []ui.Node onto a head []any so it can be spread into an
// element constructor (which takes ...any, not ...ui.Node).
func withNodes(head []any, nodes []ui.Node) []any {
	for _, n := range nodes {
		head = append(head, n)
	}
	return head
}
