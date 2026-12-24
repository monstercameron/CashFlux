// SPDX-License-Identifier: MIT

//go:build js && wasm

package serverlink

import (
	"context"
	"crypto/rand"
	"errors"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

// windowChannel is where web/signed-in.html tells the app that the window is back. A window that was at
// Google or GitHub has lost its tie to the app, so it can neither be asked nor closed from here.
const windowChannel = "cashflux-sign-in-window"

var (
	errNoWindow = errors.New("serverlink: the browser let no window open")
	errClosed   = errors.New("serverlink: the window is closed")
)

// Windows opens the windows of a browser. Landing is the whole address of signed-in.html, which has to be
// where the app is.
type Windows struct{ Landing string }

var _ connection.Window = Windows{}

// Open opens an empty window and cuts its tie to the app, so that no page in it can send the app
// somewhere else.
func (w Windows) Open() (connection.Opened, error) {
	window := js.Global().Call("open", "about:blank", "_blank", "popup,width=520,height=720")
	if !window.Truthy() {
		return nil, errNoWindow
	}
	window.Set("opener", js.Null())
	o := &opened{window: window, name: rand.Text(), codes: make(chan string, 1), landing: w.Landing}
	o.channel = js.Global().Get("BroadcastChannel").New(windowChannel)
	o.hears = js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := args[0].Get("data")
		if data.Type() != js.TypeObject || text(data.Get("for")) != o.name {
			return nil // that of another try, or of another tab
		}
		select {
		case o.codes <- text(data.Get("code")):
		default: // only the first one counts
		}
		return nil
	})
	o.channel.Set("onmessage", o.hears)
	return o, nil
}

func text(v js.Value) string {
	if v.Type() != js.TypeString {
		return ""
	}
	return v.String()
}

type opened struct {
	window, channel js.Value
	hears           js.Func
	codes           chan string
	name, landing   string
	closed          bool
}

func (o *opened) Back() string { return o.landing + "?for=" + o.name }

func (o *opened) Visit(ctx context.Context, address string) (string, error) {
	if o.closed {
		return "", errClosed
	}
	if o.window.Get("closed").Bool() {
		return "", errClosed // nobody has been anywhere yet, so this is the person
	}
	o.window.Get("location").Call("replace", address)
	select {
	case code := <-o.codes:
		return code, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// Close can be called twice.
func (o *opened) Close() {
	if o.closed {
		return
	}
	o.closed = true
	o.channel.Set("onmessage", js.Null())
	o.channel.Call("close")
	o.hears.Release()
	o.window.Call("close")
}
