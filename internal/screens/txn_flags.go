// SPDX-License-Identifier: MIT

//go:build js && wasm

// Per-charge flags on the ledger row: a likely duplicate (SM-8) and a charge that
// is unusually large for its category (SM-10).
//
// Both detectors already exist and are tested — dedupe.FindDuplicates behind
// SMART-T2, and the SMART-T6 engine — and both already surface on the /smart hub.
// What they could not do is tell you about the row you are looking at, which is
// the whole point of an item-scoped affordance: a duplicate you notice while
// scanning the ledger costs one click to resolve, and the same duplicate found on
// a hub costs a hunt back through the ledger to find it again.
//
// The flags render as a compact chip in the row rather than as a block under it.
// A ledger row lives in a table; a full-width aside beneath one means a colspan
// row, which breaks the row-per-record rhythm the whole page is scanned by.
package screens

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/smartengine"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// The catalog codes behind the two flags. Both are Free engines that already
// ship, so there is no new free/AI pairing to introduce here.
const (
	dupeFlagCode  = "SMART-T2"
	spikeFlagCode = "SMART-U1"
)

// txnRowFlags is the per-render index the table hands to its rows: which charges
// are part of a duplicate group, and which are spikes (with the engine's own
// sentence). Computing it ONCE per render is the point — resolving either
// question per row would re-scan the ledger for every row on screen.
type txnRowFlags struct {
	// Duplicate holds the ids of charges that share a signature with another.
	Duplicate map[string]bool
	// Spike maps a charge id to the detector's reason sentence.
	Spike map[string]string
}

// Any reports whether the index found anything at all, so the caller can skip
// threading it through the row props when there is nothing to show.
func (f txnRowFlags) Any() bool { return len(f.Duplicate) > 0 || len(f.Spike) > 0 }

// buildTxnRowFlags computes the flag index for the current ledger. Each half is
// gated on its own feature: a user who wants duplicate detection and not spike
// alerts pays for neither the other scan nor the other chip.
//
// The density gate is applied by the CALLER's chip, not here — the index is also
// what decides whether the props are worth threading at all, and recomputing it
// on a density change would be wasted work either way.
func buildTxnRowFlags(app *appstate.App, settings smart.Settings, weekStart time.Weekday) txnRowFlags {
	defer txnPerfStart("flag-recompute")()
	if app == nil {
		return txnRowFlags{}
	}
	work := newTxnFlagsWork(txnFlagsInput(app, weekStart), settings)
	for !work.step() {
	}
	return work.value
}

// txnFlagsInput gathers only the data consumed by Unusual. Other Smart-page
// inputs (tasks, cancellations and paid occurrences) are irrelevant to row flags.
// Read directly from this App to avoid cross-store reuse at equal revisions.
func txnFlagsInput(app *appstate.App, weekStart time.Weekday) smartengine.Input {
	settings := app.Settings()
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	return smartengine.Input{
		Ledger: budgetLedgerForApp(app), Now: time.Now(), Base: base, WeekStart: weekStart,
		Rates:    currency.Rates{Base: base, Rates: settings.FXRates},
		Accounts: app.Accounts(), Transactions: app.Transactions(), Categories: app.Categories(),
		Budgets: app.Budgets(), Goals: app.Goals(), Recurring: app.Recurring()}
}

// txnFlagsWork uses the duplicate detector's canonical key and the complete
// cooperative Unusual adapter. Nothing partial escapes while either is working.
type txnFlagsWork struct {
	input    smartengine.Input
	settings smart.Settings
	unusual  *smartengine.UnusualJob
	first    map[string]string
	position int
	value    txnRowFlags
	done     bool
}

func newTxnFlagsWork(input smartengine.Input, settings smart.Settings) *txnFlagsWork {
	w := &txnFlagsWork{input: input, settings: settings}
	if settings.IsEnabled(dupeFlagCode) && !settings.IsMuted(dupeFlagCode) {
		w.first = map[string]string{}
		w.value.Duplicate = map[string]bool{}
	} else {
		w.position = len(input.Transactions)
	}
	if settings.IsEnabled(spikeFlagCode) && !settings.IsMuted(spikeFlagCode) {
		w.unusual = smartengine.NewUnusualJob(input)
	}
	return w
}

func (w *txnFlagsWork) step() bool {
	if w.done {
		return true
	}
	if w.position < len(w.input.Transactions) {
		end := min(w.position+8, len(w.input.Transactions))
		for ; w.position < end; w.position++ {
			row := w.input.Transactions[w.position]
			if row.IsTransfer() {
				continue
			}
			key := dedupe.Key(row)
			if first, ok := w.first[key]; ok {
				w.value.Duplicate[first] = true
				w.value.Duplicate[row.ID] = true
			} else {
				w.first[key] = row.ID
			}
		}
		return false
	}
	if w.unusual != nil {
		if !w.unusual.Step(8) {
			return false
		}
		w.value.Spike = map[string]string{}
		for _, ins := range w.unusual.ActiveInsights(w.settings) {
			if ins.Feature == spikeFlagCode && ins.Action != nil && ins.Action.RelatedID != "" {
				w.value.Spike[ins.Action.RelatedID] = ins.Detail
			}
		}
	}
	w.done = true
	return true
}

func txnFlagEngineSettings(settings smart.Settings) smart.Settings {
	// Do not mutate the persisted settings' maps through a value copy.
	enabled := settings.IsEnabled(spikeFlagCode)
	settings.Enabled = map[string]bool{spikeFlagCode: enabled}
	settings.ExplicitOff = map[string]bool{spikeFlagCode: !enabled}
	for _, feature := range smart.Catalog() {
		if feature.Code != spikeFlagCode {
			settings.ExplicitOff[feature.Code] = true
		}
	}
	return settings
}

// txnFlagChipProps carries one row's flags.
type txnFlagChipProps struct {
	TxnID string
	// Duplicate marks a charge sharing a signature with another.
	Duplicate bool
	// SpikeWhy is the spike detector's reason, or "" when the row is not a spike.
	SpikeWhy string
}

type txnBadgePriority uint8

const (
	txnBadgeNone txnBadgePriority = iota
	txnBadgeSpike
	txnBadgeReview
	txnBadgeDuplicate
)

func txnDescriptionBadge(duplicate, review, spike bool) txnBadgePriority {
	switch {
	case duplicate:
		return txnBadgeDuplicate
	case review:
		return txnBadgeReview
	case spike:
		return txnBadgeSpike
	default:
		return txnBadgeNone
	}
}

func txnRowInfoText(openFollowUps, followUpTotal, receipts int, hasNote bool) string {
	var items []string
	if followUpTotal > 0 {
		key := "uxt5.openFollowUps"
		if openFollowUps == 1 {
			key = "uxt5.openFollowUp"
		}
		items = append(items, uistate.T(key, openFollowUps))
	}
	if receipts > 0 {
		key := "uxt5.receipts"
		if receipts == 1 {
			key = "uxt5.receipt"
		}
		items = append(items, uistate.T(key, receipts))
	}
	if hasNote {
		items = append(items, uistate.T("uxt5.hasNote"))
	}
	return strings.Join(items, ". ")
}

func appendTxnInfo(current, item string) string {
	if strings.TrimSpace(item) == "" {
		return current
	}
	if current == "" {
		return item
	}
	return current + ". " + item
}

func txnCategoryTooltip(txn domain.Transaction, counterparty string) string {
	if txn.HasSplits() {
		_, tooltip := splitCellLabel(txn)
		return tooltip
	}
	if txn.IsTransfer() {
		props := txnFrameRowProps{IsTransfer: true, TransferWith: counterparty, AmountMoney: txn.Amount}
		return uistate.T(transferCategoryKey(props), counterparty)
	}
	return ""
}

func txnRowFlashKey(txn domain.Transaction) string {
	encoded, err := json.Marshal(txn)
	if err != nil {
		return txn.ID
	}
	digest := sha256.Sum256(encoded)
	return txn.ID + ":" + hex.EncodeToString(digest[:])
}

type txnRowInfoProps struct {
	Text         string
	HasReceipt   bool
	HasFollowUps bool
	HasSplits    bool
	HasAutoRule  bool
	FollowUps    []followUpItem
	OnReceipt    func()
	OnFollowUps  func()
	OnEditSplit  func()
	OnViewRules  func()
}

// txnRowInfo is the row's info button. Any extra detail for the row (follow-ups, the receipt, the
// automatic category note) opens in one popover from this button, so the row itself stays one line.
// A row with only a receipt and no other detail opens the receipt directly.
func txnRowInfo(props txnRowInfoProps) ui.Node {
	open := ui.UseState(false)
	popoverID := ui.UseId()
	hasDetail := props.HasFollowUps || strings.TrimSpace(props.Text) != ""
	toggle := ui.UseEvent(Prevent(func() {
		if hasDetail {
			open.Set(!open.Get())
			return
		}
		if props.HasReceipt && props.OnReceipt != nil {
			props.OnReceipt()
		}
	}))
	viewReceipt := ui.UseEvent(Prevent(func() {
		open.Set(false)
		if props.OnReceipt != nil {
			props.OnReceipt()
		}
	}))
	openFollowUps := ui.UseEvent(Prevent(func() {
		open.Set(false)
		if props.OnFollowUps != nil {
			props.OnFollowUps()
		}
	}))
	editSplit := ui.UseEvent(Prevent(func() {
		open.Set(false)
		if props.OnEditSplit != nil {
			props.OnEditSplit()
		}
	}))
	viewRules := ui.UseEvent(Prevent(func() {
		open.Set(false)
		if props.OnViewRules != nil {
			props.OnViewRules()
		}
	}))
	closePopover := func() { open.Set(false) }
	// Handler options register hooks, so this one sits ahead of the early return.
	toggleClick := OnClick(toggle)
	if !props.HasReceipt && !hasDetail {
		return Fragment()
	}
	hasPopup := "false"
	if hasDetail {
		hasPopup = "true"
	}
	popover := uiw.Overlay(uiw.OverlayProps{
		Open: open.Get(), Kind: uiw.OverlayPopover,
		Label: uistate.T("uxt5.info", props.Text), AnchorID: popoverID,
		OnClose: closePopover,
		TestID:  "txn-row-info-popover",
		Body:    txnRowInfoPreview(props, viewReceipt, openFollowUps, editSplit, viewRules),
	})
	return Div(css.Class("txn-row-info-wrap"),
		Button(css.Class("txn-row-info"), ID(popoverID), Type("button"),
			Attr("data-testid", "txn-row-info"), Attr("aria-label", uistate.T("uxt5.info", props.Text)),
			Attr("aria-haspopup", hasPopup),
			Attr("aria-expanded", ariaBool(open.Get())), Title(props.Text), toggleClick, "i"),
		popover,
	)
}

// txnRowInfoPreview shows the row's detail: its open to-dos, each with its check-off, or the plain
// note line when there are none. The exits follow: to the To-do page, and to the receipt when the
// row has one.
func txnRowInfoPreview(props txnRowInfoProps, viewReceipt, openFollowUps, editSplit, viewRules ui.Handler) ui.Node {
	const maxShown = 5
	// Handler options register hooks, so they sit at a fixed position ahead of every branch.
	viewReceiptClick, openFollowUpsClick, editSplitClick, viewRulesClick := OnClick(viewReceipt), OnClick(openFollowUps), OnClick(editSplit), OnClick(viewRules)
	kids := []any{css.Class("txn-row-info-popover"), Attr("data-testid", "txn-row-info-preview")}
	if !props.HasFollowUps {
		if strings.TrimSpace(props.Text) != "" {
			kids = append(kids, Div(css.Class("txn-row-info-line"), props.Text))
		}
	} else {
		open := 0
		for _, it := range props.FollowUps {
			if it.Done {
				continue
			}
			open++
			if open <= maxShown {
				kids = append(kids, ui.CreateElement(txnFollowUpItem, txnFollowUpItemProps{ID: it.ID, Title: it.Title, Done: it.Done, Due: it.Due}))
			}
		}
		if open == 0 {
			kids = append(kids, uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutOK, Body: Span(uistate.T("transactions.followUpsAllDone"))}))
		} else if open > maxShown {
			kids = append(kids, Div(css.Class("txnfu-more"), uistate.T("transactions.followUpsMore", open-maxShown)))
		}
	}
	exits := []any{css.Class("txnfu-pop-foot")}
	if props.HasFollowUps {
		exits = append(exits, Button(css.Class("btn btn-tool"), Type("button"), Attr("data-testid", "txn-info-followups"), openFollowUpsClick, uistate.T("uxt5.openFollowUpsAction")))
	}
	if props.HasSplits && props.OnEditSplit != nil {
		exits = append(exits, Button(css.Class("btn btn-tool"), Type("button"), Attr("data-testid", "txn-info-edit-split"), editSplitClick, uistate.T("splitEditor.edit")))
	}
	if props.HasReceipt {
		exits = append(exits, Button(css.Class("btn btn-tool"), Type("button"), Attr("data-testid", "txn-info-receipt"), viewReceiptClick, uistate.T("uxt5.viewReceipt")))
	}
	if props.HasAutoRule && props.OnViewRules != nil {
		exits = append(exits, Button(css.Class("btn btn-tool"), Type("button"), Attr("data-testid", "txn-info-rules"), viewRulesClick, uistate.T("uxt5.viewRules")))
	}
	if len(exits) > 1 {
		kids = append(kids, Div(exits...))
	}
	return Div(kids...)
}

// txnFlagChip renders the row's strongest flag as a compact chip. Its own
// component: it owns a click hook and renders inside the table's row loop.
//
// Only ONE chip renders even when both flags are set. A duplicate outranks a
// spike, because a duplicate is a data error with a concrete fix while a spike is
// an observation — and two warning chips on one row halve the weight of both.
func txnFlagChip(props txnFlagChipProps) ui.Node {
	dupOpen := uistate.UseDuplicatesModalOpen()
	spikeOpen := ui.UseState(false)
	spikeAnchorID := ui.UseId()

	openTxn := ui.UseEvent(Prevent(func() {
		spikeOpen.Set(false)
		uistate.SetTxnEdit(props.TxnID)
	}))
	toggleSpike := ui.UseEvent(Prevent(func() { spikeOpen.Set(!spikeOpen.Get()) }))
	openTxnClick := OnClick(openTxn)
	toggleSpikeClick := OnClick(toggleSpike)

	settings := uistate.LoadSmartSettings()
	if !settings.DensityOrDefault().Shows(smart.AffordanceBadge) {
		return Fragment()
	}

	if props.Duplicate {
		return ui.CreateElement(txnMark, txnMarkProps{
			TestID: "txn-flag-dupe", Label: uistate.T("sm8.hint") + ": " + uistate.T("sm8.chip"),
			Content: Span(css.Class("txn-flag is-dupe", tw.InlineFlex, tw.ItemsCenter, tw.Gap15),
				uiw.Icon(icon.Copy, css.Class(tw.ShrinkO, tw.W3, tw.H3)),
				Span(uistate.T("sm8.chip"))),
			Detail: uistate.T("sm8.detail"), CTA: uistate.T("txnmark.dupCTA"), OnCTA: func() { dupOpen.Set(true) },
		})
	}
	if props.SpikeWhy != "" {
		return Fragment(
			Button(css.Class("txn-flag is-spike", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), ID(spikeAnchorID), Type("button"),
				Attr("data-testid", "txn-flag-spike"),
				Attr("aria-label", uistate.T("txnflag.showEvidence")),
				Attr("aria-haspopup", "true"), Attr("aria-expanded", ariaBool(spikeOpen.Get())),
				toggleSpikeClick,
				uiw.Icon(icon.TrendingUp, css.Class(tw.ShrinkO, tw.W3, tw.H3)),
				Span(uistate.T("sm10.chip"))),
			uiw.Overlay(uiw.OverlayProps{
				Open: spikeOpen.Get(), Kind: uiw.OverlayPopover,
				Title: uistate.T("txnflag.evidenceTitle"), AnchorID: spikeAnchorID,
				OnClose: func() { spikeOpen.Set(false) },
				TestID:  "txn-spike-evidence",
				Body:    txnSpikeEvidence(props.SpikeWhy),
				Footer:  Button(css.Class("btn btn-tool"), Type("button"), openTxnClick, uistate.T("txnflag.openTransaction")),
			}),
		)
	}
	return Fragment()
}

func txnSpikeEvidence(why string) ui.Node {
	parts := strings.Split(why, ";")
	items := make([]any, 0, len(parts)-1)
	for _, part := range parts[1:] {
		if fact := strings.TrimSpace(part); fact != "" {
			items = append(items, Li(fact))
		}
	}
	return Div(css.Class("txn-spike-evidence"),
		P(css.Class("txn-spike-evidence-lead"), strings.TrimSpace(parts[0])),
		If(len(items) > 0, Ul(css.Class("txn-spike-evidence-facts"), items)),
	)
}

// txnRowClearedGlyph marks a cleared row with a check glyph beside its description. The glyph is
// named for assistive technology and in its tooltip, so the state needs no line of text.
func txnRowClearedGlyph() ui.Node {
	return Span(css.Class("txn-row-glyph txn-row-glyph-cleared"), Attr("data-testid", "txn-row-cleared"),
		Attr("role", "img"), Attr("aria-label", uistate.T("uxt5.cleared")), Title(uistate.T("uxt5.cleared")),
		uiw.Icon(icon.Check, css.Class(tw.ShrinkO, tw.W4, tw.H4)))
}

type txnRowNoteProps struct {
	Note   string
	OnEdit func()
}

// txnRowNote is the note mark. Its popover shows the note text and the call to action that opens
// the transaction's editor, where the note is written.
func txnRowNote(props txnRowNoteProps) ui.Node {
	return ui.CreateElement(txnMark, txnMarkProps{
		TestID: "txn-note", Label: uistate.T("uxt5.hasNote"),
		Content: uiw.Icon(icon.FileText, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
		Detail:  uistate.T("txnmark.noteDetail"),
		Body:    Div(css.Class("txn-mark-note"), Attr("data-testid", "txn-row-note"), props.Note),
		CTA:     uistate.T("txnmark.editCTA"), OnCTA: props.OnEdit,
	})
}
