// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/kernel"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetrender"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// forecastWidget shows the cash that is free to use after 30, 60 and 90 days, if planned payments
// happen. A figure is red when it is lower than today's.
func forecastWidget(c widgetrender.RenderCtx) ui.Node {
	facts := c.Page.Tiles.Forecast
	if facts == nil {
		return Fragment()
	}
	body := P(css.Class("empty t-body", tw.TextDim), uistate.T("dashboard.forecastEmpty"))
	if facts.Accounts > 0 {
		stat := func(testID, labelKey string, total kernel.Total) ui.Node {
			tone := "text-up"
			if total.Amount.Amount < facts.Today.Amount.Amount {
				tone = "text-down"
			}
			return Div(css.Class("dash-forecast-stat"),
				Span(css.Class("t-caption", tw.TextDim), uistate.T(labelKey)),
				Span(ClassStr("fig "+tw.Fold(tw.FontDisplay, tw.LeadingTight)+" "+tw.ColorClass(tone)),
					Attr("data-testid", testID), fmtMoney(total.Amount)),
			)
		}
		body = Div(
			Div(css.Class("dash-forecast-row"),
				stat("forecast-30", "dashboard.forecast30", facts.In30),
				stat("forecast-60", "dashboard.forecast60", facts.In60),
				stat("forecast-90", "dashboard.forecast90", facts.In90),
			),
			P(css.Class("t-caption", tw.TextDim, tw.Pt15),
				uistate.T("dashboard.forecastSub", fmtMoney(facts.Today.Amount))),
		)
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: "forecast", Title: uistate.T("dashboard.forecast"), Draggable: !c.Preview, Resizable: !c.Preview,
		Preview: c.Preview, GridColumn: "1 / span 2",
		Body: Div(Attr("data-testid", "dash-forecast"), body, withoutRateNote(facts.Today.Missing)),
	})
}
