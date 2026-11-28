// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetrender"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// NotificationCenter is the notifications hub surface. It renders the
// URL-driven sliding tab strip (Needs you / Watching / History) around the
// redesigned StatusHero + Filter strip + Feed Card + Recent Wins stack.
func NotificationCenter() ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	_ = uistate.UseDataRevision().Get()

	// Wrap the live feed in the URL-driven Needs you / Watching / History tab
	// shell (notifications.go). Alerts outrank celebration: the prioritized feed
	// sits directly under the StatusHero, with Recent wins below it.
	return ui.CreateElement(notifSurfaceShell, notifSurfaceShellProps{
		App: app,
		RenderLive: func() ui.Node {
			return Div(css.Class("cf-stack"), Attr("data-testid", "notif-live-stack"),
				ui.CreateElement(notifSummaryWidget, notifProps{App: app}),
				ui.CreateElement(notifListWidget, notifProps{App: app}),
				ui.CreateElement(notifWinsWidget, notifProps{App: app}),
			)
		},
	})
}

// init registers the notifications-surface widget bodies with the engine render registry.
func init() {
	R := widgetrender.Register
	R("notif-summary", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(notifSummaryWidget, notifProps{App: c.App})
	})
	R("notif-wins", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(notifWinsWidget, notifProps{App: c.App})
	})
	R("notif-list", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(notifListWidget, notifProps{App: c.App})
	})
}

// notifNativeSpec builds the seed spec for a Native notifications tile (fixed surface).
func notifNativeSpec(id string) domain.WidgetSpec {
	return domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: id, Kind: domain.KindNative, NativeID: id}
}
