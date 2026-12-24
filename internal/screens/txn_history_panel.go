// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// txnHistoryTimeframeKV persists the popover's chosen timeframe window (feedback
// #7) so it holds across reopens. Empty/"all" means no window (show everything).
const txnHistoryTimeframeKV = "txnhist.timeframe"

// txnHistoryTimeframe reads the persisted timeframe as a day count (0 = all time).
func txnHistoryTimeframe() int {
	switch uistate.KVGet(txnHistoryTimeframeKV) {
	case "90":
		return 90
	case "30":
		return 30
	case "7":
		return 7
	}
	return 0
}

// TxnHistoryPanelProps configures the per-transaction history panel (#63).
type TxnHistoryPanelProps struct {
	TxnID string
}

// TxnHistoryPanel lists every change to one transaction, newest first, as the kernel's activity area
// has them: edits with what was there before, rules, imports and removals. Changes to many
// transactions at once that an earlier version recorded do not name them, so they are missing.
func TxnHistoryPanel(props TxnHistoryPanelProps) ui.Node {
	return ui.CreateElement(txnHistoryPanel, props)
}

func txnHistoryPanel(props TxnHistoryPanelProps) ui.Node {
	// Register state before the not-ready exit so a later app initialization does
	// not change this component's hook order.
	tf := ui.UseState(txnHistoryTimeframe())
	app := appstate.Default
	onFollowUp := ui.UseEvent(func() {
		merchant := ""
		if app != nil {
			if t, ok := app.TransactionByID(props.TxnID); ok {
				merchant = firstNonEmpty(t.Payee, t.Desc)
			}
		}
		uistate.SetTaskAddSeed(uistate.TaskAddSeed{
			Title:    uistate.T("transactions.followUpTaskTitle", merchant),
			LinkType: string(domain.RelatedTransaction), LinkID: props.TxnID,
		})
		uistate.SetAddTarget("task")
	})
	followUpBtn := Div(css.Class(tw.Flex, tw.JustifyEnd, tw.Mb2),
		Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "txn-history-followup"),
			OnClick(onFollowUp), uistate.T("transactions.followUpTask")))
	if app == nil {
		return uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutWarn, Body: Span(uistate.T("common.notReady"))})
	}
	// Configurable timeframe (feedback #7): the history can be scoped to a recent
	// window instead of always showing everything. Persisted so it holds across reopens.
	setTf := func(days int) {
		v := "all"
		if days > 0 {
			v = strconv.Itoa(days)
		}
		uistate.KVSet(txnHistoryTimeframeKV, v)
		uistate.RequestPersist()
		tf.Set(days)
	}

	days := tf.Get()
	mine, err := txnHistory(props.TxnID, days)
	if err != nil {
		return uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutWarn, Body: Span(uistate.T("activity.unreadable"))})
	}

	// Timeframe selector — each option is its own child component so its click hook
	// stays at a stable render position (not inside a loop).
	tfControl := Div(css.Class("txnhist-tf", tw.Flex, tw.ItemsCenter, tw.Gap2, tw.FlexWrap, tw.Mb2),
		Span(css.Class("t-caption", tw.TextDim), uistate.T("txnhistory.timeframe")),
		ui.CreateElement(txnHistTfButton, txnHistTfProps{Label: uistate.T("txnhistory.tfAll"), Days: 0, Selected: days == 0, OnPick: setTf}),
		ui.CreateElement(txnHistTfButton, txnHistTfProps{Label: uistate.T("txnhistory.tf90"), Days: 90, Selected: days == 90, OnPick: setTf}),
		ui.CreateElement(txnHistTfButton, txnHistTfProps{Label: uistate.T("txnhistory.tf30"), Days: 30, Selected: days == 30, OnPick: setTf}),
		ui.CreateElement(txnHistTfButton, txnHistTfProps{Label: uistate.T("txnhistory.tf7"), Days: 7, Selected: days == 7, OnPick: setTf}),
	)

	if len(mine) == 0 {
		emptyKey := "txnhistory.empty"
		if days > 0 {
			emptyKey = "txnhistory.emptyForWindow"
		}
		return Div(css.Class("modal-scroll"), Attr("data-testid", "txn-history-panel"),
			followUpBtn,
			tfControl,
			P(css.Class("muted"), Attr("data-testid", "txn-history-empty"), uistate.T(emptyKey)),
		)
	}

	rows := make([]ui.Node, len(mine))
	for i, entry := range mine {
		change := entry.Change
		details := make([]ui.Node, len(entry.Fields))
		for j, field := range entry.Fields {
			details[j] = P(css.Class("muted", tw.FontXS), Attr("data-testid", "txn-history-diff"), txnHistoryChange(field))
		}
		when := uistate.T("activity.dayUndated")
		switch {
		case !change.At.IsZero():
			when = uistate.LoadPrefs().FormatDate(change.At) + " " + change.At.Format("3:04 PM")
		case !change.Day.IsZero():
			when = uistate.LoadPrefs().FormatDate(change.Day)
		}
		rows[i] = Div(css.Class("row", "txn-history-entry"), Attr("data-testid", "txn-history-entry"),
			Div(css.Class(tw.Flex, tw.JustifyBetween, tw.Gap2),
				Span(activityTitle(change)),
				Span(css.Class(tw.TextFaint, tw.FontXS, tw.ShrinkO), when)),
			P(css.Class(tw.TextFaint, tw.FontXS), activityWho(change)),
			Div(details),
			If(entry.OtherFields > 0, P(css.Class("muted", tw.FontXS), uistate.T("activity.moreChanges", entry.OtherFields))),
		)
	}
	return Div(css.Class("modal-scroll", "txn-history-panel"), Attr("data-testid", "txn-history-panel"),
		followUpBtn,
		tfControl,
		P(css.Class("muted", tw.FontXS), uistate.T("txnhistory.scopeNote")),
		Div(css.Class("rows", "txn-history-timeline"), rows),
	)
}

// txnHistoryMost is far more than the changes one transaction goes through.
const txnHistoryMost = 1000

// txnHistory returns the changes to a transaction within the last days, newest first, with all their
// details. 0 days are all of them.
func txnHistory(txnID string, days int) ([]activity.Details, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return nil, err
	}
	page, err := host.Activity.Page(context.Background(), activity.View{
		Record: activity.Ref{Kind: activity.Transaction, ID: txnID}, Days: days, Limit: txnHistoryMost,
	})
	if err != nil {
		return nil, err
	}
	var out []activity.Details
	for _, day := range page.Days {
		for _, change := range day.Changes {
			details, err := host.Activity.Change(context.Background(), change.ID)
			if err != nil {
				return nil, err
			}
			for _, item := range details.Records {
				if item.Kind == activity.Transaction && item.ID == txnID { // the change was about another record
					details.Fields, details.OtherFields = item.Fields, 0
				}
			}
			out = append(out, details)
		}
	}
	return out, nil
}

// txnHistoryChange writes one detail before and after.
func txnHistoryChange(field activity.Field) string {
	return activityFieldName(field.Key) + ": " + activityValue(field.Key, field.Before) + " → " + activityValue(field.Key, field.Now)
}

// txnHistTfProps configures one timeframe-filter option in the history popover.
type txnHistTfProps struct {
	Label    string
	Days     int // 0 = all time
	Selected bool
	OnPick   func(days int)
}

// txnHistTfButton is its own component so each option's click hook stays at a
// stable render position (the On*-in-loop gotcha).
func txnHistTfButton(props txnHistTfProps) ui.Node {
	cls := "btn btn-sm"
	if props.Selected {
		cls += " btn-accent"
	}
	return Button(css.Class(cls), Type("button"), Attr("data-testid", "txn-history-tf"),
		Attr("aria-pressed", ariaBool(props.Selected)),
		OnClick(func() { props.OnPick(props.Days) }), props.Label)
}
