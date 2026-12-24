// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"math"
	"strconv"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/txntable"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type dtColResizerProps struct {
	ColKey  string
	Label   string
	OnResize func(colKey string, widthPx int)
	OnReset  func(colKey string)
}

// dtColResizer renders an accessible pointer + keyboard drag handle on the right
// edge of a DataTable <th>. Dragging updates the header width at 60fps directly
// on the DOM node and commits the clamped width on pointerup; double-clicking
// (or pressing Backspace/Home/0) resets the column to its default CSS width.
func dtColResizer(props dtColResizerProps) ui.Node {
	onClick := ui.UseEvent(func(e ui.Event) {
		e.StopPropagation()
		e.PreventDefault()
	})
	onDblClick := ui.UseEvent(func(e ui.Event) {
		e.StopPropagation()
		e.PreventDefault()
		if raw := e.JSValue(); raw.Truthy() {
			if target := raw.Get("currentTarget"); target.Truthy() {
				if th := target.Call("closest", "th"); th.Truthy() {
					th.Get("style").Set("width", "")
				}
			}
		}
		if props.OnReset != nil {
			props.OnReset(props.ColKey)
		}
	})
	onKeyDown := ui.UseEvent(func(e ui.Event) {
		key := e.GetKey()
		delta := 0
		switch key {
		case "ArrowRight":
			delta = 16
		case "ArrowLeft":
			delta = -16
		case "Home", "Backspace", "0":
			e.StopPropagation()
			e.PreventDefault()
			if props.OnReset != nil {
				props.OnReset(props.ColKey)
			}
			return
		default:
			return
		}
		e.StopPropagation()
		e.PreventDefault()
		raw := e.JSValue()
		if !raw.Truthy() || props.OnResize == nil {
			return
		}
		target := raw.Get("currentTarget")
		if !target.Truthy() {
			return
		}
		th := target.Call("closest", "th")
		if !th.Truthy() {
			return
		}
		cur := int(math.Round(th.Call("getBoundingClientRect").Get("width").Float()))
		next := txntable.ClampColWidth(props.ColKey, cur+delta)
		th.Get("style").Set("width", strconv.Itoa(next)+"px")
		props.OnResize(props.ColKey, next)
	})
	onPointerDown := ui.UseEvent(func(e ui.Event) {
		raw := e.JSValue()
		if !raw.Truthy() {
			return
		}
		// Ignore right-click / secondary buttons.
		if btn := raw.Get("button"); btn.Type() == js.TypeNumber && btn.Int() != 0 {
			return
		}
		e.StopPropagation()
		e.PreventDefault()
		target := raw.Get("currentTarget")
		if !target.Truthy() {
			return
		}
		th := target.Call("closest", "th")
		if !th.Truthy() {
			return
		}
		win := js.Global()
		doc := win.Get("document")
		bodyStyle := doc.Get("body").Get("style")
		startX := raw.Get("clientX").Float()
		startW := th.Call("getBoundingClientRect").Get("width").Float()
		lastW := txntable.ClampColWidth(props.ColKey, int(math.Round(startW)))
		th.Get("classList").Call("add", "is-resizing")
		prevCursor := bodyStyle.Get("cursor").String()
		prevSelect := bodyStyle.Get("userSelect").String()
		bodyStyle.Set("cursor", "col-resize")
		bodyStyle.Set("userSelect", "none")

		var moveFn, upFn js.Func
		moveFn = js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) == 0 {
				return nil
			}
			dx := args[0].Get("clientX").Float() - startX
			next := txntable.ClampColWidth(props.ColKey, int(math.Round(startW+dx)))
			if next != lastW {
				lastW = next
				th.Get("style").Set("width", strconv.Itoa(next)+"px")
			}
			return nil
		})
		upFn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
			win.Call("removeEventListener", "pointermove", moveFn)
			win.Call("removeEventListener", "pointerup", upFn)
			win.Call("removeEventListener", "pointercancel", upFn)
			th.Get("classList").Call("remove", "is-resizing")
			bodyStyle.Set("cursor", prevCursor)
			bodyStyle.Set("userSelect", prevSelect)
			moveFn.Release()
			upFn.Release()
			if props.OnResize != nil {
				props.OnResize(props.ColKey, lastW)
			}
			return nil
		})
		win.Call("addEventListener", "pointermove", moveFn)
		win.Call("addEventListener", "pointerup", upFn)
		win.Call("addEventListener", "pointercancel", upFn)
	})

	ariaLabel := "Resize column"
	if props.Label != "" {
		ariaLabel = "Resize " + props.Label + " column"
	}
	return Span(css.Class("dt-col-resizer"),
		Attr("role", "separator"),
		Attr("aria-orientation", "vertical"),
		Attr("aria-label", ariaLabel),
		Attr("tabindex", "0"),
		Attr("data-testid", "col-resize-"+props.ColKey),
		Title(uistate.T("ui.table.resizeTitle")),
		OnClick(onClick),
		OnDoubleClick(onDblClick),
		OnKeyDown(onKeyDown),
		OnPointerDown(onPointerDown),
	)
}
