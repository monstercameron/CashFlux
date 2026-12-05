// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/smartcatview"
	"github.com/monstercameron/CashFlux/internal/textutil"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

const (
	smartCatSuggest = smartcatview.Suggest
	smartCatAuto    = smartcatview.Auto
	smartCatRecat   = smartcatview.Recat
	smartCatScanCap = smartcatview.ScanCap
)

// TxnSmartCatBody hosts consent, scan orchestration and review state.
func TxnSmartCatBody(_ struct{}) ui.Node {
	app := appstate.Default
	_ = uistate.UseDataRevision().Get()
	open := uistate.UseTxnSmartCatOpen()
	pr := uistate.UsePrefs().Get()
	review := ui.UseState(smartcatview.Reset(smartCatSuggest))
	batchOffset := ui.UseState(0)
	batchMeta := ui.UseState(smartcatview.Scan{})
	backend := uistate.BackendAIActive(pr)
	provider := app != nil && aiProviderConfigured(app, backend)
	conn := resolveAIConn(app, backend, pr.ServerURL, pr.ServerToken)
	cats := app.Categories()
	serviceName := "OpenAI"
	if backend {
		serviceName = "CashFlux server AI"
	}
	var allTxns []domain.Transaction
	if app != nil {
		allTxns = app.Transactions()
	}
	eligibleCount := smartcatview.CountEligible(review.Get().Mode, allTxns)
	runBatch := func(offset int) {
		if app == nil {
			return
		}
		review.Set(review.Get().Start())
		mode := review.Get().Mode
		request := smartcatview.BuildScanBatch(mode, app.Transactions(), cats, offset)
		batchOffset.Set(offset)
		batchMeta.Set(request)
		if len(request.Sample) == 0 {
			review.Set(review.Get().NoSample(mode))
			return
		}
		runSmartAI(conn, request.Request, func(text string) {
			if mode == smartCatSuggest {
				review.Set(review.Get().Finish(mode, smartcatview.ParseSuggestions(text, cats), nil))
			} else {
				review.Set(review.Get().Finish(mode, nil, smartcatview.ParseAssignments(text, request.Sample, cats)))
			}
		}, func(message string) { review.Set(review.Get().Fail(message)) })
	}
	scan := func() { runBatch(batchOffset.Get()) }
	nextBatch := func() {
		if m := batchMeta.Get(); m.HasMore {
			runBatch(m.NextOffset)
		}
	}
	apply := func() {
		s := review.Get()
		if s.Mode == smartCatSuggest {
			applySmartCatCategories(app, s, cats, func() { open.Set(false) })
			return
		}
		writes, ids := smartcatview.AssignmentWrites(s.Assignments, s.Picked, app.TransactionByID)
		if len(writes) == 0 {
			return
		}
		_ = CommitUndoable(app, uistate.T("smartcat.appliedLabel", len(writes)), ids, func() error { return app.PutTransactionsAtomic(writes) }, func(err error) {
			if err != nil {
				uistate.PostNotice(uistate.T("txint.changesNotSaved"), true)
				return
			}
			open.Set(false)
		})
	}
	return ui.CreateElement(txnSmartCatContent, txnSmartCatContentProps{
		State: review.Get(), Provider: provider,
		EligibleCount: eligibleCount, ServiceName: serviceName,
		BatchOffset: batchOffset.Get(), BatchMeta: batchMeta.Get(),
		OnMode: func(mode string) {
			batchOffset.Set(0)
			batchMeta.Set(smartcatview.Scan{})
			review.Set(smartcatview.Reset(mode))
		},
		OnToggle:    func(i int) { review.Set(review.Get().Toggle(i)) },
		OnScan:      scan,
		OnNextBatch: nextBatch,
		OnApply:     apply,
		OnConnect: func(e ui.Event) {
			if isPlainLeftClick(e) {
				open.Set(false)
			}
		},
	})
}

// applySmartCatCategories creates the picked categories in one atomic write. A refused write
// keeps the panel open with its reason, so no category is left half created.
func applySmartCatCategories(app *appstate.App, s smartcatview.State, cats []domain.Category, close func()) {
	drafts := smartcatview.CategoryDrafts(s.Suggestions, s.Picked, cats)
	for i := range drafts {
		drafts[i].ID = id.New()
	}
	if err := app.PutCategoriesAtomic(drafts); err != nil {
		uistate.PostNotice(err.Error(), true)
		return
	}
	if len(drafts) > 0 {
		uistate.PostNotice(uistate.T("smartcat.createdToast", textutil.Plural(len(drafts), "category")), false)
	}
	uistate.BumpDataRevision()
	close()
}

type txnSmartCatContentProps struct {
	State                        smartcatview.State
	Provider                     bool
	EligibleCount                int
	ServiceName                  string
	BatchOffset                  int
	BatchMeta                    smartcatview.Scan
	OnMode                       func(string)
	OnToggle                     func(int)
	OnScan, OnNextBatch, OnApply func()
	OnConnect                    func(ui.Event)
}

func txnSmartCatContent(p txnSmartCatContentProps) ui.Node {
	view := smartcatview.PresentReview(p.State, p.Provider)
	batchStart := p.BatchOffset + 1
	batchEnd := p.BatchOffset + smartCatScanCap
	if batchEnd > p.EligibleCount {
		batchEnd = p.EligibleCount
	}
	var preScanSummary string
	if p.EligibleCount == 0 {
		preScanSummary = "All caught up — 0 eligible transactions in this mode. You can switch modes above."
	} else {
		preScanSummary = fmt.Sprintf("Will inspect %d–%d of %d eligible transactions across your ledger (payee, description, amount) via %s. Scanning only proposes changes — nothing is saved until you apply.", batchStart, batchEnd, p.EligibleCount, p.ServiceName)
	}
	var nextBatchLabel string
	if p.BatchMeta.HasMore {
		nextEnd := p.BatchMeta.NextOffset + smartCatScanCap
		if nextEnd > p.BatchMeta.TotalEligible {
			nextEnd = p.BatchMeta.TotalEligible
		}
		nextBatchLabel = fmt.Sprintf("Next batch (%d–%d of %d)", p.BatchMeta.NextOffset+1, nextEnd, p.BatchMeta.TotalEligible)
	}
	return Div(css.Class(tw.FlexCol, tw.Gap3, "txn-smartcat-panel"),
		uiw.Segmented(uiw.SegmentedProps{
			Label: uistate.T("smartcat.modeLabel"), Selected: p.State.Mode,
			Options: []uiw.SegOption{
				{Value: smartCatSuggest, Label: uistate.T("smartcat.modeSuggest"), TestID: "smartcat-mode-suggest"},
				{Value: smartCatAuto, Label: uistate.T("smartcat.modeAuto"), TestID: "smartcat-mode-auto"},
				{Value: smartCatRecat, Label: uistate.T("smartcat.modeRecat"), TestID: "smartcat-mode-recat"},
			}, OnSelect: p.OnMode,
		}),
		P(css.Class("muted", tw.FontSM, "txn-hint-flush"), uistate.T(view.HintKey)),
		P(css.Class("muted", tw.FontXS, "txn-hint-flush"), Attr("data-testid", "smartcat-prescan-summary"), preScanSummary),
		Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2),
			If(p.Provider, ui.CreateElement(txnSmartCatButton, txnSmartCatButtonProps{
				TestID: "smartcat-scan", Label: uistate.T(view.ScanKey), Disabled: p.State.Loading || p.EligibleCount == 0, OnClick: p.OnScan,
			})),
			If(p.Provider && p.BatchMeta.HasMore && !p.State.Loading, ui.CreateElement(txnSmartCatButton, txnSmartCatButtonProps{
				TestID: "smartcat-next-batch", Label: nextBatchLabel, Disabled: p.State.Loading, OnClick: p.OnNextBatch,
			})),
		),
		ui.CreateElement(txnSmartCatResults, txnSmartCatResultsProps{State: p.State, View: view, OnToggle: p.OnToggle, OnConnect: p.OnConnect}),
		If(view.ShowApply, ui.CreateElement(txnSmartCatButton, txnSmartCatButtonProps{
			TestID: "smartcat-apply", Label: uistate.T(view.ApplyKey) + view.ApplySuffix, Disabled: view.ApplyDisabled, OnClick: p.OnApply,
		})),
	)
}

type txnSmartCatButtonProps struct {
	TestID, Label string
	Disabled      bool
	OnClick       func()
}

func txnSmartCatButton(p txnSmartCatButtonProps) ui.Node {
	click := ui.UseEvent(Prevent(p.OnClick))
	args := []any{css.Class("btn btn-primary"), Type("button"), Attr("data-testid", p.TestID), OnClick(click)}
	if p.Disabled {
		args = append(args, Attr("disabled", "disabled"))
	}
	return Button(append(args, p.Label)...)
}

type txnSmartCatResultsProps struct {
	State     smartcatview.State
	View      smartcatview.ReviewView
	OnToggle  func(int)
	OnConnect func(ui.Event)
}

func txnSmartCatResults(p txnSmartCatResultsProps) ui.Node {
	switch p.View.Result {
	case "provider":
		return Div(css.Class("smartcat-noprovider"), Attr("data-testid", "smartcat-no-provider"),
			P(css.Class("smartcat-noprovider-text"), uistate.T("smart.aiNeedsProvider")), ui.CreateElement(txnSmartCatConnect, txnSmartCatConnectProps{OnConnect: p.OnConnect}))
	case "loading":
		return P(css.Class("muted"), Attr("data-testid", "smartcat-loading"), uistate.T("smartcat.scanning"))
	case "error":
		return uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutDanger, Live: uiw.CalloutLiveAlert, Body: Span(p.State.Error)})
	case "empty":
		return P(css.Class("muted"), Attr("data-testid", "smartcat-empty"), uistate.T(p.View.EmptyKey))
	case "rows":
		return Div(css.Class("rows"), Attr("data-testid", "smartcat-results"),
			MapKeyed(p.View.Rows, func(r smartcatview.ReviewRow) any { return r.Key }, func(r smartcatview.ReviewRow) ui.Node {
				sub := r.Sub
				if r.KindKey != "" {
					sub = uistate.T(r.KindKey)
				}
				return ui.CreateElement(txnSmartCatRow, txnSmartCatRowProps{
					Label: r.Label, Sub: sub, Checked: r.Checked, TestID: r.TestID, OnToggle: func() { p.OnToggle(r.Index) },
				})
			}))
	}
	return Fragment()
}

type txnSmartCatConnectProps struct{ OnConnect func(ui.Event) }

func txnSmartCatConnect(p txnSmartCatConnectProps) ui.Node {
	connect := ui.UseEvent(p.OnConnect)
	return smartCatConnectLink(connect)
}

// smartCatConnectLink is the route destination for adding an AI provider.
func smartCatConnectLink(onActivate any) ui.Node {
	click := OnClick(onActivate)
	args := []any{css.Class("btn btn-primary btn-sm"),
		Attr("data-testid", "smartcat-connect"),
		Attr("href", uistate.RoutePath("/settings/ai"))}
	if onActivate != nil {
		args = append(args, click)
	}
	args = append(args, uistate.T("review.scanConnect"))
	return A(args...)
}

// txnSmartCatRowProps drives one reviewable checklist row in the Smart+
// categorization modal.
type txnSmartCatRowProps struct {
	Label    string
	Sub      string
	Checked  bool
	TestID   string
	OnToggle func()
}

// txnSmartCatRow is one checklist row (its own component so its OnClick hook is
// never registered inside the results loop).
func txnSmartCatRow(props txnSmartCatRowProps) ui.Node {
	onToggle := ui.UseEvent(func() { props.OnToggle() })
	return Label(css.Class("row", tw.Flex, tw.ItemsCenter, tw.Gap2, "txn-check-row"),
		// Branded `.cf-check` (not a bare native checkbox): a native <input type=checkbox>
		// renders inconsistently across OS/browser/theme — on some laptops it's a tiny,
		// near-invisible dark-on-dark box — so the app styles its own. Match the rest of
		// the app's checklists (e.g. the cover-source picker).
		Input(css.Class("cf-check"), Type("checkbox"), Attr("data-testid", props.TestID), CheckedIf(props.Checked), OnClick(onToggle)),
		Div(css.Class("row-main"),
			Span(css.Class("row-desc"), props.Label),
			Span(css.Class("row-meta"), props.Sub),
		),
	)
}
