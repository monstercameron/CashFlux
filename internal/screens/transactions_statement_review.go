// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func useStatementReviewDocID() state.Atom[string] {
	return state.UseAtom("cf.txn.statementReviewDocID", "")
}

var setLastImportedDocIDFn func(string)

func useLastImportedDocID() state.Atom[string] {
	a := state.UseAtom("cf.import.lastDocID", "")
	setLastImportedDocIDFn = a.Set
	return a
}

// StatementReviewSheet renders the resumable per-statement review sheet on
// Transactions (#117), tracking row decisions separately from balance
// reconciliation and reusing the transfer and duplicate review surfaces.
func StatementReviewSheet(_ struct{}) ui.Node {
	docIDAtom := useStatementReviewDocID()
	editTxnAtom := uistate.UseTxnEdit()
	transferReviewAtom := uistate.UseTransferReviewOpen()
	duplicatesAtom := uistate.UseDuplicatesModalOpen()
	_ = uistate.UseDataRevision().Get()
	docID := docIDAtom.Get()
	if docID == "" || appstate.Default == nil {
		return Fragment()
	}
	app := appstate.Default
	var doc domain.Document
	found := false
	for _, d := range app.Documents() {
		if d.ID == docID {
			doc = d
			found = true
			break
		}
	}
	if !found {
		return Fragment()
	}
	acct, _ := domain.AccountByID(app.Accounts(), doc.AccountID)
	rev := importdraft.BuildStatementReview(doc, acct, app.Transactions(), false, 0, false, 0)
	closeSheet := func() { docIDAtom.Set("") }
	openNext := func() {
		if rev.NextUnresolvedID != "" {
			editTxnAtom.Set(rev.NextUnresolvedID)
		}
	}
	openTransfers := func() { transferReviewAtom.Set(true) }
	openDuplicates := func() { duplicatesAtom.Set(true) }

	progressText := uistate.T("importux.stmtReviewProgress", rev.ReviewedRows, rev.TotalRows)
	if rev.AllRowsReviewed {
		progressText = uistate.T("importux.stmtReviewAllDone", rev.ReviewedRows, rev.TotalRows)
	}
	unavail := uistate.T("importux.stmtReviewBalanceUnavail")
	openingStr := unavail
	if rev.HasOpeningBalance {
		openingStr = fmtMoney(money.New(rev.OpeningMinor, rev.Currency))
	}
	closingStr := unavail
	if rev.HasClosingBalance {
		closingStr = fmtMoney(money.New(rev.ClosingMinor, rev.Currency))
	}
	ledgerStr := unavail
	if rev.HasLedgerClosing {
		ledgerStr = fmtMoney(money.New(rev.LedgerClosingMinor, rev.Currency))
	}
	diffStr := unavail
	if rev.HasDifference {
		diffStr = fmtMoney(money.New(rev.DifferenceMinor, rev.Currency))
	}

	return uiw.Overlay(uiw.OverlayProps{
		Open:    true,
		Kind:    uiw.OverlaySheet,
		Title:   uistate.T("importux.stmtReviewTitle"),
		TestID:  "statement-review-sheet",
		OnClose: closeSheet,
		Body: Div(css.Class(tw.FlexCol, tw.Gap4),
			If(!rev.FirstDate.IsZero(), P(css.Class(tw.FontSM, tw.TextDim),
				uistate.T("importux.dateRange", dateutil.FormatDate(rev.FirstDate), dateutil.FormatDate(rev.LastDate)))),
			P(css.Class(tw.FontMD, tw.FontMedium), Attr("data-testid", "statement-review-progress"), progressText),
			uiw.KeyValue(uiw.KeyValueProps{
				Facts: []uiw.KeyValueFact{
					{Label: uistate.T("importux.stmtReviewOpening"), Value: Span(openingStr)},
					{Label: uistate.T("importux.stmtReviewClosing"), Value: Span(closingStr)},
					{Label: uistate.T("importux.stmtReviewLedger"), Value: Span(ledgerStr)},
					{Label: uistate.T("importux.stmtReviewDiff"), Value: Span(Attr("data-testid", "statement-review-diff"), diffStr)},
				},
			}),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2),
				uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("importux.stmtReviewTransfers"), TestID: "statement-review-transfers", OnClick: openTransfers}),
				uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("importux.stmtReviewDuplicates"), TestID: "statement-review-duplicates", OnClick: openDuplicates}),
			),
		),
		Footer: Div(css.Class(tw.Flex, tw.Gap2, tw.JustifyEnd),
			uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("action.close"), TestID: "statement-review-close", OnClick: closeSheet}),
			If(rev.NextUnresolvedID != "", uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("importux.stmtReviewResume"), Kind: uiw.ActionPrimary, TestID: "statement-review-resume", OnClick: openNext})),
		),
	})
}
