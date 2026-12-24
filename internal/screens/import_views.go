// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/CashFlux/internal/importmap"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"

	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func (c *documentsController) progressStep() string {
	step := "source"
	if c.inReview {
		step = "review"
	} else if c.source.Get() != "" {
		step = "read"
	}
	return step
}

func (c *documentsController) renderPanel() ui.Node {
	return Div(css.Class(importStack, importPanelStyle), Attr("data-testid", "import-panel"),
		If(!c.pinnedFooter, importProgress(c.progressStep())),
		Form(css.Class("import-panel-hidden-form"), Attr("id", ImportModalFormID), OnSubmit(c.saveModalImport)),
		ui.CreateElement(importStatus, c),
		If(!c.inReview, ui.CreateElement(importInputStage, c)),
		If(c.inReview, ui.CreateElement(importReviewStage, c)),
	)
}

func importInputStage(c *documentsController) ui.Node {
	isReplace := c.incomingMode.Get() != importdraft.IncomingAppend
	return Fragment(
		If(len(c.rows) > 0, Div(css.Class(importSourceCard, importStack, tw.Mb2), Attr("data-testid", "import-retained-draft-banner"),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.ItemsCenter, tw.JustifyBetween, tw.Gap2),
				Div(
					Strong(uistate.T("importux.retainedDraftTitle", len(c.rows))),
					P(css.Class(importMuted), uistate.T("importux.retainedDraftDesc")),
				),
				Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2),
					Button(css.Class("btn btn-primary btn-sm"), Type("button"), Attr("data-testid", "import-review-btn"), OnClick(c.goReview), uistate.T("importux.resumeDraft")),
					Button(css.Class("btn btn-ghost btn-sm"), Type("button"), Attr("data-testid", "import-discard-draft"), OnClick(c.clearDraft), Disabled(c.busy() || c.aiLoading.Get()), uistate.T("importux.discardDraft")),
				),
			),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2), Attr("role", "group"), Attr("aria-label", uistate.T("importux.retainedDraftTitle", len(c.rows))),
				Button(ClassStr(boolBtnClass("btn btn-sm", isReplace)), Type("button"), Attr("data-testid", "import-mode-replace"), Attr("aria-pressed", boolStr(isReplace)), OnClick(c.onModeReplace), uistate.T("importux.modeReplace")),
				Button(ClassStr(boolBtnClass("btn btn-sm", !isReplace)), Type("button"), Attr("data-testid", "import-mode-append"), Attr("aria-pressed", boolStr(!isReplace)), OnClick(c.onModeAppend), uistate.T("importux.modeAppend")),
			),
		)),
		IfElse(c.source.Get() == "", ui.CreateElement(importTypePicker, importTypePickerProps{OnCSV: c.onPickCSV, OnStatement: c.onPickStmt, OnOrder: c.onPickAmazon, OnPDF: c.onPickPDF, OnReceipt: c.onPickReceipt}), ui.CreateElement(importSourceForm, c)),
		If(c.source.Get() == "", ui.CreateElement(importPickerHistory, c)),
	)
}

func boolBtnClass(base string, active bool) string {
	if active {
		return base + " btn-primary"
	}
	return base + " btn-ghost"
}

func importSourceForm(c *documentsController) ui.Node {
	draftNote := uistate.T("importux.noteReplace", len(c.rows))
	if c.incomingMode.Get() == importdraft.IncomingAppend {
		draftNote = uistate.T("importux.noteAppend", len(c.rows))
	}
	return Div(css.Class(importStack), Attr("data-testid", "import-source-form"),
		Button(css.Class("btn btn-ghost btn-sm import-back-btn"), Type("button"), Attr("data-testid", "import-back-types"), OnClick(c.backToTypes), Disabled(c.busy()), uistate.T("importux.allTypes")),
		Div(css.Class(importSourceCard, importStack), Attr("data-testid", "import-source-card"),
			If(len(c.rows) > 0, P(css.Class(importMuted), Attr("data-testid", "import-draft-note"), draftNote)),
			If(c.source.Get() == "csv", ui.CreateElement(importCSVSource, c)),
			If(c.source.Get() == "stmt", ui.CreateElement(importStatementSource, c)),
			If(c.source.Get() == "amazon", ui.CreateElement(importOrderSource, c)),
			If(c.source.Get() == "pdf", ui.CreateElement(importPDFSource, c)),
			If(c.source.Get() == "receipt", ui.CreateElement(importReceiptSource, c)),
			If(c.source.Get() == "stmt", ui.CreateElement(importStatementOptions, c)),
		),
	)
}

func importCSVSource(c *documentsController) ui.Node {
	return Fragment(
		importFormHeader(false, uiw.Icon(icon.Upload, css.Class(tw.W5, tw.H5)),
			uistate.T("documents.typeCsvTitle"), uistate.T("documents.csvFormDesc")),
		CsvImportCard(csvImportCardProps{
			Accounts:     c.accounts,
			ImportAcctID: c.importAcct.Get(),
			CSVText:      c.csvText.Get(),

			OnChooseFile: c.chooseCsvFile,
			OnAcctChange: c.pickImportAccount,
			OnCsvInput:   c.onCsv,
			OnImportCSV:  c.importCSV,

			Preflight: csvPreflightCardWithSign(c.csvPreflightS.Get(), c.confirmCSV, c.cancelCSVPreflight, c.onFlipCSVSigns),
		}),
	)
}

func importStatementSource(c *documentsController) ui.Node {
	return Fragment(
		importFormHeader(false, uiw.Icon(icon.Landmark, css.Class(tw.W5, tw.H5)),
			uistate.T("documents.typeStmtTitle"), uistate.T("documents.stmtFormDesc")),
		Div(css.Class("doc-form-body", importStack),
			Form(css.Class(importStack), OnSubmit(c.parseStatement),
				uiw.TextAreaInput(uiw.TextFieldProps{
					Class:       "field-wide",
					Rows:        "6",
					AriaLabel:   uistate.T("documents.typeStmtTitle"),
					Placeholder: uistate.T("documents.stmtSample"),
					Disabled:    c.busy() || c.aiLoading.Get(),
					OnInput:     c.onStmt,
					Value:       c.stmtText.Get(),
				}),
				Div(css.Class(importActionRow),
					Button(css.Class("btn btn-primary"), Type("submit"), Disabled(strings.TrimSpace(c.stmtText.Get()) == "" || c.busy() || c.aiLoading.Get()), uistate.T("importux.readStatement")),
					Button(css.Class("btn", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"), Attr("data-testid", "extract-ai-btn"),
						OnClick(c.extractWithAI), Disabled(strings.TrimSpace(c.stmtText.Get()) == "" || c.aiLoading.Get() || c.busy()),
						uiw.Icon(icon.Sparkles, css.Class(tw.ShrinkO, tw.W4, tw.H4)), IfElse(c.aiLoading.Get(), Text(uistate.T("documents.reading")), Text(uistate.T("importux.readWithSmartPlus"))),
						// R24: the control says it needs a key BEFORE it is pressed. The
						// plain "Parse" button beside it is the no-key sibling and works
						// regardless, which is what makes this a label rather than a wall.
						KeyGateMark(c.canSend("stmt"))),
				),
			),
			P(css.Class(importMuted), uistate.T("importux.readLocal")),
			c.renderDisclosure(),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2, tw.ItemsCenter),
				P(css.Class("muted", tw.FontXS), uistate.T("documents.cadenceDesc")),
				Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "cadence-reminder-btn"),
					OnClick(c.createCadenceReminder), uistate.T("documents.cadenceBtn")),
				If(c.cadenceMsg.Get() != "",
					Span(css.Class("text-up", tw.FontXS), Attr("role", "status"),
						Attr("data-testid", "cadence-reminder-msg"), c.cadenceMsg.Get())),
			),
		),
	)
}

func importOrderSource(c *documentsController) ui.Node {
	return Fragment(
		importFormHeader(false, uiw.Icon(icon.Box, css.Class(tw.W5, tw.H5)),
			uistate.T("orderimport.cardTitle"), uistate.T("orderimport.cardDesc")),
		ui.CreateElement(OrderImportCard, orderImportCardProps{}),
	)
}

func importReceiptSource(c *documentsController) ui.Node {
	return Fragment(
		importFormHeader(true, uiw.Icon(icon.Receipt, css.Class(tw.W5, tw.H5)),
			uistate.T("documents.typeReceiptTitle"), uistate.T("documents.receiptFormDesc")),
		ImageImportCard(imageImportCardProps{
			ImageURL:  c.imageURL.Get(),
			AILoading: c.aiLoading.Get(),
			Disabled:  c.busy(),
			FileLabel: c.imageName.Get(), FileSize: c.imageSize.Get(),

			OnChoose: c.chooseImage,
			OnDrop:   c.onDropImage, OnDragOver: c.onFileDragOver,
			OnReadAI:   c.readAI,
			OnRemove:   func() { c.removeSourceFile("receipt") },
			Disclosure: c.disclosure(),
		}),
	)
}

func importPDFSource(c *documentsController) ui.Node {
	return Div(css.Class(importStack), c.pdfCard, c.renderDisclosure())
}

// History owns its memo hooks separately from source navigation.
func importPickerHistory(c *documentsController) ui.Node { return c.renderHistory() }

func importStatementOptions(c *documentsController) ui.Node {
	return Fragment(
		If(c.wizardVisible.Get(), Fragment(
			wizardCard(
				c.wizardHeader.Get(),
				c.wizardDate.Get(), c.wizardDescCol.Get(), c.wizardAmount.Get(),
				c.wizardDebit.Get(), c.wizardCredit.Get(),
				c.onWizardDate, c.onWizardDesc, c.onWizardAmount, c.onWizardDebit, c.onWizardCredit,
				c.applyWizard,
				c.profileName.Get(), c.onProfileName, c.saveProfile,
			),
		)),
		If(c.wizardVisible.Get() || c.statementFormatOptionsVisible.Get(), ui.CreateElement(importFormatOptions, c)),
		If(c.wizardVisible.Get() || c.showProfiles.Get(), ui.CreateElement(importSavedProfiles, c)),
	)
}
func importFormatOptions(c *documentsController) ui.Node {
	return statementFormatControlsWithSign(c.dateOrderChoice.Get(), c.numberFormatChoice.Get(), c.signChoice.Get(), c.statementAmbiguousDates.Get(), c.statementAmbiguousNumbers.Get(), c.statementInvalidRows.Get(), c.onDateOrderChoice, c.onNumberFormatChoice, c.onSignChoice, c.applyStatementFormats)
}
func importSavedProfiles(c *documentsController) ui.Node {
	return savedProfilesCard(c.app, c.accounts, c.importAcct.Get(), c.showProfiles.Get(), func() { c.showProfiles.Set(!c.showProfiles.Get()) }, c.applySavedProfile, func(id string) {
		if err := c.app.DeleteImportProfile(id, activeImportProfileWorkspaceID()); err != nil {
			c.msg.Set(uistate.T("imb.profileDeleteFailed"))
			return
		}
		c.rev.Set(c.rev.Get() + 1)
	})
}

func (c *documentsController) applySavedProfile(sp importmap.SavedProfile) {
	if c.busy() || c.aiLoading.Get() {
		return
	}
	c.cancelAI()

	c.dateOrderChoice.Set(string(sp.Profile.DateOrder))
	// Apply a saved profile to the current raw rows.
	flat := importdraft.FlattenRecords(c.wizardRawRows.Get())
	if len(flat) == 0 {
		c.msg.Set(uistate.T("tc4n6.profilePasteFirst"))
		return
	}
	dec := currency.Decimals(reviewCurrencyFor(c.app, c.accounts, c.importAcct.Get()))
	sp.Profile.Decimals = dec
	rows2, rowErrors, rowWarnings := importdraft.ApplyProfile(sp.Profile, c.wizardRawRows.Get())
	if len(rows2) == 0 {
		c.msg.Set(uistate.T("tc4n6.profileNoRows"))
		return
	}
	c.wizardVisible.Set(false)
	if c.applyIncomingRows(rows2) {
		c.msg.Set(importdraft.ParsedMessage(len(rows2), rowErrors, rowWarnings, uistate.T))
	}
	c.rev.Set(c.rev.Get() + 1)

}

func importReviewStage(c *documentsController) ui.Node {
	// Keep the receipt consolidation toggle scoped to the receipt workflow so
	// Statement PDF review never offers to collapse a multi-page statement into
	// a single receipt (#278).
	var toggle ui.Node
	if c.source.Get() == "receipt" || c.receiptMode.Get() {
		toggle = c.receiptToggle
	}
	return Fragment(
		ui.CreateElement(importAccountPlacement, importPlacementProps{Accounts: c.accounts, AccountID: c.importAcct.Get(), OnChange: c.pickImportAccount, Disabled: c.busy() || c.aiLoading.Get(), Rows: c.rows, Summary: c.summary, Currency: c.reviewCur}),
		If(c.source.Get() == "pdf" && len(c.rows) > 0, ui.CreateElement(importStatementCheckBanner, c)),
		If(c.signExample.Get() != "" && c.signChoice.Get() == "" && len(c.rows) > 0, ui.CreateElement(statementSignQuestionBanner, c)),
		If(len(c.runningBalances.Get()) > 0 && len(c.rows) > 0, ui.CreateElement(runningBalanceCheckBanner, c)),
		Div(css.Class(tw.Flex, tw.FlexWrap, tw.ItemsCenter, tw.JustifyBetween, tw.Mb2),
			Button(css.Class("btn btn-ghost btn-sm import-back-btn"), Type("button"), Attr("data-testid", "import-back-btn"), Disabled(c.busy()),
				OnClick(c.goInput), uistate.T("importux.addSource")),
			A(css.Class("btn", "btn-ghost"), Href(uistate.RoutePath("/artifacts")),
				Attr("data-testid", "import-artifacts-link"), OnClick(c.goArtifacts),
				uistate.T("documents.pastImportsLink"))),
		// C74 — Suggest categories button: shown when draft is non-empty.
		// Pass 1 (deterministic rules) runs free; Pass 2 (AI) only fires with a key.
		If(len(c.rows) > 0, Details(Attr("data-testid", "import-category-tools"),
			Summary(css.Class(importFocus, importMuted), Style(map[string]string{"cursor": "pointer"}), uistate.T("importux.categoryTools")),
			Div(css.Class(tw.Mt2, tw.Flex, tw.FlexWrap, tw.Gap2, tw.ItemsCenter),
				Button(css.Class("btn"), Type("button"), Attr("data-testid", "suggest-categories-btn"),
					OnClick(c.categorizeDraft), Disabled(c.aiLoading.Get() || c.busy()), uistate.T("imb.suggestLocal")),
				Button(css.Class("btn btn-plus"), Type("button"), Attr("data-testid", "suggest-categories-ai"), OnClick(c.categorizeAI), Disabled(c.aiLoading.Get() || c.busy()), uistate.T("imb.suggestAI"), KeyGateMark(c.canSend("categories"))),
				c.renderDisclosure(),
			),
		)),
		If(c.source.Get() == "stmt" && c.statementRaw.Get() != "", ui.CreateElement(importFormatOptions, c)),
		// The statement header leads the automatically entered review.
		ui.CreateElement(paginatedDraftReview, draftReviewProps{
			Rows:              c.rows,
			VisibleRows:       c.visibleRows,
			Start:             c.reviewStart,
			Page:              c.currentReviewPage,
			PageCount:         c.reviewPageCount,
			Accounts:          c.accounts,
			Categories:        c.app.Categories(),
			ReviewCur:         c.reviewCur,
			ImportAcctID:      c.importAcct.Get(),
			SeenSigs:          c.seenSigs,
			ReceiptMode:       c.receiptMode.Get(),
			ReceiptTotal:      c.receiptTotal.Get(),
			ReceiptMerchant:   c.receiptMerchant.Get(),
			RecBaseCur:        c.recBaseCur,
			ClearDraft:        c.clearDraft,
			SuggestionNotes:   c.model.SuggestionNotes,
			Toggle:            toggle,
			OnPage:            func(page int) { c.reviewPage.Set(page) },
			OnAcctChange:      c.pickImportAccount,
			OnReceiptTotal:    c.onReceiptTotal,
			OnReceiptMerchant: c.onReceiptMerchant,
			OnImportDraft:     c.importDraft,
			OnImportReceipt:   c.importReceipt,
			SavingCheckpoint:  c.busy() || c.aiLoading.Get(),
			Summary:           &c.summary, Errors: c.model.Errors,
			OnRemoveDraft: c.removeDraft,
			OnUpdateDraft: c.updateDraft,
			AccountAbove:  true,
			PinnedFooter:  c.pinnedFooter,
		}),
		// #58: when the receipt's total matches an existing charge, lead with
		// the attach-to-existing offer — "Import" below stays the create-new path.
		If(c.receiptMode.Get() && len(c.receiptCands) > 0,
			receiptMatchOffer(c.receiptCands, c.attachReceipt)),
		// #57: pre-commit balance impact for the reviewed draft — where the
		// import account's balance lands if every row commits, with the
		// implausible-jump warning.
		c.renderImpact(),
		ui.CreateElement(SpendSummaryCard, spendSummaryCardProps{
			Rows:         c.spendRows,
			Accounts:     c.accounts,
			ImportAcctID: c.importAcct.Get(),
			BaseCurrency: c.app.Settings().BaseCurrency,
		}),
	)
}

func statementSignQuestionBanner(c *documentsController) ui.Node {
	return Div(css.Class("notice notice-warn"), Attr("role", "alert"), Attr("data-testid", "statement-sign-question"),
		Style(map[string]string{"display": "flex", "flex-wrap": "wrap", "align-items": "center", "justify-content": "space-between", "gap": "var(--space-2)", "margin-bottom": "var(--space-3)"}),
		Span(uistate.T("impc.signQuestion", c.signExample.Get())),
		Div(css.Class(tw.Flex, tw.Gap2),
			Button(css.Class("btn btn-primary btn-sm"), Type("button"), Attr("data-testid", "statement-flip-signs"),
				OnClick(c.onFlipSigns), uistate.T("impc.signFlipAction")),
			Button(css.Class("btn btn-ghost btn-sm"), Type("button"), Attr("data-testid", "statement-keep-signs"),
				OnClick(c.onKeepSigns), uistate.T("impc.signKeepAction")),
		))
}

func runningBalanceCheckBanner(c *documentsController) ui.Node {
	if !c.runningBalanceShow {
		return Fragment()
	}
	if !c.runningBalanceWarn {
		return Div(css.Class("notice"), Attr("data-testid", "import-running-balance-check"), Style(map[string]string{"margin-bottom": "var(--space-3)"}),
			Span(c.runningBalanceMsg))
	}
	return Div(css.Class("notice notice-warn"), Attr("role", "alert"), Attr("data-testid", "import-running-balance-check"),
		Style(map[string]string{"margin-bottom": "var(--space-3)"}), Span(c.runningBalanceMsg))
}

// importStatementCheckBanner verifies whether extracted PDF statement rows
// reconcile to the document's opening and closing balances, surfacing omitted
// rows such as posted interest charges right beside Import (#275).
func importStatementCheckBanner(c *documentsController) ui.Node {
	isLiability := false
	if ac, ok := domain.AccountByID(c.accounts, c.importAcct.Get()); ok {
		isLiability = ac.IsLiability()
	} else {
		// Default credit-card/liability orientation when any row is a card payment or
		// opening/closing interest is printed on a statement before account selection.
		isLiability = strings.TrimSpace(c.stmtBalances.Get().InterestCharged) != ""
	}
	check := importdraft.ReconcileStatementBalances(c.rows, c.stmtBalances.Get(), isLiability, c.reviewCur, uistate.Units())
	addMissing := ui.UseEvent(Prevent(func() {
		if c.busy() || c.aiLoading.Get() {
			return
		}
		dec := currency.Decimals(c.reviewCur)
		_, lastDate := importdraft.DateRange(c.rows)
		if lastDate.IsZero() {
			lastDate = time.Now()
		}
		desc := "Missing statement entry"
		if check.MatchesInterestGap {
			desc = "Interest charge"
		}
		row := extract.Row{
			ID:          id.New(),
			Date:        lastDate.Format("2006-01-02"),
			Description: desc,
			Amount:      money.FormatMinor(-check.DifferenceMinor, dec),
			Currency:    c.reviewCur,
		}
		c.model.Append(c.source.Get(), []extract.Row{row})
		c.syncDraft()
	}))
	switch check.Status {
	case importdraft.StatementCheckMatched:
		return Div(css.Class("notice"), Attr("data-testid", "import-statement-check"), Style(map[string]string{"margin-bottom": "var(--space-3)"}),
			Span(uistate.T("importux.stmtCheckMatched")))
	case importdraft.StatementCheckDiscrepancy:
		gap := check.DifferenceMinor
		if gap < 0 {
			gap = -gap
		}
		msg := fmt.Sprintf("Statement balance check is off by %s — review for an omitted transaction before importing.", fmtMoney(money.New(gap, c.reviewCur)))
		if check.MatchesInterestGap {
			msg = fmt.Sprintf("Statement balance check is off by %s — matches this period's interest charge. Add the missing interest row or review before importing.", fmtMoney(money.New(gap, c.reviewCur)))
		}
		return Div(css.Class("notice notice-warn"), Attr("role", "alert"), Attr("data-testid", "import-statement-check"),
			Style(map[string]string{"display": "flex", "flex-wrap": "wrap", "align-items": "center", "justify-content": "space-between", "gap": "var(--space-2)", "margin-bottom": "var(--space-3)"}),
			Span(msg),
			Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "import-add-missing-row"), OnClick(addMissing),
				IfElse(check.MatchesInterestGap, Text(uistate.T("importux.stmtCheckAddInterest")), Text(uistate.T("importux.stmtCheckAddMissing")))))
	default:
		return Div(css.Class(importMuted), Attr("data-testid", "import-statement-check"), Style(map[string]string{"margin-bottom": "var(--space-3)"}),
			Span(uistate.T("importux.stmtCheckUnavailable")))
	}
}
