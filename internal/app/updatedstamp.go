// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditview"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/icon"
	ui "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// updatedStampProps configures UpdatedStamp.
type updatedStampProps struct {
	OnOpen func()
}

// UpdatedStamp is the top-bar "Updated 4m ago" chip — the freshness leg of the
// persistent scope strip (parity scan: "Everyone · All accounts · Jul 2026 ·
// Updated 4 min ago"). Local-first, the honest analog of a bank product's
// "last synced" is the last change to the dataset: the newest audit entry.
// Clicking opens /activity, where that change (and its Undo) lives. Renders
// nothing before the first recorded change.
// UpdatedStamp takes OnOpen, which runs when the stamp is pressed, so the menu that holds it can
// close at once instead of waiting for the next page to render.
func UpdatedStamp(props updatedStampProps) uic.Node {
	_ = uistate.UseDataRevision().Get() // re-render the moment the data changes
	nav := router.UseNavigate()
	openActivity := uic.UseEvent(func() {
		if props.OnOpen != nil {
			props.OnOpen()
		}
		// Navigate on the next tick, so the menu's close is rendered before the page's render starts.
		time.AfterFunc(0, func() { nav.Navigate(uistate.RoutePath("/activity")) })
	})

	recent := auditview.Feed.Recent(1)
	hasRecent := len(recent) > 0

	// A minute-ticker keeps the relative age honest while the app sits idle —
	// without it "now" would read "now" an hour later. Only runs once at least
	// one audit entry exists so empty/fresh sessions never wake on a timer.
	tick := uic.UseState(0)
	uic.UseEffect(func() func() {
		if !hasRecent {
			return nil
		}
		cb := js.FuncOf(func(js.Value, []js.Value) any {
			tick.Set(tick.Get() + 1)
			return nil
		})
		id := js.Global().Call("setInterval", cb, 60_000)
		return func() {
			js.Global().Call("clearInterval", id)
			cb.Release()
		}
	}, "updated-stamp-tick", hasRecent)

	if !hasRecent {
		return Fragment()
	}
	age := freshness.RelAge(recent[0].At, time.Now().UTC())
	if age == "" {
		return Fragment()
	}
	label := uistate.T("topbar.updated", age)
	if age == "now" {
		label = uistate.T("topbar.updatedNow")
	}
	return Button(css.Class("tb-updated", tw.InlineFlex, tw.ItemsCenter, tw.Gap1, tw.TextDim),
		Type("button"),
		Attr("data-testid", "topbar-updated"),
		Attr("title", uistate.T("topbar.updatedTitle", recent[0].Summary)),
		Attr("aria-label", uistate.T("topbar.updatedTitle", recent[0].Summary)),
		OnClick(openActivity),
		ui.Icon(icon.History, css.Class(tw.W35, tw.H35)),
		// The label collapses to icon-only on crowded widths (CSS) — the title/
		// aria-label carry the full sentence either way.
		Span(css.Class("tb-updated-label"), label),
	)
}
