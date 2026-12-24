// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/savedtxnview"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/watchlist"
	"github.com/monstercameron/CashFlux/internal/widgetrender"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// savedViewNativeID is the render-registry key every pinned saved-view dashboard
// tile shares; the specific view is carried in the spec's Settings (viewId), so
// one renderer serves every pinned view (a declarative widget whose source is the
// saved-view id).
const savedViewNativeID = "savedview"

// savedViewSettingsKey names the widget-setting that stores which saved view a
// pinned tile renders.
const savedViewSettingsKey = "viewId"

func init() {
	widgetrender.Register(savedViewNativeID, func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(savedViewPinnedTile, savedViewTileProps{
			App: c.App, Txns: c.Txns, Rates: c.Rates, Base: c.Base,
			ViewID: c.Spec.Settings[savedViewSettingsKey], SpecID: c.Spec.ID,
			Preview: c.Preview,
		})
	})
}

var savedViewAnswersCache = newViewCache[savedViewAnswersResult](8)

type savedViewAnswersResult struct {
	answers map[string]transactions.SavedAnswer
	err     error
}

// askSavedViewAnswers queries internal/kernel/transactions for the given saved
// view IDs in a single call, memoized per revision, day, and ID list.
func askSavedViewAnswers(viewIDs []string) (map[string]transactions.SavedAnswer, error) {
	if len(viewIDs) == 0 {
		return nil, nil
	}
	if app := appstate.Default; app != nil {
		if err := app.Store().CheckReady(); err != nil {
			return nil, err
		}
	}
	key := strings.Join([]string{revKey(appstate.Default), time.Now().Format(time.DateOnly), strings.Join(viewIDs, ",")}, "|")
	res := memoByRev(savedViewAnswersCache, key, func() savedViewAnswersResult {
		host, err := uistate.Kernel()
		if err != nil {
			return savedViewAnswersResult{err: err}
		}
		ans, err := host.Transactions.SavedAnswers(context.Background(), viewIDs, "")
		return savedViewAnswersResult{answers: ans, err: err}
	})
	return res.answers, res.err
}

// savedAnswerTotal turns a kernel Answer into the signed total a saved view
// shows. For single-account views, Answer.In and Answer.Out include transfers,
// so only spending and refunds count (#556).
func savedAnswerTotal(ans transactions.Answer) int64 {
	if ans.Case == transactions.OneAccount {
		return ans.Back.Amount.Amount - ans.Spent.Amount.Amount
	}
	return ans.In.Amount.Amount - ans.Spent.Amount.Amount + ans.Back.Amount.Amount
}

// baseConversionFunc converts each transaction into the base currency while
// preserving conversion failures so summaries can exclude and disclose them.
func baseConversionFunc(rates currency.Rates, base string) savedtxnview.ConversionFunc {
	return func(t domain.Transaction) (int64, bool) {
		converted, err := rates.Convert(t.Amount, base)
		if err != nil {
			return 0, false
		}
		return converted.Amount, true
	}
}

// txnSavedViewsMenuProps configures the toolbar "Views" affordance.
type txnSavedViewsMenuProps struct {
	App    *appstate.App
	Filter txnfilter.Criteria // current live ledger filter (for "Save current view…")
	Rates  currency.Rates
	Base   string
	// Embedded renders the Views entry and its open contents inside the Transactions
	// More menu, without adding a separate toolbar button.
	Embedded bool
}

// TxnSavedViewsMenu renders the transactions toolbar's "Views" popover (TX3): a
// btn-tool that opens a list of saved views (each with its live matching count +
// total and a one-tap Apply) plus a "Save current view…" form. It is its own
// component so its popover hooks stay at stable positions and its variable-length
// list of rows is delegated to per-row components (never On* in a loop).
func TxnSavedViewsMenu(props txnSavedViewsMenuProps) ui.Node {
	openAtom := uistate.UseSavedViewsOpen()
	formAtom := uistate.UseSaveViewFormOpen()
	_ = uistate.UseDataRevision().Get()
	open := openAtom.Get()

	uiw.DismissPopover(open, "txn-saved-views", func() { openAtom.Set(false); formAtom.Set(false) })
	if !props.Embedded {
		uiw.AnchorPopover(open, "txn-saved-views")
	}

	toggle := ui.UseEvent(Prevent(func() { openAtom.Set(!openAtom.Get()) }))

	hidden := " hidden-menu"
	expanded := "false"
	if open {
		hidden = ""
		expanded = "true"
	}

	// The list body (and its per-view live totals) is only built when the popover is
	// open — lazily, not on every ledger render.
	var body ui.Node = Fragment()
	if open {
		body = savedViewsMenuBody(props)
	}
	if props.Embedded {
		return Div(css.Class("saved-views-embedded"), Attr("id", "txn-saved-views"), Attr("role", "group"),
			Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
				Attr("data-testid", "txn-views-btn"), Attr("aria-expanded", expanded), OnClick(toggle),
				uiw.Icon(icon.List, css.Class(tw.W4, tw.H4)), Span(uistate.T("savedViews.button"))),
			If(open, Div(css.Class("saved-views-menu"),
				Attr("aria-label", uistate.T("savedViews.title")), body)),
		)
	}

	return Div(css.Class("add-wrap"), Attr("id", "txn-saved-views"),
		Button(css.Class("btn btn-tool"), Type("button"), Attr("data-testid", "txn-views-btn"),
			Attr("aria-haspopup", "menu"), Attr("aria-expanded", expanded),
			Title(uistate.T("savedViews.title")), OnClick(toggle),
			uiw.Icon(icon.List, css.Class("btn-tool-ico")), Span(uistate.T("savedViews.button"))),
		Div(ClassStr("add-menu saved-views-menu"+hidden), Attr("role", "menu"),
			Attr("aria-label", uistate.T("savedViews.title")), body),
	)
}

// savedViewsMenuBody builds the open popover's contents: the save-current control
// (or naming form), then the saved-view rows or an empty state.
func savedViewsMenuBody(props txnSavedViewsMenuProps) ui.Node {
	app := props.App
	formAtom := uistate.UseSaveViewFormOpen()
	views := app.SavedTxnViews()
	convert := baseConversionFunc(props.Rates, props.Base)

	// "Save current view…": disabled with an explanation when no filters are active.
	hasFilters := len(props.Filter.PageFilters()) > 0
	var saveControl ui.Node
	if formAtom.Get() && hasFilters {
		saveControl = ui.CreateElement(saveViewForm, saveViewFormProps{App: app, Filter: props.Filter})
	} else {
		onOpenForm := ui.UseEvent(Prevent(func() { formAtom.Set(true) }))
		if hasFilters {
			saveControl = Button(css.Class("add-item saved-views-save"), Type("button"), Attr("role", "menuitem"),
				Attr("data-testid", "saved-views-save"), OnClick(onOpenForm),
				uiw.Icon(icon.Plus, css.Class(tw.W4, tw.H4)), Text(uistate.T("savedViews.saveCurrent")))
		} else {
			saveControl = Div(css.Class("add-item saved-views-save is-disabled"),
				Attr("data-testid", "saved-views-save-disabled"), Attr("aria-disabled", "true"),
				Title(uistate.T("savedViews.saveDisabled")),
				uiw.Icon(icon.Plus, css.Class(tw.W4, tw.H4)), Text(uistate.T("savedViews.saveCurrent")))
		}
	}

	var list ui.Node
	if len(views) == 0 {
		list = P(css.Class("empty saved-views-empty"), uistate.T("savedViews.empty"))
	} else {
		rows := make([]any, 0, len(views)+1)
		rows = append(rows, css.Class("saved-views-list"))
		txns := app.Transactions()
		links := app.TxnLinks()
		rates := app.Settings().RatesIn(props.Base)
		labels := txnfilter.Labels{
			BaseCurrency: props.Base, TwoDecimals: uistate.Units(),
			Payee:  app.PayeeResolver().Resolve,
			ToBase: func(m money.Money) (money.Money, error) { return rates.Convert(m, props.Base) },
		}
		now := time.Now()
		viewIDs := make([]string, len(views))
		for i, v := range views {
			viewIDs[i] = v.ID
		}
		answers, kErr := askSavedViewAnswers(viewIDs)
		for _, v := range views {
			var count, excluded, unconverted int
			var total, alertTotal int64
			var span transactions.Span
			var anchor time.Time
			var missing []string
			found := false
			isOneAccount := false
			if kErr == nil {
				if sa, ok := answers[v.ID]; ok {
					found = true
					ans := sa.Answer
					isOneAccount = ans.Case == transactions.OneAccount
					count = ans.Count
					total = savedAnswerTotal(ans)
					alertTotal = ans.Spent.Amount.Amount
					unconverted = len(ans.Missing)
					missing = ans.Missing
					span = ans.Span
					anchor = ans.From
					if ans.Also == transactions.AlsoLeftOut {
						excluded = ans.AlsoCount
					}
				}
			}
			if !found {
				res := v.SummaryWithOptions(txns, savedtxnview.SummaryOptions{
					Labels:  labels,
					Convert: convert,
					Now:     now,
					Links:   links,
					AllRows: txns,
					Rates:   rates,
					Base:    props.Base,
				})
				_, isOneAccount = v.Criteria.SingleAccount()
				count, total, excluded, unconverted = res.Count, res.ReportableTotal, res.ExcludedCount, res.Unconverted
				if isOneAccount {
					total = res.ReportableSpent
				}
				alertTotal = total
				resolved := v.Criteria.ResolvePeriod(now)
				span, anchor = savedViewSpanAndAnchor(resolved, now)
			}
			rows = append(rows, ui.CreateElement(savedViewRow, savedViewRowProps{
				App: app, View: v, Base: props.Base, Count: count, Total: total, AlertTotal: alertTotal,
				Excluded: excluded, Unconverted: unconverted, MissingCurrencies: missing,
				PriorTotals: savedViewPriorTotals(v, txns, links, labels, rates, props.Base, convert, span, anchor, isOneAccount),
			}))
		}
		list = Div(rows...)
	}

	return Fragment(
		Div(css.Class("saved-views-head"), H3(css.Class("t-caption"), uistate.T("savedViews.title"))),
		saveControl,
		list,
	)
}

// saveViewFormProps configures the inline "name this view" form.
type saveViewFormProps struct {
	App    *appstate.App
	Filter txnfilter.Criteria
}

// saveViewForm is the inline naming form for saving the current filter as a view.
// Own component: owns its name-draft state and its save hook.
func saveViewForm(props saveViewFormProps) ui.Node {
	name := ui.UseState("")
	errMsg := ui.UseState("")
	formAtom := uistate.UseSaveViewFormOpen()
	openAtom := uistate.UseSavedViewsOpen()

	onName := ui.UseEvent(func(v string) { name.Set(v); errMsg.Set("") })
	onCancel := ui.UseEvent(Prevent(func() { formAtom.Set(false); name.Set(""); errMsg.Set("") }))
	onSave := ui.UseEvent(Prevent(func() {
		if strings.TrimSpace(name.Get()) == "" {
			errMsg.Set(uistate.T("savedViews.nameRequired"))
			return
		}
		if _, err := props.App.SaveTxnView(name.Get(), props.Filter, 0); err != nil {
			if err == savedtxnview.ErrNameTaken {
				errMsg.Set(uistate.T("savedViews.nameTaken"))
			} else {
				errMsg.Set(err.Error())
			}
			return
		}
		formAtom.Set(false)
		name.Set("")
		uistate.RequestPersist()
		uistate.BumpDataRevision()
		openAtom.Set(true)
	}))

	var errNode ui.Node = Fragment()
	if errMsg.Get() != "" {
		errNode = P(css.Class("field-error"), Attr("role", "alert"), Text(errMsg.Get()))
	}

	return Div(css.Class("saved-views-form"),
		Label(css.Class("t-caption"), Attr("for", "saved-view-name"), uistate.T("savedViews.nameLabel")),
		Input(css.Class("field"), Attr("id", "saved-view-name"), Type("text"),
			Attr("data-testid", "saved-view-name"), Placeholder(uistate.T("savedViews.namePlaceholder")), OnInput(onName), uiw.FieldValue(name.Get())),
		errNode,
		Div(css.Class("saved-views-form-actions"),
			Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "saved-view-cancel"),
				OnClick(onCancel), uistate.T("savedViews.cancel")),
			Button(css.Class("btn btn-sm btn-primary"), Type("button"), Attr("data-testid", "saved-view-save"),
				OnClick(onSave), uistate.T("savedViews.save")),
		),
	)
}

// savedViewRowProps carries one saved view plus its freshly-computed live totals.
type savedViewRowProps struct {
	App               *appstate.App
	View              savedtxnview.SavedTxnView
	Base              string
	Count             int
	Total             int64
	AlertTotal        int64
	Excluded          int
	Unconverted       int
	MissingCurrencies []string
	// PriorTotals is this view's total in each COMPLETED prior month, oldest
	// first — the baseline "usual" is measured against (WF8). Fewer than
	// watchlist.MinPeriodsForAverage entries means no baseline is claimed.
	PriorTotals []int64
}

// savedViewRow renders one saved view: name, live count + total, Apply, and a
// small action cluster (pin to dashboard, set/edit an amount alert, delete). It is
// its own component so each row owns its interactive handlers and its alert-form
// toggle state (no On* props inside a variable-length loop).
func savedViewRow(props savedViewRowProps) ui.Node {
	v := props.View
	alertOpen := ui.UseState(false)

	openAtom := uistate.UseSavedViewsOpen()
	dismissAtom := uistate.UseSavedViewThresholdDismissals()
	// Resolve the filter atom here in render — UseTxFilter is a hook and must never be
	// called inside an event handler.
	txFilterAtom := uistate.UseTxFilter()

	apply := ui.UseEvent(Prevent(func() {
		resolved := v.Criteria.ResolvePeriod(time.Now())
		next := resolved.ResetPageIfScopeChanged(txFilterAtom.Get())
		txFilterAtom.Set(next)
		uistate.PersistTxFilter(next)
		uistate.BumpDataRevision()
		openAtom.Set(false)
	}))
	pinnedID := pinnedSavedView(uistate.UseDashboard(), v.ID)
	isPinned := pinnedID != ""
	pin := ui.UseEvent(Prevent(func() {
		if pinnedID != "" {
			if !unpinSavedView(pinnedID) {
				return
			}
			uistate.PostNotice(uistate.T("savedViews.unpinned", v.Name), false)
		} else {
			if !pinSavedView(v) {
				return
			}
			uistate.PostNotice(uistate.T("savedViews.pinned", v.Name), false)
		}
		openAtom.Set(false)
	}))
	del := ui.UseEvent(Prevent(func() {
		_ = props.App.DeleteTxnView(v.ID)
		uistate.PostNotice(uistate.T("savedViews.deleted", v.Name), false)
		uistate.BumpDataRevision()
	}))
	toggleAlert := ui.UseEvent(Prevent(func() { alertOpen.Set(!alertOpen.Get()) }))

	summary := uistate.T("savedViews.rowSummary",
		fmtMoney(money.New(props.Total, props.Base)), savedViewMatches(props.Count))
	var unconverted ui.Node = Fragment()
	if props.Unconverted > 0 {
		msg := uistate.T("transactions.scopeUnconverted", props.Unconverted)
		if len(props.MissingCurrencies) > 0 {
			msg = msg + " (" + strings.Join(props.MissingCurrencies, ", ") + ")"
		}
		unconverted = Span(css.Class("saved-view-unconverted"), msg)
	}
	var excludedNote ui.Node = Fragment()
	if props.Excluded > 0 {
		excludedNote = Span(css.Class("saved-view-excluded t-caption", tw.TextDim),
			Attr("data-testid", "saved-view-excluded-"+v.ID),
			fmt.Sprintf(" (%d excluded from reports)", props.Excluded))
	}

	// WF8: the threshold was binary — crossed or not — and a binary answer
	// arrives too late to act on. This says where the total stands BEFORE it
	// crosses, so somebody watching a category still has a month to change course.
	alertAmt := props.AlertTotal
	var standing ui.Node = Fragment()
	if st := watchlist.Evaluate(alertAmt, v.Threshold); st.Signal != watchlist.SignalNone {
		key, tone := "savedViews.standingUnder", "text-up"
		switch st.Signal {
		case watchlist.SignalOver:
			key, tone = "savedViews.standingOver", "text-down"
		case watchlist.SignalNear:
			key, tone = "savedViews.standingNear", "text-warn"
		}
		remaining := st.RemainingMinor
		if remaining < 0 {
			remaining = -remaining
		}
		standing = Span(ClassStr("saved-view-standing "+tw.ColorClass(tone)),
			Attr("data-testid", "saved-view-standing-"+v.ID),
			uistate.T(key, st.PctOfTarget, fmtMoney(money.New(remaining, props.Base))))
	}

	// WF8: and what NORMAL looks like. A target is a guess somebody made once;
	// the trailing average is what they actually do, and "$135 above your usual"
	// explains a figure rather than merely flagging it. Only shown when the gap is
	// big enough to mean something — spending is lumpy, and a monitor that flags
	// every ordinary month teaches people to ignore it.
	var usual ui.Node = Fragment()
	if c, ok := watchlist.Compare(props.Total, props.PriorTotals); ok && c.Unusual() {
		key := "savedViews.usualBelow"
		delta := c.DeltaMinor
		if delta > 0 {
			key = "savedViews.usualAbove"
		} else {
			delta = -delta
		}
		usual = Span(css.Class("saved-view-usual", tw.TextDim),
			Attr("data-testid", "saved-view-usual-"+v.ID),
			uistate.T(key, fmtMoney(money.New(delta, props.Base)), c.Periods))
	}

	alertLabel := uistate.T("savedViews.setAlert")
	if v.Threshold > 0 {
		alertLabel = uistate.T("savedViews.editAlert")
	}

	// Threshold notice: shown when the live total has crossed the view's threshold
	// and this exact (view + threshold) notice hasn't been dismissed.
	var notice ui.Node = Fragment()
	if v.CrossedThreshold(alertAmt) && !dismissAtom.Get()[v.DismissalKey()] {
		key := v.DismissalKey()
		dismiss := ui.UseEvent(Prevent(func() { uistate.DismissSavedViewThreshold(dismissAtom, key) }))
		notice = Div(css.Class("saved-view-alert"), Attr("role", "status"), Attr("data-testid", "saved-view-threshold"),
			uiw.Icon(icon.Bell, css.Class("btn-tool-ico")),
			Span(uistate.T("savedViews.thresholdNotice", v.Name, fmtMoney(money.New(alertAmt, props.Base)))),
			Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "saved-view-threshold-dismiss"),
				OnClick(dismiss), uistate.T("savedViews.thresholdDismiss")),
		)
	}

	var alertForm ui.Node = Fragment()
	if alertOpen.Get() {
		alertForm = ui.CreateElement(savedViewAlertForm, savedViewAlertFormProps{App: props.App, View: v, OnClose: func() { alertOpen.Set(false) }})
	}

	return Div(css.Class("saved-view-row"), Attr("data-testid", "saved-view-row"),
		standing, usual,
		Div(css.Class("saved-view-main"),
			Button(css.Class("saved-view-apply"), Type("button"), Attr("data-testid", "saved-view-apply"),
				Attr("aria-label", uistate.T("savedViews.applyAria", v.Name)), OnClick(apply),
				Span(css.Class("saved-view-name"), Text(v.Name)),
				Span(css.Class("saved-view-summary t-caption"), Text(summary)), excludedNote, unconverted),
			Div(css.Class("saved-view-actions"),
				Button(ClassStr(func() string {
					if isPinned {
						return "btn btn-icon is-active"
					}
					return "btn btn-icon"
				}()), Type("button"), Attr("data-testid", "saved-view-pin"),
					Attr("aria-pressed", ariaBool(isPinned)),
					Attr("aria-label", func() string {
						if isPinned {
							return "Unpin from dashboard"
						}
						return uistate.T("savedViews.pin")
					}()),
					Title(func() string {
						if isPinned {
							return "Unpin from dashboard"
						}
						return uistate.T("savedViews.pin")
					}()),
					OnClick(pin), uiw.Icon(icon.Dashboard, css.Class(tw.W4, tw.H4))),
				Button(css.Class("btn btn-icon"), Type("button"), Attr("data-testid", "saved-view-alert-toggle"),
					Attr("aria-label", alertLabel), Title(alertLabel),
					OnClick(toggleAlert), uiw.Icon(icon.Bell, css.Class(tw.W4, tw.H4))),
				Button(css.Class("btn btn-icon"), Type("button"), Attr("data-testid", "saved-view-delete"),
					Attr("aria-label", uistate.T("savedViews.delete")), Title(uistate.T("savedViews.delete")),
					OnClick(del), uiw.Icon(icon.Close, css.Class(tw.W4, tw.H4))),
			),
		),
		notice,
		alertForm,
	)
}

// savedViewAlertFormProps configures the per-row amount-threshold form.
type savedViewAlertFormProps struct {
	App     *appstate.App
	View    savedtxnview.SavedTxnView
	OnClose func()
}

// savedViewAlertForm sets or clears a view's amount threshold (major units). A
// blank value clears the alert. Own component: owns its draft + save hook.
func savedViewAlertForm(props savedViewAlertFormProps) ui.Node {
	base := "USD"
	if props.App != nil && props.App.Settings().BaseCurrency != "" {
		base = props.App.Settings().BaseCurrency
	}
	dec := currency.Decimals(base)
	initial := ""
	if props.View.Threshold > 0 {
		initial = money.FormatMinor(props.View.Threshold, dec)
	}
	val := ui.UseState(initial)
	errMsg := ui.UseState("")

	onVal := ui.UseEvent(func(v string) { val.Set(v); errMsg.Set("") })
	onSave := ui.UseEvent(Prevent(func() {
		var minor int64
		if s := strings.TrimSpace(val.Get()); s != "" {
			parsed, err := money.ParseMinor(s, dec)
			if err != nil || parsed < 0 {
				errMsg.Set(uistate.T("savedViews.thresholdPlaceholder"))
				return
			}
			minor = parsed
		}
		nv := props.View
		nv.Threshold = minor
		if err := props.App.UpdateTxnView(nv); err != nil {
			errMsg.Set(err.Error())
			return
		}
		uistate.RequestPersist()
		uistate.BumpDataRevision()
		props.OnClose()
	}))
	onCancel := ui.UseEvent(Prevent(func() { props.OnClose() }))

	var errNode ui.Node = Fragment()
	if errMsg.Get() != "" {
		errNode = P(css.Class("field-error"), Attr("role", "alert"), Text(errMsg.Get()))
	}

	return Div(css.Class("saved-view-alert-form"),
		Label(css.Class("t-caption"), uistate.T("savedViews.thresholdLabel")),
		Input(css.Class("field"), Type("text"), Attr("data-testid", "saved-view-threshold-input"),
			Placeholder(uistate.T("savedViews.thresholdPlaceholder")), OnInput(onVal), uiw.FieldValue(val.Get())),
		errNode,
		Div(css.Class("saved-views-form-actions"),
			Button(css.Class("btn btn-sm"), Type("button"), OnClick(onCancel), uistate.T("savedViews.cancel")),
			Button(css.Class("btn btn-sm btn-primary"), Type("button"), Attr("data-testid", "saved-view-threshold-save"),
				OnClick(onSave), uistate.T("savedViews.save")),
		),
	)
}

// pinnedSavedView returns the dashboard tile that shows a saved view, or "" when none does (#270).
func pinnedSavedView(arrangement dashboard.Arrangement, viewID string) string {
	for _, tile := range arrangement.Tiles {
		spec := arrangement.Specs[tile.ID]
		if spec.NativeID == savedViewNativeID && spec.Settings[savedViewSettingsKey] == viewID {
			return tile.ID
		}
	}
	return ""
}

// unpinSavedView removes a pinned saved view from the dashboard (#270).
func unpinSavedView(tileID string) bool {
	return uistate.ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (kernel.Receipt, error) {
		return api.RemoveTile(ctx, tileID)
	})
}

// pinSavedView puts a saved view on the dashboard as a tile that shows its total and count.
func pinSavedView(v savedtxnview.SavedTxnView) bool {
	tileID := userSpecPrefix + kernel.NewID()
	return uistate.ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (kernel.Receipt, error) {
		return api.AddTile(ctx, dashboard.NewTile{ID: tileID, Width: 2, Height: 1, Spec: &domain.WidgetSpec{
			SchemaVersion: domain.WidgetSpecVersion, ID: tileID, Kind: domain.KindNative, Title: v.Name,
			NativeID: savedViewNativeID, Settings: map[string]string{savedViewSettingsKey: v.ID},
		}})
	})
}

// savedViewTileProps configures a pinned saved-view dashboard tile.
type savedViewTileProps struct {
	App    *appstate.App
	Txns   []domain.Transaction
	Rates  currency.Rates
	Base   string
	ViewID string
	SpecID string
	// Preview marks a non-interactive render (Studio live preview): the tile drops
	// its drag/resize/gear affordances, matching every other dashboard widget.
	Preview bool
}

// savedViewPinnedTile renders a pinned saved view on the dashboard: the view's
// name, its live total, and match count, as one click-through card that applies
// the view's criteria and navigates to /transactions. A view that has since been
// deleted renders a gentle "unavailable" state rather than crashing.
func savedViewPinnedTile(props savedViewTileProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	nav := router.UseNavigate()

	v, ok := props.App.SavedTxnView(props.ViewID)
	if !ok {
		return uiw.Widget(uiw.WidgetProps{
			ID: props.SpecID, Title: uistate.T("savedViews.title"),
			Draggable: !props.Preview, Resizable: !props.Preview, Preview: props.Preview,
			Body: P(css.Class("empty"), uistate.T("savedViews.empty")),
		})
	}

	var count, unconvertedCount int
	var total int64
	var missing []string
	if answers, err := askSavedViewAnswers([]string{props.ViewID}); err == nil {
		if sa, ok := answers[props.ViewID]; ok {
			count = sa.Answer.Count
			total = savedAnswerTotal(sa.Answer)
			unconvertedCount = len(sa.Answer.Missing)
			missing = sa.Answer.Missing
		}
	} else {
		var links []domain.TxnLink
		if props.App != nil {
			links = props.App.TxnLinks()
		}
		res := v.SummaryWithOptions(props.Txns, savedtxnview.SummaryOptions{
			Labels: txnfilter.Labels{
				BaseCurrency: props.Base,
				TwoDecimals:  uistate.Units(),
				ToBase:       func(m money.Money) (money.Money, error) { return props.Rates.Convert(m, props.Base) },
			},
			Convert: baseConversionFunc(props.Rates, props.Base),
			Now:     time.Now(),
			Links:   links,
			AllRows: props.Txns,
			Rates:   props.Rates,
			Base:    props.Base,
		})
		count, total, unconvertedCount = res.Count, res.ReportableTotal, res.Unconverted
	}
	// Resolve the filter atom in render — UseTxFilter is a hook; the handler only
	// reads/sets the captured atom.
	txFilterAtom := uistate.UseTxFilter()
	go2 := ui.UseEvent(Prevent(func() {
		resolved := v.Criteria.ResolvePeriod(time.Now())
		next := resolved.ResetPageIfScopeChanged(txFilterAtom.Get())
		txFilterAtom.Set(next)
		uistate.PersistTxFilter(next)
		uistate.BumpDataRevision()
		nav.Navigate(uistate.RoutePath("/transactions"))
	}))

	// The tile is one click-through card: an eyebrow that names it as a saved view
	// (with the filter icon for identity), the live total as the hero figure, the
	// match count, and an "Open" affordance that reads as tappable.
	return uiw.Widget(uiw.WidgetProps{
		ID: props.SpecID, Title: v.Name,
		Draggable: !props.Preview, Resizable: !props.Preview, Preview: props.Preview,
		BodyClass: tw.Fold(tw.Flex, tw.FlexCol, tw.MinH0),
		Body: Button(css.Class("saved-view-tile"), Type("button"), Attr("data-testid", "saved-view-tile"),
			Attr("aria-label", uistate.T("savedViews.applyAria", v.Name)), OnClick(go2),
			Div(css.Class("saved-view-tile-eyebrow"),
				uiw.Icon(icon.List, css.Class("saved-view-tile-ico")),
				Span(Text(uistate.T("savedViews.eyebrow")))),
			Div(css.Class("saved-view-tile-body"),
				Div(css.Class("saved-view-tile-figs"),
					Span(css.Class("saved-view-tile-total"), Text(fmtMoney(money.New(total, props.Base)))),
					Span(css.Class("saved-view-tile-sub"), Text(savedViewMatches(count)))),
				If(unconvertedCount > 0, Span(css.Class("saved-view-unconverted"),
					func() string {
						msg := uistate.T("transactions.scopeUnconverted", unconvertedCount)
						if len(missing) > 0 {
							return msg + " (" + strings.Join(missing, ", ") + ")"
						}
						return msg
					}())),
				Span(css.Class("saved-view-tile-go"),
					Span(Text(uistate.T("savedViews.open"))),
					uiw.Icon(icon.ChevronRight, css.Class("saved-view-tile-go-ico")))),
		),
	})
}

// savedViewMatches returns the correctly pluralized match-count phrase for a saved
// view ("1 match" / "N matches") — the generic plural() helper mangles "match".
func savedViewMatches(n int) string {
	if n == 1 {
		return uistate.T("savedViews.matchesOne")
	}
	return uistate.T("savedViews.matchesMany", n)
}

func savedViewSpanAndAnchor(resolved txnfilter.Criteria, now time.Time) (transactions.Span, time.Time) {
	if resolved.From == "" && resolved.To == "" {
		return transactions.Always, time.Time{}
	}
	from, err := dateutil.ParseDate(resolved.From)
	if err != nil {
		return transactions.Between, time.Time{}
	}
	to, err := dateutil.ParseDate(resolved.To)
	if err != nil {
		return transactions.Between, time.Time{}
	}
	start := dateutil.MonthStart(from)
	if !from.Equal(start) || !to.Equal(start.AddDate(0, 1, -1)) {
		return transactions.Between, time.Time{}
	}
	if start.Equal(dateutil.MonthStart(now)) {
		return transactions.SoFar, start
	}
	return transactions.OneMonth, start
}

// savedViewPriorTotals is this view's total in each COMPLETED prior month,
// oldest first (WF8). Only single-month views have a monthly baseline (#556).
//
// Completed months only, and the current one excluded. Comparing a half-finished
// month against full ones would report every household as spending less than
// usual until the 28th, which is the most reliable way to make a monitor useless.
func savedViewPriorTotals(v savedtxnview.SavedTxnView, txns []domain.Transaction,
	links []domain.TxnLink, labels txnfilter.Labels, rates currency.Rates, base string,
	convert savedtxnview.ConversionFunc, span transactions.Span, anchor time.Time, isOneAccount bool) []int64 {

	if (span != transactions.OneMonth && span != transactions.SoFar) || anchor.IsZero() {
		return nil
	}
	const months = 6
	thisMonth := time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, anchor.Location())

	out := make([]int64, 0, months)
	for i := months; i >= 1; i-- {
		from := dateutil.AddMonths(thisMonth, -i)
		to := dateutil.AddMonths(thisMonth, -i+1)
		window := make([]domain.Transaction, 0, len(txns)/8)
		for _, t := range txns {
			if !t.Date.Before(from) && t.Date.Before(to) {
				window = append(window, t)
			}
		}
		if len(window) == 0 {
			// A month with no transactions at all is a gap in the record, not a
			// month of zero spending — including it would drag every average down.
			continue
		}
		mv := v
		mv.Criteria.PeriodPreset = txnfilter.PeriodCustom
		mv.Criteria.From = from.Format("2006-01-02")
		mv.Criteria.To = to.AddDate(0, 0, -1).Format("2006-01-02")
		res := mv.SummaryWithOptions(window, savedtxnview.SummaryOptions{
			Labels:  labels,
			Convert: convert,
			Links:   links,
			AllRows: txns,
			Rates:   rates,
			Base:    base,
		})
		if res.Unconverted > 0 {
			// A partial month is not a useful baseline for a base-currency total.
			continue
		}
		if isOneAccount {
			out = append(out, res.ReportableSpent)
		} else {
			out = append(out, res.ReportableTotal)
		}
	}
	return out
}
