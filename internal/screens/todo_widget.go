// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/todoview"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetrender"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

var (
	capturedTodoView state.Atom[string]
	todoViewCaptured bool
)

// SyncTodoView updates the live To-do display-mode atom from a router callback
// or tab click so TodoHub re-renders cleanly while staying mounted under
// ContentKey "/todo".
func SyncTodoView(tab string) {
	norm := todoview.NormalizeTodoTab(tab)
	if todoViewCaptured && capturedTodoView.Get() != norm {
		capturedTodoView.Set(norm)
	}
}

func currentTodoLogicalPath() string {
	loc := js.Global().Get("location")
	if !loc.Truthy() {
		return ""
	}
	return uistate.LogicalPath(loc.Get("pathname").String())
}

func liveTodoTab(atomVal string) string {
	if tab, explicit := todoview.ParseTodoTabPath(currentTodoLogicalPath()); explicit {
		return tab
	}
	return todoview.NormalizeTodoTab(atomVal)
}

func todoTabJob(tab string) string {
	switch todoview.NormalizeTodoTab(tab) {
	case todoview.TabBoard:
		return uistate.T("todoRedesign.jobBoard")
	case todoview.TabCalendar:
		return uistate.T("todoRedesign.jobCalendar")
	default:
		return uistate.T("todoRedesign.jobList")
	}
}

// Todo returns the top-level node for the /todo hub. The readiness check lives
// here, outside the hub component, so todoHub registers the same hooks on every
// render.
func Todo() ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	return ui.CreateElement(todoHub, todoHubProps{App: app})
}

type todoHubProps struct{ App *appstate.App }

type todoTabBodyProps struct {
	App        *appstate.App
	Tab        string
	PanelClass string
}

// todoTabBody mounts the active List / Board / Calendar workspace inside the
// shared directional TabPanel container under a per-tab key so switching views
// replays the tokenized slide/fade transition cleanly while keeping the tab
// strip, StatusHero, and command bar mounted above.
func todoTabBody(props todoTabBodyProps) ui.Node {
	return uiw.TabPanel(uiw.TabPanelProps{
		Class:  props.PanelClass,
		TestID: "todo-tab-panel",
		Tab:    props.Tab,
		Body:   ui.CreateElement(todoListWidget, todoListProps{App: props.App}),
	})
}

// todoHub is the redesigned To-do surface: URL-driven sliding ui.TabStrip
// (List / Board / Calendar), StatusHero + 3-node Pipeline, single-row command
// strip, and a keyed directional TabPanel holding the active view.
func todoHub(props todoHubProps) ui.Node {
	app := props.App
	_ = uistate.UseDataRevision().Get()
	viewAtom := uistate.UseTodoView()
	capturedTodoView = viewAtom
	todoViewCaptured = true
	atomVal := viewAtom.Get()

	// QA CF-28: consume any #taskID deep-link fragment once on mount so the
	// target task scrolls into view and pulses.
	ui.UseEffect(func() func() {
		if loc := js.Global().Get("location"); loc.Truthy() {
			if hash := loc.Get("hash").String(); len(hash) > 1 {
				uistate.SetDeepLinkFocus(`[id="` + strings.TrimPrefix(hash, "#") + `"]`)
			}
		}
		return nil
	}, "todo-hash-focus")

	// Canonicalize bare /todo or unknown /todo/<slug> to /todo/list while
	// preserving any #taskID hash fragment.
	ui.UseEffect(todoview.DefaultTodoTabRedirect(currentTodoLogicalPath, func(path string) {
		if loc := js.Global().Get("location"); loc.Truthy() {
			if hash := loc.Get("hash").String(); len(hash) > 1 {
				path += hash
			}
		}
		uistate.NavigateTo(path)
	}), "todo-default-tab-redirect")

	selected := liveTodoTab(atomVal)

	// Keep the shared todo:view atom aligned with direct URL loads (e.g. cold
	// open of /todo/board or /todo/calendar) so toolbar and list widgets agree.
	ui.UseEffect(func() func() {
		if viewAtom.Get() != selected {
			viewAtom.Set(selected)
		}
		return nil
	}, selected)

	prevTabRef := ui.UseRef("")
	panelClassRef := ui.UseRef("cf-tab-panel is-enter-fade")
	if prevTabRef.Get() != selected {
		panelClassRef.Set(uiw.TabPanelClass(todoview.TabOrder, prevTabRef.Get(), selected))
		prevTabRef.Set(selected)
	}

	tabBar := Div(css.Class("todo-hub-header"),
		uiw.TabStrip(uiw.TabStripProps{
			Label:      uistate.T("todo.viewLabel"),
			Selected:   selected,
			TestID:     "todo-tabs",
			ClassParts: []any{"todo-tab-strip", tw.Pb2, tw.BorderB, tw.BorderLine},
			OnSelect: func(value string) {
				norm := todoview.NormalizeTodoTab(value)
				if doc := js.Global().Get("document"); doc.Truthy() {
					if main := doc.Call("getElementById", "main"); main.Truthy() && main.Get("scrollTop").Float() > 0 {
						main.Set("scrollTop", 0)
					}
				}
				if viewAtom.Get() != norm {
					viewAtom.Set(norm)
				}
				if todoview.IsTodoPath(currentTodoLogicalPath()) {
					uistate.NavigateTo(todoview.TodoTabPath(norm))
				}
			},
			Options: []uiw.SegOption{
				{Value: uistate.TodoViewList, Label: uistate.T("todo.viewList"), TestID: "todo-view-list"},
				{Value: uistate.TodoViewBoard, Label: uistate.T("todo.viewBoard"), TestID: "todo-view-board"},
				{Value: uistate.TodoViewCalendar, Label: uistate.T("todo.viewCalendar"), TestID: "todo-view-calendar"},
			},
		}),
		P(css.Class("todo-tab-job"), Attr("data-testid", "todo-tab-job"),
			todoTabJob(selected)),
	)

	return Div(css.Class("cf-tab-view cf-stack"), Attr("data-testid", "todo-hub"),
		tabBar,
		ui.CreateElement(todoSummaryWidget, todoSummaryProps{App: app}),
		ui.CreateElement(todoToolbarWidget, todoToolbarProps{App: app, HideViewSwitch: true}),
		WithKey(
			ui.CreateElement(todoTabBody, todoTabBodyProps{
				App:        app,
				Tab:        selected,
				PanelClass: panelClassRef.Get(),
			}),
			"todo-body-"+selected,
		),
	)
}

// init registers the to-do-surface widget bodies with the engine render registry.
func init() {
	R := widgetrender.Register
	R("todo-summary", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(todoSummaryWidget, todoSummaryProps{App: c.App})
	})
	R("todo-toolbar", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(todoToolbarWidget, todoToolbarProps{App: c.App})
	})
	R("todo-list", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(todoListWidget, todoListProps{App: c.App})
	})
}

// todoNativeSpec builds the seed spec for a Native to-do tile (fixed surface).
func todoNativeSpec(id string) domain.WidgetSpec {
	return domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: id, Kind: domain.KindNative, NativeID: id}
}
