// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"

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

var pendingStatementMeta importdraft.StatementMeta

func useStatementReviewDocID() state.Atom[string] {
	return state.UseAtom("cf.txn.statementReviewDocID", "")
}

func useStatementReviewReturnDocID() state.Atom[string] {
	return state.UseAtom("cf.txn.statementReviewReturnDocID", "")
}

var setLastImportedDocIDFn func(string)

func useLastImportedDocID() state.Atom[string] {
	a := state.UseAtom("cf.import.lastDocID", "")
	setLastImportedDocIDFn = a.Set
	return a
}

// StatementReviewSheet renders the resumable per-statement review sheet on
// Transactions (#117, #171, #172, #173), tracking row decisions separately from
// balance reconciliation, stepping aside cleanly while child editors/modals are
// open, and returning automatically with updated progress when they close.
func StatementReviewSheet(_ struct{}) ui.Node {
	docIDAtom := useStatementReviewDocID()
	returnDocIDAtom := useStatementReviewReturnDocID()
	editTxnAtom := uistate.UseTxnEdit()
	transferReviewAtom := uistate.UseTransferReviewOpen()
	duplicatesAtom := uistate.UseDuplicatesModalOpen()
	dupScopeDocAtom := uistate.UseDuplicatesScopeDocID()
	_ = uistate.UseDataRevision().Get()

	docID := docIDAtom.Get()
	retID := returnDocIDAtom.Get()
	childOpen := editTxnAtom.Get() != "" || transferReviewAtom.Get() || duplicatesAtom.Get()

	// Automatically reopen the statement sheet when a child editor or review
	// modal launched from it finishes (#172).
	if docID == "" && retID != "" && !childOpen {
		returnDocIDAtom.Set("")
		docIDAtom.Set(retID)
		docID = retID
	}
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
	meta := uistate.LoadStatementMeta(doc.ID)
	rev := importdraft.BuildStatementReviewWithMeta(doc, acct, app.Transactions(), meta)
	closeSheet := func() {
		returnDocIDAtom.Set("")
		docIDAtom.Set("")
	}
	openNext := func() {
		if rev.NextUnresolvedID != "" {
			returnDocIDAtom.Set(docID)
			docIDAtom.Set("")
			editTxnAtom.Set(rev.NextUnresolvedID)
		}
	}
	openTransfers := func() {
		returnDocIDAtom.Set(docID)
		docIDAtom.Set("")
		transferReviewAtom.Set(true)
	}
	openDuplicates := func() {
		returnDocIDAtom.Set(docID)
		docIDAtom.Set("")
		dupScopeDocAtom.Set(doc.ID)
		duplicatesAtom.Set(true)
	}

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
		if !rev.ClosingAsOf.IsZero() {
			closingStr = fmt.Sprintf("%s (as of %s)", closingStr, dateutil.FormatDate(rev.ClosingAsOf))
		}
	}
	ledgerStr := unavail
	if rev.HasLedgerClosing {
		ledgerStr = fmtMoney(money.New(rev.LedgerClosingMinor, rev.Currency))
	}
	diffStr := unavail
	if rev.HasDifference {
		diffStr = fmtMoney(money.New(rev.DifferenceMinor, rev.Currency))
	}

	hasExplicitWindow := !rev.StatementStart.IsZero() && !rev.StatementEnd.IsZero()
	return uiw.Overlay(uiw.OverlayProps{
		Open:    true,
		Kind:    uiw.OverlaySheet,
		Title:   uistate.T("importux.stmtReviewTitle"),
		TestID:  "statement-review-sheet",
		OnClose: closeSheet,
		Body: Div(css.Class(tw.FlexCol, tw.Gap4),
			If(hasExplicitWindow, P(css.Class(tw.FontSM, tw.TextDim), Attr("data-testid", "statement-review-window"),
				fmt.Sprintf("Statement period: %s – %s", dateutil.FormatDate(rev.StatementStart), dateutil.FormatDate(rev.StatementEnd)))),
			If(!rev.FirstDate.IsZero(), P(css.Class(tw.FontSM, tw.TextDim), Attr("data-testid", "statement-review-txn-range"),
				fmt.Sprintf("Imported transactions: %s – %s", dateutil.FormatDate(rev.FirstDate), dateutil.FormatDate(rev.LastDate)))),
			P(css.Class(tw.FontMD, tw.FontMedium), Attr("data-testid", "statement-review-progress"), progressText),
			uiw.KeyValue(uiw.KeyValueProps{
				Facts: []uiw.KeyValueFact{
					{Label: uistate.T("importux.stmtReviewOpening"), Value: Span(openingStr)},
					{Label: uistate.T("importux.stmtReviewClosing"), Value: Span(Attr("data-testid", "statement-review-closing"), closingStr)},
					{Label: uistate.T("importux.stmtReviewLedger"), Value: Span(Attr("data-testid", "statement-review-ledger"), ledgerStr)},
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
