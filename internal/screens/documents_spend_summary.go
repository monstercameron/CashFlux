// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"

	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// spendSummaryCardProps carries the data the SpendSummaryCard needs.
type spendSummaryCardProps struct {
	Rows         []extract.Row
	Accounts     []domain.Account
	ImportAcctID string
	BaseCurrency string
}

// SpendSummaryCard renders the monthly-spend preview for the rows awaiting
// import: out vs in vs net per month, so the user can see what a statement
// says they spent before committing any rows.
// Returns nil when there are no rows.
func SpendSummaryCard(props spendSummaryCardProps) ui.Node {
	rows := props.Rows

	cur := importdraft.ReviewCurrency(props.Accounts, props.ImportAcctID, props.BaseCurrency)

	summary := ui.UseMemo(func() importdraft.SpendSummary { return importdraft.MonthlySpend(rows, cur, uistate.Units()) }, rows, len(rows), cur)
	months := summary.Months
	if len(rows) == 0 || summary.Err != nil {
		return nil
	}
	sumRows := make([]ui.Node, 0, len(months))
	for _, m := range months {
		label := m.Month
		if label == "" {
			label = uistate.T("documents.summaryUndated")
		}
		sumRows = append(sumRows, Div(css.Class("row"),
			Span(css.Class("row-desc"), label),
			Span(css.Class("muted"), importCount(m.Count, "row", "rows")),
			Span(css.Class("amount fig"), uistate.T("documents.summaryOutIn",
				fmtMoney(money.New(m.Out, cur)),
				fmtMoney(money.New(m.In, cur)),
				fmtMoney(money.New(m.Net(), cur)),
			)),
		))
	}

	return uiw.EntityListSection(uiw.EntityListSectionProps{
		Title: uistate.T("documents.summaryTitle"),
		Body: Fragment(
			P(css.Class("muted"), uistate.T("documents.summaryDesc")),
			Div(css.Class("rows"), sumRows),
		),
	})
}
