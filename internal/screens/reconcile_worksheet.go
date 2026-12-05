// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/worksheet"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// reconcileWorksheet shows the period as the arithmetic it is (C690):
//
//	opening + money in − money out + transfers + checkpoints = closing
//
// The reconcile dialog already states a difference. What it could not say is
// WHICH term the difference is in — and "you are $8,441.80 out" is not a lead,
// it is a dead end. Every figure here exists elsewhere in the app; the worksheet
// is the only place they appear on one line, next to the total they are supposed
// to make.
//
// The period runs from the last reconciliation to the statement date being
// entered, because that is the span this statement is actually responsible for.
// Before the first reconciliation it runs from the beginning of the account.
func reconcileWorksheet(app *appstate.App, a domain.Account, statementDate string, statedMinor int64, hasStatement bool, clearedStatedMinor int64, unclearedCount int) ui.Node {
	if app == nil {
		return Fragment()
	}
	end, err := parseWorksheetDate(statementDate)
	if err {
		// No usable statement date yet — the period has no end, so there is no
		// arithmetic to show. Silence beats a worksheet of zeroes.
		return Fragment()
	}
	start := time.Time{}
	if through, ok := reconcile.Through(a.Reconciliations); ok {
		start = through.AddDate(0, 0, 1) // the day after the last statement closed
	}

	r := worksheet.Build([]domain.Account{a}, app.Transactions(), start, end)
	if len(r.Lines) == 0 {
		return Fragment()
	}
	l := r.Lines[0]
	dec := currency.Decimals(a.Currency)
	amt := func(v int64) string { return money.FormatMinor(v, dec) }
	summary := reconcile.SummarizeStatementMatch(statedMinor, clearedStatedMinor, l.Computed, unclearedCount)

	facts := []uiw.KeyValueFact{
		{Label: uistate.T("worksheet.opening"), Value: Fragment(amt(l.Opening))},
		{Label: uistate.T("worksheet.moneyIn"), Value: Fragment(amt(l.In))},
		{Label: uistate.T("worksheet.moneyOut"), Value: Fragment(amt(-l.Out))},
	}
	// Terms that are zero are left out. A worksheet listing every term the app
	// knows about, most of them empty, buries the two that matter.
	if l.Transfers != 0 {
		facts = append(facts, uiw.KeyValueFact{Label: uistate.T("worksheet.transfers"), Value: Fragment(amt(l.Transfers))})
	}
	if l.Checkpoints != 0 {
		facts = append(facts, uiw.KeyValueFact{Label: uistate.T("worksheet.checkpoints"), Value: Fragment(amt(l.Checkpoints))})
	}
	facts = append(facts, uiw.KeyValueFact{Label: "Working balance (includes outstanding)", Value: Fragment(amt(summary.WorkingMinor))})
	if summary.UnclearedCount > 0 {
		facts = append(facts, uiw.KeyValueFact{
			Label: fmt.Sprintf("Outstanding (%d uncleared)", summary.UnclearedCount),
			Value: Fragment(amt(summary.UnclearedMinor)),
		})
	}
	facts = append(facts, uiw.KeyValueFact{Label: "Cleared balance", Value: Fragment(amt(summary.ClearedMinor)), Tone: "acct-ws-total"})

	// Only compare the bank statement against the cleared balance; outstanding
	// items are expected to clear on a later statement and are never "missing".
	var residual ui.Node = Fragment()
	if hasStatement {
		if summary.Reconciled {
			msg := "Cleared balance matches your statement."
			if summary.UnclearedCount > 0 {
				msg = fmt.Sprintf("Cleared balance matches your statement. %d outstanding item(s) remain uncleared for future statements.", summary.UnclearedCount)
			}
			residual = P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "worksheet-residual"), msg)
		} else if summary.ClearedGapMinor != 0 {
			key := "worksheet.residualHigher"
			gap := summary.ClearedGapMinor
			if gap < 0 {
				key, gap = "worksheet.residualLower", -gap
			}
			residual = P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "worksheet-residual"),
				uistate.T(key, amt(gap)))
		}
	}

	return uiw.Card(uiw.CardProps{
		TestID:     "reconcile-worksheet",
		ClassParts: []any{tw.P3, tw.FlexCol, tw.Gap1},
		Header:     P(css.Class("t-caption"), uistate.T("worksheet.heading")),
		Body:       Fragment(uiw.KeyValue(uiw.KeyValueProps{Facts: facts}), residual),
	})
}

// parseWorksheetDate turns the dialog's statement-date field into the period's
// exclusive end. It returns bad=true rather than an error because the only
// caller's response to any failure is the same: show nothing.
func parseWorksheetDate(s string) (end time.Time, bad bool) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, true
	}
	// The statement's closing DAY is included in the period it closes.
	return t.AddDate(0, 0, 1), false
}
