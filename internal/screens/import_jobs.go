// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/importai"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/CashFlux/internal/uistate"

	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type importPanelJob struct {
	model  *importdraft.Model
	cancel func()
	timer  *time.Timer
	closed bool
	// consented is the service that the person agreed to for this import, and empty before that.
	consented      aiprovider.Service
	pending        func()
	receiptWarning string
}

var activeImportPanel *importPanelJob

// Keep the text proxy boundary replaceable for offline controller tests. The
// direct and structured-vision paths use the provider's fetch/worker transports.
var importProxyStatementChat = ai.SendProxyChat

// CancelImportPanel invalidates pending callbacks before the shell closes the
// import panel, including a checkpoint that has not yet started its write.
func CancelImportPanel() {
	if activeImportPanel != nil {
		activeImportPanel.close()
	}
}

func (job *importPanelJob) close() {
	job.closed = true
	job.model.Close()
	if job.timer != nil {
		job.timer.Stop()
	}
	if job.cancel != nil {
		job.cancel()
		job.cancel = nil
	}
}

func (c *documentsController) cancelAI() {
	c.model.Cancel()
	if c.job.timer != nil {
		c.job.timer.Stop()
		c.job.timer = nil
	}
	if c.job.cancel != nil {
		cancel := c.job.cancel
		c.job.cancel = nil
		cancel()
	}
	c.aiLoading.Set(false)
}

// startAI gates the first send on an explicit disclosure. A request generation
// covers both the consent dialog and the transport; neither may outlive a draft.
func (c *documentsController) startAI(send func(aiprovider.Service, func(string, ai.Usage), func(string)) func(), apply func(string)) {
	if c.busy() || c.aiLoading.Get() || c.job.closed {
		return
	}
	if !c.canSend(c.aiSource()) {
		c.needsKey.Set(true)
		return
	}
	if c.app.AISpendLimitReached() {
		c.aiErr.Set(uistate.T("imb.spendCap"))
		return
	}
	c.aiErr.Set("")
	c.needsKey.Set(false)
	c.aiLoading.Set(true)
	request := c.model.Begin()
	// It is the one that the disclosure names, whatever is set by the time of the answer to it.
	service := uistate.PressedAI(c.byServer())
	start := func() {
		if !c.model.Accept(request) {
			return
		}
		// Grant consent only after verifying the disclosure still belongs to
		// this request. A superseded dialog must not authorize a later source.
		c.job.consented = service
		request = c.model.Begin()
		onError := func(message string) {
			if !c.model.Accept(request) {
				return
			}
			if c.job.timer != nil {
				c.job.timer.Stop()
			}
			c.aiLoading.Set(false)
			c.aiErr.Set(importFriendlyError(message))
		}
		c.job.timer = time.AfterFunc(90*time.Second, func() { c.timeoutAI(request) })

		c.job.cancel = send(service, func(content string, usage ai.Usage) {
			c.app.RecordAISpend("import", c.aiModel, usage)
			if !c.model.Accept(request) {
				return
			}
			if c.job.timer != nil {
				c.job.timer.Stop()
			}
			c.job.cancel = nil
			c.aiLoading.Set(false)
			apply(content)
		}, onError)
	}
	if service != "" && c.job.consented == service {
		start()
		return
	}
	uistate.ConfirmModal(c.disclosure()+" "+uistate.T("imb.consent"), false, func(ok bool) {
		if c.job.closed {
			return
		}
		if !ok {
			if c.model.Accept(request) {
				c.cancelAI()
			}
			return
		}
		start()
	})
}

func (c *documentsController) disclosure() string {
	if c.aiSource() == "categories" {
		return uistate.T("imb.disclosureCategories", uistate.AIServiceOf(false), c.aiModel)
	}
	if c.byServer() {
		return uistate.T("imb.disclosureProxy", c.pr.ServerURL, c.aiModel)
	}
	return uistate.T("imb.disclosureDirect", uistate.AIServiceOf(false), c.aiModel)
}

// byServer reports whether the household's server is asked. The dialog and the request go by it.
func (c *documentsController) byServer() bool {
	return importdraft.Transport(c.aiSource(), c.settings.OpenAIKey, c.useBackendAI) == "proxy"
}

func (c *documentsController) aiSource() string {
	if c.stage.Get() == "review" {
		return "categories"
	}
	return c.source.Get()
}

func (c *documentsController) requestExtraction(source string) {
	if c.busy() || c.aiLoading.Get() {
		return
	}
	data := strings.TrimSpace(c.stmtText.Get())
	if source == "receipt" {
		data = c.imageURL.Get()
	}
	if source == "pdf" {
		data = c.pdfData.Get()
	}
	if data == "" {
		c.aiErr.Set(uistate.T("imb.sourceRequired"))
		return
	}
	if source == "stmt" && len(data) > importai.MaxSourceBytes {
		c.aiErr.Set(uistate.T("imb.textLimit", importai.MaxSourceBytes))
		return
	}
	// PDFs still require a personal key. The text proxy uses the same explicit
	// JSON contract and strict decoder as direct structured extraction.
	apiKey := c.activeOpenAIKey()
	if importdraft.Transport(source, apiKey, c.useBackendAI) == "unavailable" {
		c.needsKey.Set(true)
		c.aiErr.Set(uistate.T("imb.directKeyRequired"))
		return
	}
	if source == "pdf" {
		// Statement PDF always reviews distinct dated rows, never receipt mode (#278).
		c.receiptMode.Set(false)
		c.stmtBalances.Set(importai.StatementBalances{})
	}
	catNames := c.categoryNames()
	c.startAI(func(service aiprovider.Service, result func(string, ai.Usage), fail func(string)) func() {
		opts := importai.RequestOptions(c.aiModel)
		schema := importai.ExtractionSchemaForCategories(catNames)
		system := statementSystemPrompt(catNames)
		if source == "receipt" {
			system = visionSystemPrompt + " Use existing categories: " + strings.Join(catNames, ", ")
		}
		switch source {
		case "receipt":
			if c.useBackendAI {
				return ai.SendProxyStructuredVisionChat(service, c.pr.ServerURL, uistate.EffectiveServerToken(c.pr.ServerURL, c.pr.ServerToken), c.aiModel, system, "Extract the receipt lines.", data, 0, "transactions", schema, result, fail)
			}
			return ai.SendStructuredVisionChatWithOptions(service, apiKey, c.aiModel, system, "Extract the receipt lines.", data, opts, "transactions", schema, result, fail)
		case "pdf":
			opts = importai.PDFRequestOptions(c.aiModel)
			pdfSchema := importai.PDFExtractionSchemaForCategories(catNames)
			pdfPrompt := "Extract every posted transaction from all pages of this PDF statement, including dated interest charges and fees. Also return opening_balance, closing_balance, and interest_charged (interest charged this billing period only, not year-to-date; empty string if not printed)."
			return ai.SendStructuredFileChatWithOptions(service, apiKey, c.aiModel, system, pdfPrompt, firstNonEmpty(c.pdfName.Get(), "statement.pdf"), data, opts, "transactions", pdfSchema, result, fail)
		default:
			messages, err := importai.ExtractionMessages(data)
			if err != nil {
				fail(err.Error())
				return func() {}
			}
			if c.useBackendAI {
				return importProxyStatementChat(service, c.pr.ServerURL, uistate.EffectiveServerToken(c.pr.ServerURL, c.pr.ServerToken), c.aiModel, messages, opts.Temperature, result, fail)
			}
			return ai.SendStructuredChat(service, apiKey, c.aiModel, messages, opts, "transactions", schema, result, fail)
		}
	}, c.acceptExtraction)
}

func (c *documentsController) acceptExtraction(content string) {
	rows, balances, err := importai.DecodeStatementExtraction(content)
	if err != nil {
		c.aiErr.Set(uistate.T("imb.invalidReply"))
		return
	}
	if len(rows) == 0 {
		c.aiErr.Set(uistate.T("documents.noneFound"))
		return
	}
	c.stmtBalances.Set(balances)
	// The source may contain a bank account number, but the model does not know
	// CashFlux account IDs. Review's account picker supplies the destination.
	for i := range rows {
		rows[i].AccountID = ""
	}
	importai.NormalizeCategories(rows, c.categoryNames())
	validated := importdraft.ValidateExtraction(rows, c.accounts, reviewCurrencyFor(c.app, c.accounts, c.importAcct.Get()), time.Now(), uistate.Units())
	for i := range validated {
		rows[i] = validated[i].Row
	}
	before := len(c.model.Rows)
	c.appendRows(rows)
	if len(c.model.Rows) != before+len(rows) {
		return
	}
	for i, v := range validated {
		if !v.Valid {
			c.model.Errors[c.model.Rows[before+i].ID] = importdraft.ExtractionErrors(v.Issues, uistate.T)
		}
	}
	c.msg.Set(uistate.T("documents.stmtParsed", importCount(len(rows), "row", "rows")))
}

func (c *documentsController) categoryNames() []string {
	return importdraft.CategoryNames(c.app.Categories())
}

func (c *documentsController) useCategorizeAI() {
	c.categorizeAI = ui.UseEvent(func() {
		if c.busy() || c.aiLoading.Get() {
			return
		}
		apiKey := c.activeOpenAIKey()
		if importdraft.Transport("categories", apiKey, c.useBackendAI) == "unavailable" {
			c.needsKey.Set(true)
			return
		}
		inputs, ids := importdraft.CategoryInputs(c.model.Rows)
		if len(ids) == 0 {
			c.msg.Set(uistate.T("imb.suggested"))
			return
		}
		names := c.categoryNames()
		history := importdraft.CategoryHistoryHints(c.model.Rows, c.app.Transactions(), c.app.Categories(), c.recDec)
		messages, schema, err := importai.CategoryMessages(inputs, names, history)
		if err != nil {
			c.aiErr.Set(uistate.T("imb.suggestionLimit", importai.MaxSuggestionItems))
			return
		}
		c.startAI(func(service aiprovider.Service, result func(string, ai.Usage), fail func(string)) func() {
			return ai.SendStructuredChat(service, apiKey, c.aiModel, messages, importai.RequestOptions(c.aiModel), "categories", schema, result, fail)
		}, func(content string) {
			suggestions, err := importai.DecodeCategorySuggestions(content, len(ids), names)
			if err != nil {
				c.aiErr.Set(uistate.T("imb.invalidReply"))
				return
			}
			categories := map[string]string{}
			for _, suggestion := range suggestions {
				categories[ids[suggestion.Index]] = suggestion.Category
			}
			c.model.ApplyCategories(categories)
			c.syncDraft()
			c.msg.Set(uistate.T("imb.suggested"))
		})
	})
}

func (c *documentsController) timeoutAI(request importdraft.Request) {
	if !c.model.Accept(request) {
		return
	}
	if c.job.cancel != nil {
		c.job.cancel()
	}
	c.aiLoading.Set(false)
	c.aiErr.Set(uistate.T("imb.timeout"))
}

func (c *documentsController) canSend(source string) bool {
	return importdraft.Transport(source, c.activeOpenAIKey(), c.useBackendAI) != "unavailable"
}
