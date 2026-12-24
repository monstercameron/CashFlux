// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"

	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func importStatus(c *documentsController) ui.Node {
	cancel := ui.UseEvent(func() { c.cancelAI(); c.msg.Set(uistate.T("imb.cancelled")) })
	retry := ui.UseEvent(func() {
		if c.job.pending != nil {
			c.job.pending()
		}
	})
	settings := ui.UseEvent(func() { uistate.OpenGlobalSettingsAt("ai") })
	lastDocID := useLastImportedDocID()
	stmtReviewDoc := useStatementReviewDocID()
	reviewStmt := ui.UseEvent(func() {
		if id := lastDocID.Get(); id != "" {
			stmtReviewDoc.Set(id)
			c.importModalOpen.Set(false)
			c.nav.Navigate(uistate.RoutePath("/transactions"))
		}
	})
	text := importdraft.StatusText(c.msg.Get(), c.aiErr.Get(), c.aiLoading.Get(), c.busy(), c.job.pending != nil, uistate.T)
	if text == uistate.T("imb.ready") {
		text = ""
	}
	canRetryLocal := c.aiErr.Get() != "" && c.source.Get() == "stmt" && strings.TrimSpace(c.stmtText.Get()) != "" && !c.aiLoading.Get() && !c.busy()
	showAISettings := c.aiErr.Get() == uistate.T("imb.aiConfigError") && !c.needsKey.Get()
	showReviewStmt := lastDocID.Get() != "" && !c.aiLoading.Get() && !c.busy() && len(c.rows) == 0
	return Div(css.Class("import-status-bar"), Attr("data-testid", "import-status"), Attr("role", "status"), Attr("aria-live", "polite"),
		If(text != "", P(css.Class("muted"), text)),
		If(showReviewStmt, Button(css.Class("btn btn-primary btn-sm"), Type("button"), Attr("data-testid", "import-review-statement"), OnClick(reviewStmt), uistate.T("importux.reviewStatement"))),
		If(canRetryLocal, Button(css.Class("btn btn-primary btn-sm"), Type("button"), Attr("data-testid", "import-retry-local"), OnClick(c.parseStatement), uistate.T("imb.retryLocal"))),
		If(showAISettings, Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "import-ai-settings"), OnClick(settings), uistate.T("documents.goToSettings"))),
		If(c.needsKey.Get(), Div(css.Class("notice notice-warn"), Span(uistate.T("documents.needKey")), Button(css.Class("btn btn-sm"), Type("button"), OnClick(settings), uistate.T("documents.goToSettings")))),
		If(c.aiLoading.Get(), Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "import-cancel-ai"), OnClick(cancel), uistate.T("imb.cancelAI"))),
		If(c.job.pending != nil, Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "import-retry-save"), OnClick(retry), uistate.T("imb.retrySave"))),
	)
}

func (c *documentsController) renderDisclosure() ui.Node {
	short := "importux.disclosureShort"
	if c.aiSource() == "stmt" {
		short = "importux.disclosureText"
	}
	if c.aiSource() == "categories" {
		short = "importux.disclosureCategories"
	}
	return importDisclosureFor(short, c.disclosure())
}

func (c *documentsController) renderHistory() ui.Node {
	_ = uistate.UseDataRevision().Get()
	docs := ui.UseMemo(c.app.Documents, c.app, c.app.Rev())
	txns := ui.UseMemo(c.app.Transactions, c.app, c.app.Rev())
	return importHistorySection(docs, c.accounts, txns, c.rollbackImport, c.goActivity)
}

func (c *documentsController) renderImpact() ui.Node {
	return ui.UseMemo(func() ui.Node {
		if c.receiptMode.Get() || c.summary.Overflow {
			return Fragment()
		}
		preview := importdraft.BatchPreview(c.batch.Batch, c.accounts, c.app.Transactions(), c.importAcct.Get(), uistate.Units())
		if !preview.HasBalance {
			return Fragment()
		}
		account := preview.Account
		impactLine := uistate.T("importux.impactAsset", account.Name, fmtMoney(money.New(preview.Before, account.Currency)), fmtMoney(money.New(preview.After, account.Currency)), fmtMoney(money.New(preview.Net, account.Currency)))
		if preview.IsLiability {
			impactLine = uistate.T("importux.impactLiability", account.Name, fmtMoney(money.New(preview.OwedBefore, account.Currency)), fmtMoney(money.New(preview.OwedAfter, account.Currency)), fmtMoney(money.New(preview.OwedDelta, account.Currency)))
		}
		var pairsTotal int64
		for _, pair := range preview.Pairs {
			amt := pair.AmountMinor
			if amt < 0 {
				amt = -amt
			}
			pairsTotal += amt
		}
		return Div(css.Class("notice"), Attr("data-testid", "review-balance-impact"),
			P(impactLine),
			P(css.Class(importMuted), Attr("data-testid", "review-balance-source-note"), uistate.T("importux.impactSourceNote")),
			If(len(preview.Pairs) > 0, Div(css.Class("notice notice-warn"), Attr("data-testid", "review-internal-transfers"),
				P(uistate.T("importux.internalPairsTitle", len(preview.Pairs), fmtMoney(money.New(pairsTotal, account.Currency)))),
				P(css.Class(importMuted), uistate.T("importux.internalPairsNote")),
			)),
			If(preview.Jump, Div(css.Class("notice notice-warn"), Attr("role", "alert"), Attr("data-testid", "review-jump-warn"), uistate.T("documents.preflightJumpWarn"))),
		)
	}, c.app, c.app.Rev(), c.model.Revision, len(c.batch.Rows), c.batch.Rows, c.importAcct.Get(), c.receiptMode.Get())
}

func (c *documentsController) savePDFCopy() {
	if !c.pdfSaveCopy.Get() || len(c.pdfBytes.Get()) == 0 {
		return
	}
	pdf := domain.Artifact{ID: id.New(), Name: firstNonEmpty(c.pdfName.Get(), "statement.pdf"), Kind: artifacts.KindPDF, MIME: "application/pdf", Bytes: c.pdfBytes.Get(), CreatedAt: time.Now()}
	pdf.Size = artifacts.Size(pdf)
	go func() {
		stored, err := c.app.StoreBlobForArtifact(pdf)
		if err == nil {
			err = c.app.PutArtifact(stored)
		}
		if err != nil {
			uistate.PostNotice(uistate.T("imb.artifactFailed"), true)
			return
		}
		c.app.RefreshBlobUsage()
		uistate.RequestPersist()
	}()
}
