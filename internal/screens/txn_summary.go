// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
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
	hero := txnview.BuildHeroSummary(props.Derived.View, props.Summary.review)
	net := money.New(hero.Net, props.Base)
	pillText, pillTone := txnHeroPill(hero.Tone)
	return Section(css.Class("txn-hero", "txn-hero-"+string(hero.Tone), "txn-summary-frame"),
		Attr("data-testid", "txn-hero"),
		Div(css.Class("txn-hero-top"),
			Div(css.Class("txn-hero-top-left"),
				Span(css.Class("txn-hero-eyebrow"), uistate.T("txnRedesign.eyebrow")),
				Span(css.Class("txn-hero-pill", pillTone), Attr("data-testid", "txn-hero-pill"), pillText),
			),
			Div(css.Class("txn-hero-actions"), txnTopActions(props)),
		),
		uiw.PageHeadline(uiw.PageHeadlineProps{
			TestID:   "txn-summary",
			Figure:   uiw.PageHeadlineFigure(uiw.PageHeadlineFigureProps{Text: fmtMoney(net), TestID: "txn-summary-net"}),
			Sentence: Span(uistate.T("txnsum.sentence", txnCountPeriod(props.Filter))),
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
