// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

const upgradeSheetAtomID = "cloud:upgrade-sheet"

var (
	capturedUpgrade     state.Atom[bool]
	upgradeSheetCapture bool
)

// ShowUpgradeSheet opens the contextual Cloud upgrade sheet from anywhere (e.g. a
// Cloud-only action a free user just tapped). No-op until the sheet has rendered
// once. Non-blocking: it never gates the local action that triggered it (§7.11).
func ShowUpgradeSheet() {
	if upgradeSheetCapture {
		capturedUpgrade.Set(true)
	}
}

// UpgradeSheet is a calm, non-blocking bottom sheet that pitches CashFlux Cloud
// (sync + backup + AI) when a free user reaches a Cloud-only action: benefits +
// annual-first price + "Start free trial" (opens Cloud settings → Stripe Checkout)
// + "Maybe later". It never blocks local features. Own component so the open-atom
// + button hooks stay at a stable render position.
func UpgradeSheet() uic.Node {
	open := state.UseAtom(upgradeSheetAtomID, false)
	capturedUpgrade = open
	upgradeSheetCapture = true
	pr := uistate.UsePrefs().Get().Normalize()
	discovery := useCheckout(pr.ServerURL, open.Get() && !pr.BackendDisabled)
	canCheckout := discovery.CanCheckout()
	startLabel := uistate.T("settings.cloudSubscribe")
	if canCheckout && discovery.Offer != nil && discovery.Offer.TrialDays > 0 {
		startLabel = uistate.T("cloud.upgradeStart")
	}

	if !open.Get() {
		return Fragment()
	}

	close := uic.UseEvent(func() { open.Set(false) })
	startTrial := uic.UseEvent(func() {
		open.Set(false)
		uistate.OpenGlobalSettingsAt("cloud") // the Cloud tab hosts the trial → Stripe Checkout flow
	})
	viewPlans := uic.UseEvent(func() { open.Set(false) })

	return Div(css.Class("upsheet-backdrop"), Attr("role", "dialog"), Attr("aria-modal", "false"),
		Attr("aria-label", uistate.T("cloud.upgradeTitle")), OnClick(close),
		Div(css.Class("upsheet"), OnClick(Stop(func() {})),
			P(css.Class("upsheet-title"), uistate.T("cloud.upgradeTitle")),
			Ul(css.Class("upsheet-benefits", tw.FontSM, tw.TextDim),
				Li(uistate.T("cloud.benefitSync")),
			),
			uic.CreateElement(upgradeOffer, upgradeOfferProps{Open: canCheckout, Offer: discovery.Offer}),
			// Name the self-host path too, so onboarding mentions both once (§3.4): the
			// managed Cloud above, or run your own server with the same app — no lock-in.
			P(css.Class("upsheet-selfhost", tw.FontXS, tw.TextFaint), uistate.T("cloud.upgradeSelfHost")),
			Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.Mt2),
				If(canCheckout, Button(css.Class("btn btn-primary"), Type("button"), OnClick(startTrial), startLabel)),
				Button(css.Class("btn"), Type("button"), OnClick(close), uistate.T("cloud.upgradeLater")),
			),
			// R31-reengage: persistent link to the Plans comparison surface so users can
			// always return to pricing details without opening the sheet again (C301).
			A(css.Class("upsheet-plans-link", tw.FontXS, tw.TextDim, tw.Underline),
				Attr("href", uistate.RoutePath("/plans")), OnClick(viewPlans),
				uistate.T("plans.backToPlans"),
			),
		),
	)
}

type upgradeOfferProps struct {
	Open  bool
	Offer *cloudoffer.Offer
}

// upgradeOffer names the price and the trial from the server, or says that nobody can subscribe yet.
func upgradeOffer(p upgradeOfferProps) uic.Node {
	if !p.Open || p.Offer == nil || !p.Offer.Valid() {
		return P(css.Class("upsheet-price", tw.FontSemibold), uistate.T("cloud.notOpen"))
	}
	offer := p.Offer.Normalize()
	price := uistate.T("plans.priceAnnual", offer.YearPrice())
	boundary := uistate.T("cloud.upgradeBoundaryNoTrial", price)
	switch offer.TrialDays {
	case 0:
	case 1:
		boundary = uistate.T("cloud.upgradeBoundaryTrialOne", price)
	default:
		boundary = uistate.T("cloud.upgradeBoundaryTrial", offer.TrialDays, price)
	}
	return Fragment(
		P(css.Class("upsheet-price", tw.FontSemibold), price),
		P(css.Class("upsheet-boundary", tw.FontXS, tw.TextDim), boundary),
		P(css.Class("upsheet-trust", tw.FontXS, tw.TextFaint), uistate.T("cloud.upgradeTrust")),
	)
}
