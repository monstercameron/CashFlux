// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountselect"
	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/importai"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/CashFlux/internal/importmap"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/receiptmatch"
	"github.com/monstercameron/CashFlux/internal/statement"
	"github.com/monstercameron/CashFlux/internal/store"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"

	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type documentsController struct {
	draftMetadata                 state.Atom[importdraft.Metadata]
	app                           *appstate.App
	nav                           router.Navigator
	rev                           state.Atom[int]
	importModalOpen               state.Atom[bool]
	memberLens                    []string
	csvText                       ui.State[string]
	stmtText                      ui.State[string]
	msg                           ui.State[string]
	cadenceMsg                    ui.State[string]
	csvPreflightS                 ui.State[*csvPreflightInfo]
	pendingCSV                    ui.State[[]byte]
	accounts                      []domain.Account
	defaultMemberID               string
	defaultAcc                    string
	imageURL                      ui.State[string]
	imageName                     ui.State[string]
	imageSize                     ui.State[int]
	imageDraftAtom                state.Atom[string]
	aiLoading                     ui.State[bool]
	aiErr                         ui.State[string]
	needsKey                      ui.State[bool]
	draft                         state.Atom[[]extract.Row]
	reviewPage                    ui.State[int]
	importAcct                    ui.State[string]
	receiptMode                   ui.State[bool]
	receiptTotal                  ui.State[string]
	receiptMerchant               ui.State[string]
	stage                         ui.State[string]
	incomingMode                  ui.State[string]
	onModeReplace                 ui.Handler
	onModeAppend                  ui.Handler
	setDraft                      func([]extract.Row)
	pdfData                       ui.State[string]
	pdfBytes                      ui.State[[]byte]
	pdfName                       ui.State[string]
	pdfSaveCopy                   ui.State[bool]
	source                        ui.State[string]
	onPickCSV                     ui.Handler
	onPickStmt                    ui.Handler
	onPickPDF                     ui.Handler
	onPickReceipt                 ui.Handler
	onDropPDF                     ui.Handler
	onDropImage                   ui.Handler
	onFileDragOver                ui.Handler
	onPickAmazon                  ui.Handler
	backToTypes                   ui.Handler
	goReview                      ui.Handler
	goInput                       ui.Handler
	goArtifacts                   ui.Handler
	goActivity                    ui.Handler
	wizardVisible                 ui.State[bool]
	wizardHeader                  ui.State[[]string]
	wizardRawRows                 ui.State[[][][]string]
	wizardDate                    ui.State[string]
	wizardDescCol                 ui.State[string]
	wizardAmount                  ui.State[string]
	wizardDebit                   ui.State[string]
	wizardCredit                  ui.State[string]
	dateOrderChoice               ui.State[string]
	numberFormatChoice            ui.State[string]
	signChoice                    ui.State[string]
	signExample                   ui.State[string]
	runningBalances               ui.State[map[string]importdraft.RunningBalance]
	csvTurnSigns                  ui.State[bool]
	statementRaw                  ui.State[string]
	statementAmbiguousDates       ui.State[int]
	statementAmbiguousNumbers     ui.State[int]
	statementInvalidRows          ui.State[int]
	statementFormatOptionsVisible ui.State[bool]
	profileName                   ui.State[string]
	showProfiles                  ui.State[bool]
	onCsv                         ui.Handler
	onStmt                        ui.Handler
	onWizardDate                  func(ui.Event)
	onWizardDesc                  func(ui.Event)
	onWizardAmount                func(ui.Event)
	onWizardDebit                 func(ui.Event)
	onWizardCredit                func(ui.Event)
	onProfileName                 func(string)
	checkpointSaving              ui.State[bool]
	checkpointRun                 func(string, func(string))
	commitCSVImport               func([]byte)
	confirmCSV                    ui.Handler
	cancelCSVPreflight            ui.Handler
	buildCSVPreflight             func([]byte)
	chooseCsvFile                 ui.Handler
	onReceiptTotal                ui.Handler
	onReceiptMerchant             ui.Handler
	importCSV                     ui.Handler
	parseStatement                ui.Handler
	onDateOrderChoice             ui.Handler
	onNumberFormatChoice          ui.Handler
	onSignChoice                  ui.Handler
	onFlipSigns                   ui.Handler
	onKeepSigns                   ui.Handler
	onFlipCSVSigns                ui.Handler
	applyStatementFormats         ui.Handler
	applyWizard                   func()
	saveProfile                   func()
	createCadenceReminder         ui.Handler
	chooseImage                   ui.Handler
	settings                      store.Settings
	pr                            prefs.Prefs
	useBackendAI                  bool
	aiModel                       string
	readAI                        ui.Handler
	choosePDF                     ui.Handler
	onTogglePdfSave               ui.Handler
	runPDFAI                      ui.Handler
	extractWithAI                 ui.Handler
	categorizeDraft               ui.Handler
	doImportDraft                 func()
	importDraft                   ui.Handler
	doImportReceipt               func()
	importReceipt                 ui.Handler
	saveModalImport               ui.Handler
	removeDraft                   func(int)
	updateDraft                   func(int, extract.Row)
	rows                          []extract.Row
	reviewStart                   int
	reviewEnd                     int
	currentReviewPage             int
	reviewPageCount               int
	visibleRows                   []extract.Row
	reviewCur                     string
	recBaseCur                    string
	recDec                        int
	receiptCands                  []receiptmatch.Candidate
	attachReceipt                 func(string)
	receiptToggle                 ui.Node
	seenSigs                      map[string]bool
	clearDraft                    ui.Handler
	rollbackImport                func(domain.Document)
	pdfFileLabel                  string
	pdfCard                       ui.Node
	flowScreen                    importFlowScreen
	inReview                      bool
	model                         *importdraft.Model
	job                           *importPanelJob
	batch                         appstate.StagedImport
	summary                       importdraft.Summary
	spendRows                     []extract.Row
	runningBalanceMsg             string
	runningBalanceWarn            bool
	runningBalanceShow            bool
	categorizeAI                  ui.Handler
	pinnedFooter                  bool
	sessionOpenAIKey              ui.State[string]
	stmtBalances                  ui.State[importai.StatementBalances]
}

// activeOpenAIKey returns the session-scoped key entered inline in the importer
// when present, falling back to the persisted device key in Settings (#274).
func (c *documentsController) activeOpenAIKey() string {
	if c.sessionOpenAIKey.Get() != "" {
		return c.sessionOpenAIKey.Get()
	}
	return c.settings.OpenAIKey
}

func useDocumentsController() *documentsController {
	c := &documentsController{app: appstate.Default}
	c.useNav()
	c.useGoInput()
	c.useCheckpointRun()
	c.useCsvContext()
	c.useBuildCSVPreflight()
	c.useChooseCsvFile()
	c.useOnAcct()
	c.useImportCSV()
	c.useParseStatement()
	c.useOnDateOrderChoice()
	c.useApplyStatementFormats()
	c.useApplyWizard()
	c.useSaveProfile()
	c.useCreateCadenceReminder()
	c.useChooseImage()
	c.useReadAI()
	c.useChoosePDF()
	c.useOnTogglePdfSave()
	c.useRunPDFAI()
	c.useExtractWithAI()
	c.useCategorizeDraft()
	c.useCategorizeAI()
	c.useDoImportDraft()
	c.useImportDraft()
	c.useDoImportReceipt()
	c.useImportReceipt()
	c.useSaveModalImport()
	c.useRemoveDraft()
	c.useAttachReceipt()
	c.useReceiptToggle()
	c.useSeenSigs()
	c.usePdfCard()
	c.useFlowScreen()
	return c
}

func (c *documentsController) useNav() {
	c.nav = router.UseNavigate()
	c.rev = state.UseAtom("rev:documents", 0)
	c.importModalOpen = uistate.UseImportPanelOpen()
	c.memberLens = uistate.UseMemberLens()
	c.csvText = ui.UseState("")
	c.stmtText = ui.UseState("")
	c.msg = ui.UseState("")
	c.cadenceMsg = ui.UseState("")
	c.csvPreflightS = ui.UseState((*csvPreflightInfo)(nil))

	c.pendingCSV = ui.UseState([]byte(nil))
	c.accounts = ui.UseMemo(c.app.Accounts, c.app, c.app.Rev())
	c.defaultMemberID = ""
	if len(c.memberLens) == 1 {
		c.defaultMemberID = c.memberLens[0]
	}
	c.defaultAcc = ui.UseMemo(func() string {
		return resolveInitialImportAccount(accountselect.ResolveInput{
			Accounts: c.accounts, Transactions: c.app.Transactions(), ActiveMemberID: c.defaultMemberID,
			Members: c.app.Members(), WorkspaceDefaultID: c.app.DefaultAccountID(), Now: time.Now(),
		})
	}, c.app, c.app.Rev(), c.defaultMemberID)
	c.imageURL = ui.UseState("")
	c.imageName = ui.UseState("")
	c.imageSize = ui.UseState(0)
	c.imageDraftAtom = uistate.UseImageDraft()
	ui.UseEffect(func() func() {
		if c.imageURL.Get() == "" {
			if saved := c.imageDraftAtom.Get(); saved != "" {
				c.imageURL.Set(saved)
			}
		}
		return nil
	}, "mount")
	c.useDraftSession()
	c.pdfData = ui.UseState("")
	c.pdfBytes = ui.UseState([]byte(nil))
	c.pdfName = ui.UseState("")
	c.pdfSaveCopy = ui.UseState(false)
	c.sessionOpenAIKey = ui.UseState("")
	c.stmtBalances = ui.UseState(importai.StatementBalances{})
	c.source = ui.UseState("")
	c.onPickCSV = ui.UseEvent(Prevent(func() { c.chooseSource("csv") }))
	c.onPickStmt = ui.UseEvent(Prevent(func() { c.chooseSource("stmt") }))
	c.onPickPDF = ui.UseEvent(Prevent(func() {
		c.importAcct.Set("")
		c.chooseSource("pdf")
	}))
	c.onPickReceipt = ui.UseEvent(Prevent(func() { c.chooseSource("receipt") }))
	c.onFileDragOver = ui.UseEvent(func(e ui.Event) { e.PreventDefault() })
	c.onDropPDF = ui.UseEvent(func(e ui.Event) { c.dropImportFile("pdf", e) })
	c.onDropImage = ui.UseEvent(func(e ui.Event) { c.dropImportFile("receipt", e) })
	c.onPickAmazon = ui.UseEvent(Prevent(func() { c.chooseSource("amazon") }))
	c.backToTypes = ui.UseEvent(Prevent(func() { c.chooseSource("") }))
	c.goReview = ui.UseEvent(Prevent(func() {
		if c.busy() {
			return
		}
		c.cancelAI()
		next := transitionImportFlow(importFlowState{Stage: importFlowStage(c.stage.Get()), Source: importFlowSource(c.source.Get())}, importActionNext)
		c.stage.Set(string(next.Stage))
		c.source.Set(string(next.Source))
	}))
}

func (c *documentsController) useGoInput() {
	c.goInput = ui.UseEvent(Prevent(func() {
		if c.busy() {
			return
		}
		c.cancelAI()
		c.incomingMode.Set(importdraft.IncomingAppend)
		// Reset statement format overrides when adding another source so a second
		// statement auto-detects its own date order and decimal separator (#156).
		c.dateOrderChoice.Set("")
		c.numberFormatChoice.Set("")
		c.signChoice.Set("")
		c.signExample.Set("")
		c.statementAmbiguousDates.Set(0)
		c.statementAmbiguousNumbers.Set(0)
		next := transitionImportFlow(importFlowState{Stage: importFlowStage(c.stage.Get()), Source: importFlowSource(c.source.Get())}, importActionAddMore)
		c.stage.Set(string(next.Stage))
		c.source.Set(string(next.Source))
	}))
	c.goArtifacts = ui.UseEvent(Prevent(func() {
		c.importModalOpen.Set(false)
		c.nav.Navigate(uistate.RoutePath("/artifacts"))
	}))
	c.goActivity = ui.UseEvent(Prevent(func() {
		c.importModalOpen.Set(false)
		c.nav.Navigate(uistate.RoutePath("/activity"))
	}))
	c.wizardVisible = ui.UseState(false)
	c.wizardHeader = ui.UseState([]string{})
	c.wizardRawRows = ui.UseState([][][]string{})
	c.wizardDate = ui.UseState("-1")
	c.wizardDescCol = ui.UseState("-1")
	c.wizardAmount = ui.UseState("-1")
	c.wizardDebit = ui.UseState("-1")
	c.wizardCredit = ui.UseState("-1")
	c.dateOrderChoice = ui.UseState("")
	c.numberFormatChoice = ui.UseState("auto")
	c.signChoice = ui.UseState("")
	c.signExample = ui.UseState("")
	c.runningBalances = ui.UseState(map[string]importdraft.RunningBalance(nil))
	c.csvTurnSigns = ui.UseState(false)
	c.statementRaw = ui.UseState("")
	c.statementAmbiguousDates = ui.UseState(0)
	c.statementAmbiguousNumbers = ui.UseState(0)
	c.statementInvalidRows = ui.UseState(0)
	c.statementFormatOptionsVisible = ui.UseState(false)
	c.profileName = ui.UseState("")
	c.showProfiles = ui.UseState(false)
	c.onCsv = ui.UseEvent(func(v string) {
		if c.busy() {
			return
		}
		c.csvText.Set(v)
		c.invalidateCSV()
	})
	c.onStmt = ui.UseEvent(func(v string) {
		if c.busy() {
			return
		}
		c.cancelAI()
		c.stmtText.Set(v)
	})
	c.onWizardDate = func(e ui.Event) { c.wizardDate.Set(e.GetValue()) }
	c.onWizardDesc = func(e ui.Event) { c.wizardDescCol.Set(e.GetValue()) }
	c.onWizardAmount = func(e ui.Event) { c.wizardAmount.Set(e.GetValue()) }
	c.onWizardDebit = func(e ui.Event) { c.wizardDebit.Set(e.GetValue()) }
	c.onWizardCredit = func(e ui.Event) { c.wizardCredit.Set(e.GetValue()) }
	c.onProfileName = func(v string) { c.profileName.Set(v) }

	c.checkpointSaving = ui.UseState(false)
}

func (c *documentsController) useCheckpointRun() {
	c.checkpointRun = func(label string, operation func(string)) {
		if c.busy() {
			return
		}
		c.cancelAI()
		request := c.model.Begin()
		c.checkpointSaving.Set(true)
		uistate.SaveCheckpointThen(label, func(cpID string, err error) {
			if !c.model.Accept(request) {
				return
			}
			if err != nil {
				c.checkpointSaving.Set(false)
				c.msg.Set(uistate.T("enc34.checkpointFailed"))
				return
			}
			operation(cpID)
		})
	}
}

func (c *documentsController) useCsvContext() {
	c.commitCSVImport = func(_ []byte) {
		info := c.csvPreflightS.Get()
		if info == nil || info.AccountID != c.importAcct.Get() || c.source.Get() != "csv" || c.stage.Get() != "input" {
			return
		}
		c.commitStaged(info.Staged, true)
	}
	c.confirmCSV = ui.UseEvent(func() { c.commitCSVImport(nil) })
	c.cancelCSVPreflight = ui.UseEvent(Prevent(func() {
		if !c.busy() {
			c.csvTurnSigns.Set(false)
			c.invalidateCSV()
		}
	}))
	c.onFlipCSVSigns = ui.UseEvent(Prevent(func() {
		data := c.pendingCSV.Get()
		if len(data) == 0 || c.busy() {
			return
		}
		info, empty, err := prepareCSVPreflightWithSign(c.app, c.importAcct.Get(), data, true)
		if err != nil || empty {
			return
		}
		c.csvTurnSigns.Set(true)
		c.csvPreflightS.Set(info)
	}))
}

func (c *documentsController) useBuildCSVPreflight() {
	c.buildCSVPreflight = func(data []byte) {
		clean, err := importdraft.CleanCSV(data)
		if err != nil {
			c.msg.Set(uistate.T("imb.csvInvalid"))
			return
		}
		data = clean
		if c.busy() {
			return
		}
		if len(data) > maxImportCSVBytes || validateCSVRowLimit(data, maxImportRows) != nil {
			c.msg.Set(uistate.T("impc.tooManyRows", maxImportRows))
			return
		}
		info, empty, err := prepareCSVPreflightWithSign(c.app, c.importAcct.Get(), data, false)
		if err != nil {
			c.msg.Set(uistate.T("documents.csvError", strings.TrimPrefix(err.Error(), "store: ")))
			return
		}
		if empty {
			c.msg.Set(uistate.T("documents.csvEmpty"))
			return
		}
		c.csvTurnSigns.Set(false)
		c.csvText.Set(string(data))
		c.pendingCSV.Set(append([]byte(nil), data...))

		c.msg.Set("")
		c.csvPreflightS.Set(info)
	}
}

func (c *documentsController) useChooseCsvFile() {
	c.chooseCsvFile = ui.UseEvent(func() {
		if c.busy() || c.aiLoading.Get() {
			return
		}
		c.cancelAI()
		request := c.model.Begin()
		pickFileLimited(".csv,text/csv", maxImportCSVBytes, func(_, limit int) {
			if !c.model.Accept(request) {
				return
			}
			c.msg.Set(uistate.T("impc.fileTooLarge", "CSV", fileLimitLabel(limit)))
		}, func(_, _ string, data []byte) {
			if !c.model.Accept(request) {
				return
			}
			if len(data) == 0 {
				c.msg.Set(uistate.T("documents.csvFileEmpty"))
				return
			}
			if err := validateCSVRowLimit(data, maxImportRows); err != nil {
				c.msg.Set(uistate.T("impc.tooManyRows", maxImportRows))
				return
			}
			c.buildCSVPreflight(data)
		})
	})
}

// pickImportAccount makes id the account the import lands in. A change while an
// import is running is ignored; otherwise it cancels any reading in flight and
// drops a staged CSV preview made for the previous account.
func (c *documentsController) pickImportAccount(id string) {
	if c.busy() {
		return
	}
	c.cancelAI()
	c.model.Cancel()
	c.importAcct.Set(id)
	c.csvTurnSigns.Set(false)
	c.invalidateCSV()
}

func (c *documentsController) useOnAcct() {
	c.onReceiptTotal = ui.UseEvent(func(v string) {
		if !c.busy() {
			c.receiptTotal.Set(v)
		}
	})
	c.onReceiptMerchant = ui.UseEvent(func(v string) {
		if !c.busy() {
			c.receiptMerchant.Set(v)
		}
	})
}

func (c *documentsController) useImportCSV() {
	c.importCSV = ui.UseEvent(Prevent(func() {
		if c.busy() {
			return
		}
		data := []byte(strings.TrimSpace(c.csvText.Get()))
		if len(data) == 0 {
			c.msg.Set(uistate.T("documents.csvEmpty"))
			return
		}
		c.buildCSVPreflight(data)
	}))
}

func (c *documentsController) useParseStatement() {
	c.parseStatement = ui.UseEvent(Prevent(func() {
		if c.busy() || c.aiLoading.Get() {
			return
		}
		c.cancelAI()
		data := strings.TrimSpace(c.stmtText.Get())
		if data == "" {
			c.msg.Set(uistate.T("documents.stmtEmpty"))
			return
		}
		isStructured := importdraft.StructuredSource(data)
		if !isStructured {
			if err := validateCSVRowLimit([]byte(data), maxImportRows); err != nil {
				c.msg.Set(uistate.T("impc.tooManyRows", maxImportRows))
				return
			}
		}
		// Parse through statement.OpenTextIn (shared with the kernel) so every line,
		// including unreadable rows and running balances, is preserved (#620, #618).
		cur := reviewCurrencyFor(c.app, c.accounts, c.importAcct.Get())
		dec := currency.Decimals(cur)
		c.statementRaw.Set(data)
		c.statementFormatOptionsVisible.Set(!isStructured)
		pendingStatementMeta = importdraft.StatementMeta{}
		opts := importdraft.StatementParseOptions{
			DateOrder:    c.dateOrderChoice.Get(),
			NumberFormat: c.numberFormatChoice.Get(),
			SignChoice:   c.signChoice.Get(),
			TurnSigns:    c.signChoice.Get() == "plus",
		}
		parsed := importdraft.ParseStatementDraftForAccount(data, c.accounts, c.importAcct.Get(), cur, uistate.Units(), opts, uistate.T)
		if parsed.Err != nil {
			c.showStatementFailure(data, dec, parsed.Err)
			return
		}
		if parsed.NeedsWizard {
			c.showStatementFailure(data, dec, errStatementMappingNeeded)
			return
		}
		pendingStatementMeta = parsed.Meta
		c.statementAmbiguousDates.Set(parsed.AmbiguousDates)
		c.statementAmbiguousNumbers.Set(parsed.AmbiguousNumbers)
		c.statementInvalidRows.Set(parsed.InvalidRows)
		c.signExample.Set(parsed.SignExample)
		c.runningBalances.Set(parsed.Balances)
		if parsed.DateOrder != "" {
			c.dateOrderChoice.Set(string(parsed.DateOrder))
		}
		if parsed.NumberFormat != "" {
			c.numberFormatChoice.Set(parsed.NumberFormat)
		}
		if len(parsed.Rows) == 0 {
			c.msg.Set(uistate.T("documents.stmtNoneFound"))
			return
		}
		c.aiErr.Set("")
		c.wizardVisible.Set(false)
		if c.applyIncomingRows(parsed.Rows) {
			for rowID, reason := range parsed.Errors {
				c.model.Errors[rowID] = reason
			}
			c.syncDraft()
			c.msg.Set(uistate.T("documents.stmtParsed", importCount(len(parsed.Rows), "row", "rows")) + statementImportCounts(parsed.AmbiguousDates, parsed.AmbiguousNumbers, parsed.InvalidRows))
		}
		c.rev.Set(c.rev.Get() + 1)
	}))
}

func (c *documentsController) applySignChoice(choice string) {
	c.signChoice.Set(choice)
	c.signExample.Set("")
	if choice != "plus" {
		return
	}
	if data := c.statementRaw.Get(); data != "" {
		cur := reviewCurrencyFor(c.app, c.accounts, c.importAcct.Get())
		parsed := importdraft.ParseStatementDraftForAccount(data, c.accounts, c.importAcct.Get(), cur, uistate.Units(), importdraft.StatementParseOptions{
			DateOrder:    c.dateOrderChoice.Get(),
			NumberFormat: c.numberFormatChoice.Get(),
			SignChoice:   "plus",
			TurnSigns:    true,
		}, uistate.T)
		if parsed.Err == nil && len(parsed.Rows) > 0 {
			c.runningBalances.Set(parsed.Balances)
			c.model.ReplaceAll(c.source.Get(), parsed.Rows)
			for rowID, reason := range parsed.Errors {
				c.model.Errors[rowID] = reason
			}
			c.syncDraft()
			c.rev.Set(c.rev.Get() + 1)
			return
		}
	}
	dec := currency.Decimals(reviewCurrencyFor(c.app, c.accounts, c.importAcct.Get()))
	c.model.ReplaceAll(c.source.Get(), importdraft.FlipRowSigns(c.model.Rows, dec))
	c.syncDraft()
	c.rev.Set(c.rev.Get() + 1)
}

func (c *documentsController) useOnDateOrderChoice() {
	c.onDateOrderChoice = ui.UseEvent(func(e ui.Event) { c.dateOrderChoice.Set(e.GetValue()) })
	c.onNumberFormatChoice = ui.UseEvent(func(e ui.Event) { c.numberFormatChoice.Set(e.GetValue()) })
	c.onSignChoice = ui.UseEvent(func(e ui.Event) { c.signChoice.Set(e.GetValue()) })
	c.onFlipSigns = ui.UseEvent(Prevent(func() { c.applySignChoice("plus") }))
	c.onKeepSigns = ui.UseEvent(Prevent(func() { c.applySignChoice("minus") }))
}

func (c *documentsController) useApplyStatementFormats() {
	c.applyStatementFormats = ui.UseEvent(Prevent(func() {
		data := c.statementRaw.Get()
		if data == "" {
			return
		}
		cur := reviewCurrencyFor(c.app, c.accounts, c.importAcct.Get())
		parsed := importdraft.ParseStatementDraftForAccount(data, c.accounts, c.importAcct.Get(), cur, uistate.Units(), importdraft.StatementParseOptions{
			DateOrder:    c.dateOrderChoice.Get(),
			NumberFormat: c.numberFormatChoice.Get(),
			SignChoice:   c.signChoice.Get(),
			TurnSigns:    c.signChoice.Get() == "plus",
		}, uistate.T)
		if parsed.Err != nil {
			c.msg.Set(uistate.T("documents.stmtError", strings.TrimPrefix(parsed.Err.Error(), "statement: ")))
			return
		}
		c.statementAmbiguousDates.Set(parsed.AmbiguousDates)
		c.statementAmbiguousNumbers.Set(parsed.AmbiguousNumbers)
		c.statementInvalidRows.Set(parsed.InvalidRows)
		c.statementFormatOptionsVisible.Set(!parsed.Structured)
		c.signExample.Set(parsed.SignExample)
		c.runningBalances.Set(parsed.Balances)
		if len(parsed.Rows) == 0 {
			c.msg.Set(uistate.T("impc.noValidRows", parsed.InvalidRows))
			return
		}
		c.confirmReplaceWithErrors(parsed.Rows, parsed.Errors)
		c.msg.Set(uistate.T("documents.stmtParsed", importCount(len(parsed.Rows), "row", "rows")) + statementImportCounts(parsed.AmbiguousDates, parsed.AmbiguousNumbers, parsed.InvalidRows))
	}))
}

func (c *documentsController) useApplyWizard() {
	c.applyWizard = func() {
		if c.busy() || c.aiLoading.Get() {
			return
		}
		c.cancelAI()
		dec := currency.Decimals(reviewCurrencyFor(c.app, c.accounts, c.importAcct.Get()))
		p := c.wizardSelection().Profile("manual", dec)
		rows, rowErrors, rowWarnings := importdraft.ApplyProfile(p, c.wizardRawRows.Get())
		if len(rows) == 0 {
			c.msg.Set(uistate.T("documents.wizardNoRows", csvSkipDetail(mapImportErrors(rowErrors))))
			return
		}
		c.wizardVisible.Set(false)
		if c.applyIncomingRows(rows) {
			c.msg.Set(importdraft.ParsedMessage(len(rows), rowErrors, rowWarnings, uistate.T))
		}
		c.rev.Set(c.rev.Get() + 1)
	}
}

func (c *documentsController) useSaveProfile() {
	c.saveProfile = func() {
		name := strings.TrimSpace(c.profileName.Get())
		if name == "" {
			return
		}
		p := c.wizardSelection().Profile(name, currency.Decimals(reviewCurrencyFor(c.app, c.accounts, c.importAcct.Get())))
		saved, err := c.app.SaveImportProfile(importmap.SavedProfile{Profile: p}, activeImportProfileWorkspaceID())
		if err != nil {
			c.msg.Set(uistate.T("tc4n6.profileSaveFailed", err.Error()))
			return
		}
		c.profileName.Set("")
		c.msg.Set(uistate.T("documents.profileSaved", saved.Profile.Name))
		c.rev.Set(c.rev.Get() + 1)
	}
}

func (c *documentsController) useCreateCadenceReminder() {
	c.createCadenceReminder = ui.UseEvent(func() {
		acctName := importdraft.AccountName(c.accounts, c.importAcct.Get())
		label := uistate.T("imb.reminder")
		if acctName != "" {
			label = uistate.T("imb.accountReminder", acctName)
		}
		t := importdraft.Reminder(id.New(), label, time.Now())
		if err := c.app.PutTask(t); err != nil {
			c.cadenceMsg.Set(uistate.T("tc4n6.reminderFailed", err.Error()))
			return
		}
		// C18: confirm right next to the button (not in the far-away top message).
		c.cadenceMsg.Set(uistate.T("documents.cadenceCreated", t.Due.Format("Jan 2, 2006")))
		c.rev.Set(c.rev.Get() + 1)
	})
}

func (c *documentsController) useChooseImage() {
	c.chooseImage = ui.UseEvent(func() { c.chooseImportFile("receipt") })
	c.settings = c.app.Settings()
	c.pr = uistate.UsePrefs().Get().Normalize()
	c.useBackendAI = uistate.BackendAIActive(c.pr)
	c.aiModel = c.settings.OpenAIModel
	if c.aiModel == "" {
		c.aiModel = "gpt-5.4-mini"
	}
}

func (c *documentsController) useReadAI() {
	c.readAI = ui.UseEvent(func() { c.requestExtraction("receipt") })
}

func (c *documentsController) useChoosePDF() {
	c.choosePDF = ui.UseEvent(func() { c.chooseImportFile("pdf") })
}

func (c *documentsController) useOnTogglePdfSave() {
	c.onTogglePdfSave = ui.UseEvent(func() { c.pdfSaveCopy.Set(!c.pdfSaveCopy.Get()) })
}

func (c *documentsController) useRunPDFAI() {
	c.runPDFAI = ui.UseEvent(func() { c.requestExtraction("pdf") })
}

func (c *documentsController) useExtractWithAI() {
	c.extractWithAI = ui.UseEvent(func() { c.requestExtraction("stmt") })
}

func (c *documentsController) useCategorizeDraft() {
	c.categorizeDraft = ui.UseEvent(func() {
		if c.busy() {
			return
		}
		c.cancelAI()
		c.model.Suggest(c.app.Rules(), c.app.Categories(), c.app.Transactions(), c.recDec)
		c.syncDraft()
		c.msg.Set(uistate.T("imb.suggested"))
	})
}

func (c *documentsController) useDoImportDraft() {
	c.doImportDraft = func() {
		if c.stage.Get() != "review" || len(c.model.Rows) == 0 || c.busy() {
			return
		}
		if c.summary.Invalid > 0 || c.summary.Overflow || len(c.model.Errors) > 0 {
			c.msg.Set(uistate.T("imb.fixRows"))
			return
		}
		c.commitStaged(c.batch, false)
	}
}

func (c *documentsController) useImportDraft() {
	c.importDraft = ui.UseEvent(Prevent(func() { c.doImportDraft() }))
}

func (c *documentsController) useDoImportReceipt() {
	c.doImportReceipt = func() { c.commitReceipt("") }
}

func (c *documentsController) useImportReceipt() {
	c.importReceipt = ui.UseEvent(Prevent(func() { c.doImportReceipt() }))
}

func (c *documentsController) useSaveModalImport() {
	c.saveModalImport = ui.UseEvent(Prevent(func() {
		action := importdraft.FooterAction(c.stage.Get(), c.source.Get(), len(c.model.Rows), c.csvPreflightS.Get() != nil, c.busy() || c.aiLoading.Get())
		switch action {
		case "review":
			if c.receiptMode.Get() {
				c.doImportReceipt()
			} else {
				c.doImportDraft()
			}
		case "csv-confirm":
			c.commitCSVImport(nil)
		case "csv-preview":
			c.buildCSVPreflight([]byte(strings.TrimSpace(c.csvText.Get())))
		case "show-review":
			c.stage.Set("review")
		case "done":
			c.importModalOpen.Set(false)
		}
	}))
}

func (c *documentsController) useRemoveDraft() {
	c.removeDraft = func(i int) {
		if c.busy() || c.aiLoading.Get() || i < 0 || i >= len(c.model.Rows) {
			return
		}
		c.model.Remove(c.model.Rows[i].ID)
		c.syncDraft()
	}
	c.updateDraft = func(_ int, row extract.Row) {
		if c.busy() || c.aiLoading.Get() {
			return
		}
		c.model.Replace(row.ID, row)
		c.syncDraft()
	}
	c.rows = c.model.Rows
	c.reviewStart, c.reviewEnd, c.currentReviewPage, c.reviewPageCount = draftReviewWindow(len(c.rows), c.reviewPage.Get())
	c.visibleRows = c.rows[c.reviewStart:c.reviewEnd]
	c.reviewCur = reviewCurrencyFor(c.app, c.accounts, c.importAcct.Get())
	c.recBaseCur = c.reviewCur
	c.recDec = currency.Decimals(c.reviewCur)
	receiptMatchDate := importdraft.ReceiptMatchDate(c.rows, time.Now())
	c.receiptCands = ui.UseMemo(func() []receiptmatch.Candidate {
		if !c.receiptMode.Get() {
			return nil
		}
		return importdraft.ReceiptCandidates(c.rows, c.receiptMerchant.Get(), c.receiptTotal.Get(), c.reviewCur, c.app.Transactions(), receiptMatchDate, uistate.Units())
	}, c.app, c.app.Rev(), c.model.Revision, len(c.rows), c.receiptMode.Get(), c.receiptTotal.Get(), c.receiptMerchant.Get(), c.reviewCur, receiptMatchDate)
	c.batch = ui.UseMemo(func() appstate.StagedImport {
		var batch appstate.StagedImport
		var err error
		if c.receiptMode.Get() {
			batch, err = c.app.StageReceiptDraft(c.rows, c.importAcct.Get())
		} else {
			batch, err = c.app.Stage(c.documentKind(), c.rows, c.importAcct.Get())
		}
		if err != nil {
			return appstate.StagedImport{}
		}
		return batch
	}, c.app, c.app.Rev(), c.model.Revision, len(c.rows), c.importAcct.Get(), c.receiptMode.Get())
	c.summary = ui.UseMemo(func() importdraft.Summary { return importdraft.Summarize(c.batch.Batch) }, c.app.Rev(), c.model.Revision, len(c.batch.Rows), c.batch.Rows)
	c.spendRows = ui.UseMemo(func() []extract.Row {
		return importdraft.ApprovedSpendRows(c.batch.Batch, c.reviewCur, uistate.Units())
	}, c.batch.Rows, c.reviewCur)
	c.runningBalanceMsg, c.runningBalanceWarn, c.runningBalanceShow = importdraft.RunningBalanceNotice(c.rows, c.runningBalances.Get(), c.accounts, c.importAcct.Get(), c.reviewCur, uistate.Units(), uistate.T, fmtMoney)
}

func (c *documentsController) useAttachReceipt() {
	c.attachReceipt = func(txnID string) { c.commitReceipt(txnID) }
}

func (c *documentsController) useReceiptToggle() {
	c.receiptToggle = uiw.ToggleRow(uiw.ToggleRowProps{
		Label: uistate.T("documents.receiptToggle"), On: c.receiptMode.Get(),
		OnChange: func(on bool) {
			if c.busy() || c.aiLoading.Get() {
				return
			}
			c.receiptTotal.Set(importdraft.ReceiptTotal(c.model.Rows, c.receiptTotal.Get(), c.recDec, on))
			c.receiptMode.Set(on)
		},
	})
}

func (c *documentsController) useSeenSigs() {
	c.seenSigs = nil
	c.clearDraft = ui.UseEvent(func() {
		if c.busy() || c.aiLoading.Get() {
			return
		}
		uistate.ConfirmModal(uistate.T("imb.startOverConfirm"), true, func(ok bool) {
			if ok && !c.busy() {
				c.cancelAI()
				c.model.Reset()
				c.syncDraft()
			}
		})
	})
	c.rollbackImport = func(d domain.Document) {
		host, err := uistate.Kernel()
		if err != nil {
			c.msg.Set(err.Error())
			return
		}
		details, err := host.Documents.Details(context.Background(), d.ID)
		if err != nil {
			c.msg.Set(uistate.KernelProblem(err))
			return
		}
		if !details.CanTakeBack {
			c.msg.Set(uistate.T("documents.problem.old"))
			return
		}
		prompt := uistate.T("documents.takeBackConfirm")
		if details.Changed > 0 || details.Ticked > 0 {
			prompt = uistate.T("documents.takeBackChangedConfirm")
		}
		uistate.ConfirmModal(prompt, true, func(ok bool) {
			if !ok || c.busy() {
				return
			}
			receipt, err := host.Documents.TakeBack(context.Background(), d.ID, documents.ChangedKeep)
			if err != nil {
				c.msg.Set(uistate.KernelProblem(err))
				return
			}
			text := uistate.KernelNotices(receipt.Notices)
			if text == "" {
				text = uistate.T("documents.takeBackDone")
			}
			c.msg.Set(text)
			uistate.PostKernelUndo(text, receipt)
			c.rev.Set(c.rev.Get() + 1)
		})
	}
}

func (c *documentsController) usePdfCard() {
	remove := ui.UseEvent(func() { c.removeSourceFile("pdf") })
	dragOver := ui.UseState(false)
	onDragOver := ui.UseEvent(func(e ui.Event) {
		e.PreventDefault()
		if !dragOver.Get() {
			dragOver.Set(true)
		}
	})
	onDragEnd := ui.UseEvent(func() {
		if dragOver.Get() {
			dragOver.Set(false)
		}
	})
	onDrop := ui.UseEvent(func(e ui.Event) {
		if dragOver.Get() {
			dragOver.Set(false)
		}
		c.dropImportFile("pdf", e)
	})
	// Close the import modal before navigating to /settings/ai so the dialog
	// never covers the OpenAI key input behind it (#274).
	openAISettings := ui.UseEvent(func() {
		c.importModalOpen.Set(false)
		uistate.OpenGlobalSettingsAt("ai")
	})
	cancelAI := ui.UseEvent(func() { c.cancelAI(); c.msg.Set(uistate.T("imb.cancelled")) })

	// Inline OpenAI key setup keeps the selected PDF file and current step intact (#274).
	keySetupOpen := ui.UseState(false)
	keyDraft := ui.UseState("")
	keyRemember := ui.UseState(true)
	keyChecking := ui.UseState(false)
	keyErr := ui.UseState("")
	openKeySetup := ui.UseEvent(func() {
		keyErr.Set("")
		keySetupOpen.Set(true)
	})
	cancelKeySetup := ui.UseEvent(func() {
		keyErr.Set("")
		keyDraft.Set("")
		keyChecking.Set(false)
		keySetupOpen.Set(false)
	})
	onKeyInput := ui.UseEvent(func(v string) {
		keyDraft.Set(v)
		if keyErr.Get() != "" {
			keyErr.Set("")
		}
	})
	onToggleRemember := ui.UseEvent(func(e ui.Event) { keyRemember.Set(e.IsChecked()) })
	saveInlineKey := ui.UseEvent(Prevent(func() {
		if keyChecking.Get() {
			return
		}
		trimmed := strings.TrimSpace(keyDraft.Get())
		if trimmed == "" {
			keyErr.Set("Enter your OpenAI API key to continue.")
			return
		}
		keyChecking.Set(true)
		keyErr.Set("")
		uistate.AIKeyEntered(trimmed)
		ai.FetchModels(uistate.PressedAI(false), trimmed, func(_ []string) {
			keyChecking.Set(false)
			if keyRemember.Get() && c.app != nil {
				s := c.app.Settings()
				s.OpenAIKey = trimmed
				if err := c.app.PutSettings(s); err != nil {
					keyErr.Set("Key verified, but could not save to this device.")
					return
				}
				c.sessionOpenAIKey.Set("")
				uistate.BumpDataRevision()
				uistate.RequestPersist()
			} else {
				c.sessionOpenAIKey.Set(trimmed)
			}
			keyDraft.Set("")
			keySetupOpen.Set(false)
			c.needsKey.Set(false)
			c.aiErr.Set("")
			// Return focus directly to "Read statement" after key setup (#274).
			focusByID("statementimport-run")
		}, func(msg string) {
			keyChecking.Set(false)
			if strings.TrimSpace(msg) == "" {
				msg = "Could not verify that OpenAI key. Check the key and try again."
			}
			keyErr.Set(msg)
		})
	}))

	hasFile := c.pdfData.Get() != ""
	canSend := c.canSend("pdf")
	processing := c.aiLoading.Get()
	busyOrLoading := c.busy() || processing

	dropCls := "pdf-dropzone"
	if hasFile {
		dropCls += " has-file"
	}
	if dragOver.Get() {
		dropCls += " is-dragover"
	}
	runCls := "btn btn-plus pdf-run-btn"
	if processing {
		runCls += " is-processing"
	}

	c.pdfFileLabel = firstNonEmpty(c.pdfName.Get(), uistate.T("importux.pdfHint"))
	c.pdfCard = Fragment(
		importFormHeader(true, uiw.Icon(icon.FileText, css.Class(tw.W5, tw.H5)),
			uistate.T("documents.typePdfTitle"), uistate.T("documents.pdfFormDesc")),
		Div(css.Class("doc-form-body"),
			Div(ClassStr(dropCls), Attr("data-testid", "statementimport-dropzone"),
				OnDragOver(onDragOver), OnDragEnd(onDragEnd), OnMouseLeave(onDragEnd), OnDrop(onDrop),
				Div(css.Class("pdf-dropzone-lead"),
					Span(css.Class("pdf-file-badge"), Attr("aria-hidden", "true"),
						uiw.Icon(icon.FileText, css.Class(tw.W5, tw.H5))),
					Div(css.Class("pdf-file-meta"),
						Span(css.Class("statement-file pdf-file-name"), Attr("data-testid", "statementimport-filename"), c.pdfFileLabel),
						Span(css.Class("pdf-file-sub"), IfElse(!hasFile, Text(uistate.T("importux.pdfLimit")), Text(importdraft.FileSizeLabel(len(c.pdfBytes.Get()))))))),
				Div(css.Class("pdf-dropzone-actions"),
					Button(css.Class("btn pdf-choose-btn"), Type("button"), Attr("data-testid", "statementimport-choose"), Disabled(busyOrLoading), OnClick(c.choosePDF),
						uiw.Icon(icon.Upload, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("importux.chooseFile"))),
					If(hasFile, Button(css.Class("btn btn-ghost"), Type("button"), Attr("data-testid", "statementimport-remove"), Disabled(busyOrLoading), OnClick(remove), uistate.T("importux.removeFile"))))),
			If(hasFile, Label(css.Class("statement-savedoc pdf-savedoc-card"),
				Input(append([]any{css.Class("cf-check"), Type("checkbox"), Attr("data-testid", "statementimport-savedoc"), OnChange(c.onTogglePdfSave)}, checkedAttr(c.pdfSaveCopy.Get())...)...),
				Div(css.Class("pdf-savedoc-copy"),
					Span(css.Class("pdf-savedoc-title"), uistate.T("statementimport.saveDoc")),
					Span(css.Class("pdf-savedoc-hint"), uistate.T("statementimport.saveDocHint"))))),
			If(!canSend, Div(css.Class("pdf-key-banner"), Attr("data-testid", "statementimport-key-banner"),
				Div(css.Class("pdf-key-banner-copy"),
					Span(css.Class("pdf-key-banner-icon"), Attr("aria-hidden", "true"),
						uiw.Icon(icon.Lock, css.Class(tw.W4, tw.H4))),
					Span(uistate.T("statementimport.needsKey"))),
				Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2, tw.ItemsCenter),
					If(!keySetupOpen.Get(), Button(css.Class("btn btn-primary btn-sm"), Type("button"), Attr("data-testid", "statementimport-add-key-btn"), OnClick(openKeySetup), uistate.T("statementimport.addOpenAIKey"))),
					Button(css.Class("btn btn-ghost btn-sm"), Type("button"), Attr("data-testid", "statementimport-open-ai-settings"), OnClick(openAISettings), uistate.T("documents.goToSettings"))))),
			If(!canSend && keySetupOpen.Get(), Form(css.Class("pdf-key-inline"), Attr("data-testid", "statementimport-inline-key-form"), OnSubmit(saveInlineKey),
				Style(map[string]string{"display": "flex", "flex-direction": "column", "gap": "var(--space-3)", "padding": "var(--space-4)", "border": "var(--border-hairline)", "border-radius": "var(--radius-md)", "background": "var(--bg-elev)"}),
				P(css.Class(importMuted), Style(map[string]string{"margin": "0"}), uistate.T("statementimport.keyGoesTo", uistate.AIServiceName())),
				Input(css.Class("field"), Type("password"), Attr("autocomplete", "off"), Attr("data-testid", "statementimport-key-input"),
					Attr("aria-label", uistate.T("statementimport.openAIKeyAria")), Placeholder("sk-..."), Disabled(keyChecking.Get()), OnInput(onKeyInput), uiw.FieldValue(keyDraft.Get())),
				Label(css.Class("statement-savedoc"), Style(map[string]string{"display": "flex", "align-items": "center", "gap": "var(--space-2)"}),
					Input(append([]any{css.Class("cf-check"), Type("checkbox"), Attr("data-testid", "statementimport-key-remember"), Disabled(keyChecking.Get()), OnChange(onToggleRemember)}, checkedAttr(keyRemember.Get())...)...),
					Span(uistate.T("statementimport.rememberKeyDevice"))),
				If(keyErr.Get() != "", P(css.Class("err"), Attr("role", "alert"), Attr("data-testid", "statementimport-key-err"), Style(map[string]string{"margin": "0"}), keyErr.Get())),
				Div(css.Class(tw.Flex, tw.Gap2, tw.JustifyEnd),
					Button(css.Class("btn btn-ghost btn-sm"), Type("button"), Attr("data-testid", "statementimport-key-cancel"), Disabled(keyChecking.Get()), OnClick(cancelKeySetup), uistate.T("action.cancel")),
					Button(css.Class("btn btn-primary btn-sm"), Type("submit"), Attr("data-testid", "statementimport-key-save"), Disabled(keyChecking.Get()),
						IfElse(keyChecking.Get(), Text(uistate.T("statementimport.checkingKey")), Text(uistate.T("statementimport.saveAndVerifyKey"))))))),
			Div(css.Class("pdf-action-bar"),
				Button(css.Class("btn btn-ghost pdf-back-btn"), Type("button"), Attr("data-testid", "statementimport-back"), Disabled(busyOrLoading), OnClick(c.backToTypes),
					uiw.Icon(icon.ChevronLeft, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("importux.back"))),
				Div(css.Class("pdf-action-bar-right"),
					If(processing, Button(css.Class("btn btn-ghost"), Type("button"), OnClick(cancelAI), uistate.T("imb.cancelAI"))),
					buttonWithDisabled(!hasFile || busyOrLoading,
						[]any{ClassStr(runCls), Attr("id", "statementimport-run"), Type("button"), Attr("aria-busy", strconv.FormatBool(processing)), Attr("data-testid", "statementimport-run"), OnClick(c.runPDFAI)},
						IfElse(processing,
							Span(css.Class("dt-spin dt-spin-sm pdf-run-spinner"), Attr("aria-hidden", "true"), Attr("data-testid", "statementimport-spinner")),
							uiw.Icon(icon.Sparkles, css.Class(tw.ShrinkO, tw.W4, tw.H4))),
						IfElse(processing, Text(uistate.T("statementimport.reading")), Text(uistate.T("importux.readStatement"))),
						KeyGateMark(canSend)))),
		),
	)
}

func (c *documentsController) useFlowScreen() {
	c.flowScreen = importFlowScreenFor(importFlowState{Stage: importFlowStage(c.stage.Get()), Source: importFlowSource(c.source.Get())})
	c.inReview = c.flowScreen == importScreenReview
}

// wizardSelection reads controls; profile building and mapping stay in importdraft.
func (c *documentsController) wizardSelection() importdraft.WizardSelection {
	return importdraft.WizardSelection{Date: c.wizardDate.Get(), Description: c.wizardDescCol.Get(), Amount: c.wizardAmount.Get(), Debit: c.wizardDebit.Get(), Credit: c.wizardCredit.Get(), NumberFormat: c.numberFormatChoice.Get(), DateOrder: c.dateOrderChoice.Get()}
}

// errStatementMappingNeeded triggers the column-mapping wizard when a delimited
// statement header cannot be mapped automatically.
var errStatementMappingNeeded = errors.New("statement: could not find required columns")

func (c *documentsController) showStatementFailure(data string, dec int, err error) {
	// Tier 3: scanned/image-only or encrypted PDF — don't show the wizard,
	// show a helpful message directing the user to Extract with AI or image import.
	if importdraft.StatementFailure(err) == "scanned" {
		c.msg.Set(uistate.T("documents.scannedPdf"))
		return
	}
	// If the error is about missing columns, offer the wizard instead of a
	// bare error message (C74 wizard path). Also try to populate the wizard
	// header from a raw Parse so the user can see column names.
	if importdraft.StatementFailure(err) == "mapping" {
		// Try a raw Parse to extract header/column info for the wizard.
		raw, rerr := statement.Parse(data, dec)
		// Even if rerr is non-nil, raw.Delimiter is set from the first line,
		// which is enough to populate the wizard column list.
		header, rawRecs := extractRawHeaderAndRows(data, raw.Delimiter)
		_ = rerr
		if len(rawRecs) > maxImportRows {
			c.msg.Set(uistate.T("impc.tooManyRows", maxImportRows))
			return
		}
		c.wizardHeader.Set(header)
		c.wizardRawRows.Set(rawRecs)
		// Pre-fill wizard fields from whatever was auto-detected, with a
		// name-based fallback (C15): if auto-detect found -1 for a field,
		// scan header names for case-insensitive keyword matches so that
		// common header names like "Date", "Amount", "Description" are
		// pre-selected rather than left as "— not present —".
		c.wizardDate.Set(guessWizardField(header, []string{"date", "posted", "trans"}, raw.Columns.Date))
		c.wizardDescCol.Set(guessWizardField(header, []string{"desc", "memo", "narr", "detail", "note", "ref"}, raw.Columns.Description))
		c.wizardAmount.Set(guessWizardField(header, []string{"amount", "value", "amt", "sum"}, raw.Columns.Amount))
		c.wizardDebit.Set(guessWizardField(header, []string{"debit", "withdrawal", "dr"}, raw.Columns.Debit))
		c.wizardCredit.Set(guessWizardField(header, []string{"credit", "deposit", "cr"}, raw.Columns.Credit))
		c.wizardVisible.Set(true)
		c.msg.Set(uistate.T("imb.mappingNeeded"))
		return
	}
	c.msg.Set(uistate.T("documents.stmtError", strings.TrimPrefix(err.Error(), "statement: ")))
	return
}

// useDraftSession installs the session hooks at one fixed position in useNav.
func (c *documentsController) useDraftSession() {
	c.aiLoading = ui.UseState(false)
	c.aiErr = ui.UseState("")
	c.needsKey = ui.UseState(false)
	c.draft = uistate.UseImportDraftRows()
	c.draftMetadata = state.UseAtom("documents:draft-metadata", importdraft.Metadata{})
	c.reviewPage = ui.UseState(1)
	c.importAcct = ui.UseState(c.defaultAcc)
	c.receiptMode = ui.UseState(false)
	c.receiptTotal = ui.UseState("")
	c.receiptMerchant = ui.UseState("")
	c.stage = ui.UseState("input")
	c.incomingMode = ui.UseState(importdraft.IncomingReplace)
	c.onModeReplace = ui.UseEvent(Prevent(func() { c.incomingMode.Set(importdraft.IncomingReplace) }))
	c.onModeAppend = ui.UseEvent(Prevent(func() { c.incomingMode.Set(importdraft.IncomingAppend) }))
	c.job = ui.UseMemo(func() *importPanelJob {
		model := importdraft.New(c.draft.Get())
		model.RestoreMetadata(c.draftMetadata.Get())
		return &importPanelJob{model: model}
	}, "import-session")
	c.model = c.job.model
	c.setDraft = func(rows []extract.Row) { c.applyIncomingRows(rows) }
	ui.UseEffect(func() func() {
		c.syncDraft()
		activeImportPanel = c.job
		return func() {
			c.job.close()
			if activeImportPanel == c.job {
				activeImportPanel = nil
			}
		}
	}, "import-lifetime")
	ui.UseEffect(func() func() {
		if len(c.draft.Get()) > 0 {
			c.stage.Set("review")
		}
		return nil
	}, "resume-mount")
}
