// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/backendauth"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

type serverAIKeyProps struct {
	OnKeyChanged func()
}

func serverAIKeySettings(props serverAIKeyProps) uic.Node {
	atom := uistate.UsePrefs()
	notice := uistate.UseNotice()
	keyDraft := uic.UseState("")
	result := uic.UseState("")
	busy := uic.UseState(false)
	onError := func(msg string) { busy.Set(false); result.Set(""); notice.Set(notice.Get().With(msg, true)) }
	upload := func() {
		if busy.Get() || strings.TrimSpace(keyDraft.Get()) == "" {
			return
		}
		busy.Set(true)
		p := atom.Get()
		uploadOpenAIKeyToBackend(p.ServerURL, effectiveServerToken(p), keyDraft.Get(), func() {
			keyDraft.Set("")
			result.Set(uistate.T("settings.serverKeyStored"))
			busy.Set(false)
			if props.OnKeyChanged != nil {
				props.OnKeyChanged()
			}
		}, onError)
	}
	remove := func() {
		if busy.Get() {
			return
		}
		busy.Set(true)
		p := atom.Get()
		removeOpenAIKeyFromBackend(p.ServerURL, effectiveServerToken(p), func() {
			keyDraft.Set("")
			result.Set(uistate.T("settings.serverKeyRemoved"))
			busy.Set(false)
			if props.OnKeyChanged != nil {
				props.OnKeyChanged()
			}
		}, onError)
	}
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
		uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutInfo, Body: Span(uistate.T("cloud1.aiHint"))}),
		uiw.TextInput(uiw.TextFieldProps{Class: "set-input", Value: keyDraft.Get(), OnInput: func(v string) { keyDraft.Set(v); result.Set("") },
			AriaLabel: uistate.T("settings.aiServerKeyPlaceholder"), Placeholder: uistate.T("settings.aiServerKeyPlaceholder"),
			Extra: []any{Type("password"), Attr("autocomplete", "off"), Attr("data-testid", "settings-ai-server-key")}}),
		Div(css.Class(tw.Flex, tw.FlexWrap, tw.ItemsCenter, tw.Gap2),
			uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("settings.uploadKey"), TestID: "settings-ai-server-save", OnClick: upload, Disabled: busy.Get() || strings.TrimSpace(keyDraft.Get()) == "", Kind: cloudActionPrimary}),
			uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("settings.removeKey"), TestID: "settings-ai-server-remove", OnClick: remove, Disabled: busy.Get()}),
		),
		If(result.Get() != "", P(css.Class(tw.FontMD, tw.TextDim), Attr("role", "status"), result.Get())),
	)
}

type cloudBillingProps struct {
	View backendauth.BillingView
	// Server is what the server offers, with its ways to pay.
	Server backendauth.Discovery
	// SignedIn reports whether an account session is active for billing calls.
	SignedIn bool
	// Status is the raw /v1/billing/status value ("none", "trialing", "active", "past_due", "canceled", ...).
	Status string
	// Active reports whether the subscription still grants Cloud access.
	Active bool
	// TrialUsed reports whether the account has already used its free trial.
	TrialUsed bool
	// OnSignIn moves a signed-out visitor into sign-in before checkout.
	OnSignIn func()
}

func cloudBillingView(p cloudBillingProps) uic.Node {
	atom := uistate.UsePrefs()
	notice := uistate.UseNotice()
	interval := uic.UseState("annual")
	provider := uic.UseState("stripe")
	onError := func(msg string) { notice.Set(notice.Get().With(msg, true)) }
	payWith := p.Server.PayWith(provider.Get())
	checkout := func() {
		pr := atom.Get()
		startBillingCheckout(pr.ServerURL, effectiveServerToken(pr), interval.Get(), payWith, p.Server.Offer, onError)
	}
	portal := func() { pr := atom.Get(); openBillingPortal(pr.ServerURL, effectiveServerToken(pr), onError) }
	status := strings.ToLower(strings.TrimSpace(p.Status))
	canOffer := p.View.Offer && !(status == "canceled" && p.Active)
	hasOffer := canOffer && p.Server.Offer != nil && p.Server.Offer.Valid()
	closed := p.View.Closed || (canOffer && !hasOffer)
	var price, trialNote string
	if hasOffer {
		offer := p.Server.Offer.Normalize()
		if interval.Get() == "monthly" {
			price = uistate.T("plans.priceMonthly", offer.MonthPrice())
		} else {
			price = uistate.T("plans.priceAnnual", offer.YearPrice())
		}
		if !p.TrialUsed && offer.TrialDays > 0 {
			trialNote = uistate.T("settings.cloudTrialNoteDays", offer.TrialDays)
		}
	}
	ended := status == "canceled" || status == "revoked"
	subLabel := uistate.T("settings.cloudSubscribe")
	if ended {
		subLabel = uistate.T("settings.cloudResubscribe")
	}
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
		H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("settings.cloudPlanTitle")),
		If(p.View.Manage, uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("settings.manageSub"), TestID: "manage-subscription", OnClick: portal})),
		If(closed, P(css.Class(tw.FontMD), Attr("data-testid", "cloud-not-open"), uistate.T("cloud.notOpen"))),
		If(hasOffer, Fragment(
			P(css.Class(tw.FontMD), price),
			If(trialNote != "", P(css.Class(tw.FontMD, tw.TextDim), trialNote)),
			uiw.Segmented(uiw.SegmentedProps{Label: uistate.T("settings.cloudPlanBilling"), Selected: interval.Get(), OnSelect: interval.Set,
				Options: []uiw.SegOption{{Value: "annual", Label: uistate.T("settings.cloudPlanAnnual")}, {Value: "monthly", Label: uistate.T("settings.cloudPlanMonthly")}}}),
			If(p.SignedIn && len(p.Server.PaymentProviders) > 1, WithKey(uic.CreateElement(cloudPayPicker, cloudPayPickerProps{Selected: payWith, Providers: p.Server.PaymentProviders, OnSelect: provider.Set}),
				"pay-with-"+strings.Join(p.Server.PaymentProviders, "-"))),
			If(p.SignedIn, uic.CreateElement(cloudAction, cloudActionProps{Label: subLabel, TestID: "cloud-subscribe", OnClick: checkout})),
			If(!p.SignedIn, uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("settings.cloudSignInToSubscribe"), TestID: "cloud-signin-to-subscribe", OnClick: p.OnSignIn, Disabled: p.OnSignIn == nil})),
		)),
	)
}

type cloudPayPickerProps struct {
	Selected  string
	Providers []string
	OnSelect  func(string)
}

func cloudPayPicker(p cloudPayPickerProps) uic.Node {
	names := map[string]string{"stripe": uistate.T("settings.cloudPayStripe"), "paypal": uistate.T("settings.cloudPayPayPal")}
	var options []uiw.SegOption
	for _, name := range p.Providers {
		label := names[name]
		if label == "" {
			label = name
		}
		options = append(options, uiw.SegOption{Value: name, Label: label})
	}
	return uiw.Segmented(uiw.SegmentedProps{Label: uistate.T("settings.cloudPayWith"), Selected: p.Selected, OnSelect: p.OnSelect, Options: options})
}

type cloudConflictEntryProps struct{ OnReview func() }

func cloudConflictEntry(p cloudConflictEntryProps) uic.Node {
	return uiw.Callout(uiw.CalloutProps{
		Tone:   uiw.CalloutDanger,
		Title:  uistate.T("cloud1.copiesTitle"),
		Body:   Span(uistate.T("cloud1.conflictHint")),
		Action: uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("cloud1.review"), TestID: "cloud-conflicts-entry", OnClick: p.OnReview}),
		TestID: "sync-conflict-restore",
	})
}
