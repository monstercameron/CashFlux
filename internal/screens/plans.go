// SPDX-License-Identifier: MIT

//go:build js && wasm

// Plans is the canonical pricing/comparison surface (R31-plans). It shows the
// Free (local, always) vs Cloud (optional, paid) tiers in plain language, no dark
// patterns, and an easy path back to free. It replaces the one-shot UpgradeSheet as
// the durable discover-pricing destination. Cloud has a price, a trial and a way to
// subscribe only when the connected server says that checkout is possible.
package screens

import (
	"github.com/monstercameron/CashFlux/internal/backendauth"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// CloudBilling says what may be shown about Cloud. It uses hooks, so call it once,
// first. The app package sets it at boot, because it holds the connection to the
// server; without it there is no server.
var CloudBilling = func() backendauth.BillingView { return backendauth.BillingView{Closed: true} }

// Plans renders a Free vs Cloud comparison surface with honest pricing.
// It is the permanent, re-discoverable entry point for the upgrade decision
// (R31-reengage). No dark patterns: both prices shown, easy navigation away.
func Plans() ui.Node {
	billing := CloudBilling()
	hasOffer := billing.Offer && billing.Terms.Valid()
	current := uistate.T("plans.currentPlan")
	// Neither a price nor a promise about one, until the server sends a valid offer.
	price := P(css.Class(tw.FontMD, tw.FontSemibold, tw.My2), Attr("data-testid", "cloud-not-open"), uistate.T("cloud.notOpen"))
	switch {
	case billing.Subscribed:
		current = uistate.T("plans.currentCloud")
		price = Fragment()
	case hasOffer:
		offer := billing.Terms.Normalize()
		annual := uistate.T("plans.priceAnnual", offer.YearPrice())
		monthly := uistate.T("plans.priceMonthly", offer.MonthPrice())
		price = planPrice(annual, uistate.T("plans.orMonthly", monthly))
	}
	return Div(css.Class("plans-page", tw.Flex, tw.FlexCol, tw.Gap4, tw.MxAuto, tw.Py2),
		Attr("aria-label", uistate.T("plans.pageTitle")),

		// Current-plan chip (R31-chip): surfaces free/local status prominently.
		Div(css.Class("plan-chip", tw.InlineFlex, tw.ItemsCenter, tw.Gap1, tw.Px3, tw.Py1, tw.RoundedFull, tw.FontSM, tw.FontMedium),
			Span(css.Class("plan-chip-dot")),
			current,
		),

		// Two-column (or stacked) comparison cards.
		Div(css.Class("plans-grid"),

			// ── Free card ──────────────────────────────────────────────
			planCard(
				uistate.T("plans.freeTitle"),
				uistate.T("plans.freeTagline"),
				planPrice(uistate.T("plans.freePrice"), ""),
				[]string{
					uistate.T("plans.freeFeature1"),
					uistate.T("plans.freeFeature2"),
					uistate.T("plans.freeFeature3"),
					uistate.T("plans.freeFeature4"),
				},
				Fragment(),
				false,
			),

			// ── Cloud card ─────────────────────────────────────────────
			planCard(
				uistate.T("plans.cloudTitle"),
				uistate.T("plans.cloudTagline"),
				price,
				[]string{
					uistate.T("plans.cloudFeature1"),
					uistate.T("plans.cloudFeature2"),
				},
				ui.CreateElement(cloudPlanAction, billing),
				true,
			),
		),

		// Trust / cancellation note — a promise about a subscription, so it comes with one.
		If(hasOffer, P(css.Class("plans-trust", tw.FontXS, tw.TextFaint, tw.TextCenter, tw.Mx3),
			uistate.T("plans.cloudTrust"),
		)),

		// Self-host note.
		P(css.Class("plans-selfhost", tw.FontXS, tw.TextFaint, tw.TextCenter, tw.Mx3),
			uistate.T("plans.orSelfHost"),
		),
	)
}

// cloudPlanAction is the way to a subscription, or to the one somebody has. It opens
// Settings: the Cloud tab holds Stripe Checkout, same as UpgradeSheet. Settings is a
// modal, not a route — a /settings href silently landed on the dashboard.
func cloudPlanAction(billing backendauth.BillingView) ui.Node {
	openCloud := ui.UseEvent(func() { uistate.OpenGlobalSettingsAt("cloud") })
	button := func(id, label string) ui.Node {
		return Button(Type("button"), css.Class("btn btn-primary", tw.WFull, tw.TextCenter), Attr("data-testid", id), OnClick(openCloud), label)
	}
	hasOffer := billing.Offer && billing.Terms.Valid()
	actionLabel := uistate.T("settings.cloudSubscribe")
	trialNote := ""
	if hasOffer && billing.Terms.TrialDays > 0 {
		actionLabel = uistate.T("plans.startTrial")
		trialNote = uistate.T("plans.cloudTrialDays", billing.Terms.TrialDays)
	}
	return Fragment(
		If(billing.Subscribed, button("plans-manage", uistate.T("plans.manageSub"))),
		If(hasOffer, Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
			button("plans-start-trial", actionLabel),
			If(trialNote != "", P(css.Class(tw.FontXS, tw.TextDim, tw.TextCenter), trialNote)),
		)),
	)
}

// planPrice is the price of a tier, with the other way to pay below it.
func planPrice(primary, secondary string) ui.Node {
	return Div(css.Class("plan-price", tw.FontSemibold, tw.FontXL), primary,
		If(secondary != "", Span(css.Class(tw.FontXS, tw.TextDim, tw.Block), secondary)))
}

// planCard renders one pricing tier card.
func planCard(title, tagline string, price ui.Node, features []string, cta ui.Node, highlighted bool) ui.Node {
	cardClass := "plan-card"
	if highlighted {
		cardClass = "plan-card plan-card--cloud"
	}
	featureNodes := []any{css.Class("plan-features", tw.Flex, tw.FlexCol, tw.Gap1, tw.My2)}
	for _, f := range features {
		featureNodes = append(featureNodes,
			Div(css.Class("plan-feature-row", tw.Flex, tw.ItemsCenter, tw.Gap2),
				Span(css.Class("plan-check"), "✓"),
				Span(css.Class(tw.FontSM), f),
			),
		)
	}
	return Div(css.Class(cardClass),
		Attr("role", "region"),
		Attr("aria-label", title),
		P(css.Class("plan-title", tw.FontSemibold, tw.TextLg), title),
		P(css.Class("plan-tagline", tw.FontSM, tw.TextDim, tw.Mt1), tagline),
		price,
		Div(featureNodes...),
		cta,
	)
}
