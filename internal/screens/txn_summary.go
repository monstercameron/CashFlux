// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnview"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// txnSummaryHead renders the glanceable Transactions Status Hero backed by
// txnview.BuildHeroSummary: left semantic accent rail, eyebrow + tone pill,
// right-aligned Review/Add actions, headline net figure, interactive KPI strip,
// and category spending mix bar.
func txnSummaryHead(props txnToolbarRenderProps) ui.Node {
	return ui.CreateElement(txnSummaryHeadComp, props)
}

func txnSummaryHeadComp(props txnToolbarRenderProps) ui.Node {
	phoneExpanded := ui.UseState(false)
	togglePhone := ui.UseEvent(Prevent(func() { phoneExpanded.Set(!phoneExpanded.Get()) }))

	hero := txnview.BuildHeroSummary(props.Derived.View, props.Summary.review)
	net := money.New(hero.Net, props.Base)
	q := strings.TrimSpace(props.Filter.Text)
	heroTone := string(hero.Tone)
	pillText, pillTone := txnHeroPill(hero.Tone)
	sentence := uistate.T("txnsum.sentence", txnCountPeriod(props.Filter))
	if q != "" {
		// In a text/merchant search, do not frame matching purchases as a
		// household-wide cash-flow warning (#233).
		heroTone = string(txnview.HeroToneNeutral)
		pillText, pillTone = "Search results", ""
		matchWord := "matches"
		if hero.Count == 1 {
			matchWord = "match"
		}
		sentence = fmt.Sprintf("%d %s for %q · %s", hero.Count, matchWord, q, txnCountPeriod(props.Filter))
	}
	heroCls := "txn-hero txn-hero-" + heroTone + " txn-summary-frame"
	if !phoneExpanded.Get() {
		heroCls += " is-phone-compact"
	}
	phoneToggleLabel := "Details"
	if phoneExpanded.Get() {
		phoneToggleLabel = "Hide details"
	}
	return Section(ClassStr(heroCls),
		Attr("data-testid", "txn-hero"),
		Div(css.Class("txn-hero-top"),
			Div(css.Class("txn-hero-top-left"),
				Span(css.Class("txn-hero-eyebrow"), uistate.T("txnRedesign.eyebrow")),
				Span(css.Class("txn-hero-pill", pillTone), Attr("data-testid", "txn-hero-pill"), pillText),
			),
			Div(css.Class("txn-hero-actions"),
				Button(css.Class("btn btn-sm txn-hero-phone-toggle"), Type("button"),
					Attr("data-testid", "txn-hero-phone-toggle"),
					Attr("aria-expanded", ariaBool(phoneExpanded.Get())),
					OnClick(togglePhone), phoneToggleLabel),
				txnTopActions(props),
			),
		),
		uiw.PageHeadline(uiw.PageHeadlineProps{
			TestID:   "txn-summary",
			Figure:   uiw.PageHeadlineFigure(uiw.PageHeadlineFigureProps{Text: fmtMoney(net), TestID: "txn-summary-net"}),
			Sentence: Span(sentence),
			Footer:   txnToolbarFoot(ui.CreateElement(txnToolbarCount, props)),
		}),
	)
}

func txnHeroPill(tone txnview.HeroTone) (string, string) {
	switch tone {
	case txnview.HeroTonePositive:
		return uistate.T("txnRedesign.pillPositive"), "is-positive"
	case txnview.HeroToneNegative:
		return uistate.T("txnRedesign.pillNegative"), "is-negative"
	case txnview.HeroToneAttention:
		return uistate.T("txnRedesign.pillAttention"), "is-attention"
	default:
		return uistate.T("txnRedesign.pillNeutral"), ""
	}
}
