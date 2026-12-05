// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"encoding/json"
	"time"

	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reports"
	"github.com/monstercameron/CashFlux/internal/reportsnap"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// snapshotNoticeDelay is long enough for the snapshot panel's first render.
const snapshotNoticeDelay = 150 * time.Millisecond

// reportSnapshotsKV is the KV slot holding report snapshots (JSON list).
const reportSnapshotsKV = "cashflux:report-snapshots"

func loadReportSnaps() []reportsnap.Snapshot {
	raw := uistate.KVGet(reportSnapshotsKV)
	if raw == "" {
		return nil
	}
	var out []reportsnap.Snapshot
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func storeReportSnaps(list []reportsnap.Snapshot) {
	if b, err := json.Marshal(list); err == nil {
		uistate.KVSet(reportSnapshotsKV, string(b))
		uistate.RequestPersist()
	}
}

// reportSnapshotProps carries the live aggregates the Snapshot button freezes.
type reportSnapshotProps struct {
	Rows        []reports.CategorySpend // expense categories, rank-ordered
	IncomeRows  []reports.CategorySpend
	Payees      []reports.PayeeTotal
	NameOf      func(string) string
	Base        string
	PeriodLabel string
	ScopeLabel  string
}

// reportSnapshotControl is the /reports snapshot cluster: "Snapshot" freezes
// the current report's headline aggregates (income, spending, top categories
// and payees) under the period label; the picker reopens a frozen state as a
// read-only panel — late edits can't rewrite what month-end looked like.
func reportSnapshotControl(props reportSnapshotProps) ui.Node {
	selS := ui.UseState("")
	rev := ui.UseState(0)
	_ = rev.Get()
	list := loadReportSnaps()

	takeSnap := ui.UseEvent(Prevent(func() {
		var inc, exp int64
		var cats, pays []reportsnap.LabelAmount
		for _, r := range props.IncomeRows {
			inc += r.Amount
		}
		for _, r := range props.Rows {
			exp += r.Amount
			cats = append(cats, reportsnap.LabelAmount{Label: props.NameOf(r.CategoryID), Amount: r.Amount})
		}
		for _, p := range props.Payees {
			pays = append(pays, reportsnap.LabelAmount{Label: p.Name, Amount: p.Amount})
		}
		s := reportsnap.Snapshot{
			ID: id.New(), TakenAt: time.Now(), PeriodLabel: props.PeriodLabel, ScopeLabel: props.ScopeLabel, Base: props.Base,
			Income: inc, Expense: exp,
			Categories: reportsnap.TopN(cats, 6), Payees: reportsnap.TopN(pays, 6),
		}
		storeReportSnaps(reportsnap.Add(loadReportSnaps(), s))
		selS.Set(s.ID)
		rev.Set(rev.Get() + 1)
		// Posted once the panel has opened: this click also opens it, and a notice
		// set in that same render pass was never put on screen.
		saved := uistate.T("reports.snapTaken", s.DisplayLabel())
		time.AfterFunc(snapshotNoticeDelay, func() { uistate.PostNotice(saved, false) })
	}))
	deleteSel := ui.UseEvent(Prevent(func() {
		if idv := selS.Get(); idv != "" {
			storeReportSnaps(reportsnap.Remove(loadReportSnaps(), idv))
			selS.Set("")
			rev.Set(rev.Get() + 1)
			deleted := uistate.T("reports.snapDeleted")
			time.AfterFunc(snapshotNoticeDelay, func() { uistate.PostNotice(deleted, false) })
		}
	}))
	// Built here, above the branch that draws it, so the hook keeps its position.
	onDelete := OnClick(deleteSel)

	opts := []uiw.SelectOption{{Value: "", Label: uistate.T("reports.snapPlaceholder")}}
	for i := len(list) - 1; i >= 0; i-- { // newest first in the picker
		s := list[i]
		opts = append(opts, uiw.SelectOption{Value: s.ID,
			Label: uistate.T("reports.snapOption", s.DisplayLabel(), s.TakenAt.Format("Jan 2"))})
	}

	// The frozen state opens READ-ONLY in the app-standard flip modal (#46):
	// picking a snapshot must not expand content inline under the toolbar.
	// FlipPanel carries a hook, so it is constructed unconditionally and gated
	// with If — the same pattern the insights prompt modal uses.
	snapOpen := false
	title := ""
	body := []any{css.Class("t-caption"), Attr("data-testid", "report-snap-panel"),
		Style(map[string]string{"display": "grid", "gap": "var(--space-2)"})}
	if s, ok := reportsnap.ByID(list, selS.Get()); ok {
		snapOpen = true
		title = uistate.T("reports.snapModalTitle", s.DisplayLabel())
		m := func(v int64) string { return fmtMoney(money.New(v, s.Base)) }
		body = append(body,
			Div(css.Class(tw.TextDim), uistate.T("reports.snapFrozen", s.DisplayLabel(), s.TakenAt.Format("Jan 2, 2006"))),
			Div(uistate.T("reports.snapTotals", m(s.Income), m(s.Expense), m(s.Net()))),
		)
		for _, c := range s.Categories {
			body = append(body, Div(Style(map[string]string{"display": "flex", "gap": "var(--space-4)"}),
				Span(Style(map[string]string{"flex": "1 1 auto"}), c.Label), Span(m(c.Amount))))
		}
		// Delete lives in the panel: the panel covers the toolbar while a
		// snapshot is chosen, and closing it clears the choice.
		body = append(body, Div(Button(css.Class("btn", "btn-sm", "btn-danger"), Type("button"),
			Attr("data-testid", "reports-snap-delete"), Title(uistate.T("reports.snapDeleteTitle")),
			onDelete, uistate.T("reports.snapDelete"))))
	}
	panel := uiw.FlipPanel(uiw.FlipPanelProps{
		Title:     title,
		Width:     uiw.FlipSmallW,
		Height:    "min(80vh, 480px)",
		CloseOnly: true,
		OnClose:   func() { selS.Set("") },
		Back:      Div(body...),
	})

	// The cluster itself is INLINE — it renders inside the toolbar row beside
	// the saved-views / actions / export controls (#46), not on its own line.
	return Div(Attr("data-testid", "reports-snapshots"),
		Style(map[string]string{"display": "inline-flex", "gap": "var(--space-2)", "align-items": "center", "flex-wrap": "wrap"}),
		Button(css.Class("strip-toggle"), Type("button"), Attr("data-testid", "reports-snap-take"),
			Title(uistate.T("reports.snapTakeTitle")), OnClick(takeSnap), uistate.T("reports.snapTake")),
		If(len(list) > 0, uiw.SelectInput(uiw.SelectInputProps{
			Options: opts, Selected: selS.Get(), TestID: "reports-snap-select",
			OnChange: func(v string) { selS.Set(v) }, AriaLabel: uistate.T("reports.snapLabel"),
		})),
		If(snapOpen, panel),
	)
}
