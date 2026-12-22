// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// benchmarkPanelProps carries the page with the comparison over the window of the chart.
type benchmarkPanelProps struct{ Page investments.OldPage }

// investBenchmarkPanel imports a comparison series and reports how the portfolio
// did against it (C380).
//
// The app has no market-data feed and is not getting one — that is the
// local-first position, not a gap. But "is my portfolio doing well" cannot be
// answered in isolation, and the user can get the answer themselves: every index
// provider hands out a date,value CSV.
//
// The reading is stated in words, and in money: what the same payments on the
// same days would have become (#627).
func investBenchmarkPanel(props benchmarkPanelProps) ui.Node {
	page := props.Page
	open := ui.UseState(false)
	name := ui.UseState("")
	raw := ui.UseState("")
	errMsg := ui.UseState("")

	toggle := ui.UseEvent(Prevent(func() { open.Set(!open.Get()); errMsg.Set("") }))
	onName := ui.UseEvent(func(v string) { name.Set(v) })
	onRaw := ui.UseEvent(func(v string) { raw.Set(v); errMsg.Set("") })

	importIt := ui.UseEvent(Prevent(func() {
		index := investments.Index{Name: strings.TrimSpace(name.Get()), Table: raw.Get()}
		if index.Name == "" {
			// A nameless series has no legend, and "the benchmark" tells a reader
			// nothing six months later about what they compared against.
			errMsg.Set(uistate.T("bench.errName"))
			return
		}
		read, problem := askInvestments(func(ctx context.Context, api investments.API) (investments.IndexPreview, error) {
			return api.ReadIndex(ctx, index)
		})
		if problem == "" {
			text := uistate.T("bench.imported", index.Name, read.Days, read.From.Format("Jan 2006"), read.To.Format("Jan 2006"))
			if read.Unread > 0 {
				text += " " + uistate.T("bench.unread", read.Unread)
			}
			problem = changeInvestments(text, func(ctx context.Context, api investments.API) (kernel.Receipt, error) {
				return api.SetIndex(ctx, index)
			})
		}
		errMsg.Set(problem)
		if problem == "" {
			raw.Set("")
			open.Set(false)
		}
	}))
	remove := ui.UseEvent(Prevent(func() {
		changeInvestmentsNoticed(uistate.T("bench.removed"), func(ctx context.Context, api investments.API) (kernel.Receipt, error) {
			return api.RemoveIndex(ctx)
		})
	}))

	var form ui.Node = Fragment()
	if open.Get() {
		form = Div(css.Class("invest-bench-form"),
			Label(css.Class("invest-bench-ctrl"),
				Span(css.Class("t-caption"), uistate.T("bench.nameLabel")),
				Input(css.Class("field"), Type("text"), Attr("data-testid", "invest-bench-name"),
					Attr("aria-label", uistate.T("bench.nameLabel")),
					Placeholder(uistate.T("bench.namePlaceholder")), OnInput(onName), uiw.FieldValue(name.Get()))),
			uiw.TextAreaInput(uiw.TextFieldProps{
				Class:       "invest-bench-text",
				Rows:        "6",
				TestID:      "invest-bench-paste",
				AriaLabel:   uistate.T("bench.pasteLabel"),
				Placeholder: uistate.T("bench.placeholder"),
				OnInput:     onRaw,
				Value:       raw.Get(),
			}),
			If(errMsg.Get() != "", P(css.Class("err"), Attr("role", "alert"),
				Attr("data-testid", "invest-bench-error"), errMsg.Get())),
			// Say the constraint rather than letting someone wait for a live feed
			// that is never coming.
			P(css.Class("muted"), uistate.T("bench.localOnly")),
			Button(css.Class("btn btn-primary btn-sm"), Type("button"),
				Attr("data-testid", "invest-bench-import"), OnClick(importIt),
				uistate.T("bench.import")),
		)
	}

	return Div(css.Class("invest-bench"), Attr("data-testid", "invest-bench"),
		benchReading(page),
		Div(css.Class("invest-bench-actions"),
			Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "invest-bench-toggle"),
				OnClick(toggle), benchToggleLabel(page.IndexName, open.Get())),
			If(page.IndexName != "", Button(css.Class("btn btn-sm"), Type("button"),
				Attr("data-testid", "invest-bench-remove"), OnClick(remove),
				uistate.T("bench.remove")))),
		form,
	)
}

// benchReading compares, when there is something to compare with. Saying WHY there is no comparison beats
// an empty space: the usual cause is a series whose days do not reach this window.
func benchReading(page investments.OldPage) ui.Node {
	switch {
	case page.IndexName == "":
		return Fragment()
	case page.Index == nil:
		return P(css.Class("muted"), Attr("data-testid", "invest-bench-nooverlap"), uistate.T("bench.noOverlap", page.IndexName))
	}
	gap := page.Index.Gap
	class, text := "invest-bench-ahead", uistate.T("bench.same", page.IndexName)
	amount := strings.TrimPrefix(fmtSigned(gap), "−")
	switch {
	case gap.IsPositive():
		class, text = "invest-bench-behind", uistate.T("bench.less", amount, page.IndexName)
	case gap.IsNegative():
		text = uistate.T("bench.more", amount, page.IndexName)
	}
	return Fragment(
		P(ClassStr("invest-bench-read "+class), Attr("data-testid", "invest-bench-read"), text),
		// A short comparison is honest only if it says that it is short.
		If(page.Index.Until.Before(page.Today), P(css.Class("muted"), Attr("data-testid", "invest-bench-until"),
			uistate.T("bench.until", page.Index.Until.Format("Jan 2, 2006")))))
}

// benchToggleLabel names the entry point for what it will do: import the first
// benchmark, or replace the one already loaded.
func benchToggleLabel(saved string, open bool) string {
	switch {
	case open:
		return uistate.T("action.cancel")
	case saved == "":
		return uistate.T("bench.add")
	}
	return uistate.T("bench.replace", saved)
}
