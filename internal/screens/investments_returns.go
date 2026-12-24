// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// yearDays is the shortest window with returns per year.
const yearDays = 365

// ─── FP-T1c: the return, said in words, under the balance chart ──────────────
//
// The chart above plots a BALANCE, and a balance rises for two opposite reasons
// — the market went up, or you paid more in. So it cannot answer "how is this
// doing".
//
// Both returns are shown, and showing one would be worse than showing neither.
// One answers "how did the investments do", the other "how did I do". Only the
// first tells someone their portfolio did well when their experience did not,
// and only the second tells them their fund is bad when their timing was.
//
// This is a plain render helper, not a component: it registers no hooks, so it
// can be called from inside the growth widget without adding a hook position.

// investReturnsReading renders the returns over the window of the chart. A window of less than a year has
// returns over its days, because a yearly rate from a month multiplies the noise as much as the return.
func investReturnsReading(r *investments.Result) ui.Node {
	if r == nil || r.Return == nil && r.Yours == nil {
		return P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "invest-return-none"), uistate.T("invret.none"))
	}
	line := func(id, yearly, period string, tenths *int64) ui.Node {
		if tenths == nil {
			return Fragment()
		}
		text := uistate.T(period, float64(*tenths)/10, r.Days)
		if r.Yearly {
			text = uistate.T(yearly, float64(*tenths)/10)
		}
		return P(css.Class("inv-return-line"), Attr("data-testid", id), text)
	}
	basis := uistate.T("invret.noYearlyRate", yearDays)
	if r.Yearly {
		basis = uistate.T("invret.overDays", r.Days)
	}
	return Div(css.Class("inv-returns"), Attr("data-testid", "invest-returns"),
		P(css.Class("t-caption", tw.TextDim), uistate.T("invret.why")),
		line("invest-return-twr", "invret.twr", "invret.period", r.Return),
		line("invest-return-irr", "invret.irr", "invret.periodYours", r.Yours),
		// Provenance, because a return with no stated basis is a number the reader
		// has no way to check or to distrust.
		P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "invest-return-basis"), basis),
	)
}
