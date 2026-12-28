// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"syscall/js"
	"testing"
	"time"
)

func TestThePlaceIsKeptWhileAPageIsPutAway(t *testing.T) {
	needsBrowser(t)
	win := js.Global()
	doc := win.Get("document")
	page := doc.Call("createElement", "div")
	page.Get("style").Set("height", "9000px")
	doc.Get("body").Call("appendChild", page)
	win.Call("scrollTo", 0, 3000)

	HoldPageHeight()
	page.Call("remove")
	if y := win.Get("scrollY").Int(); y != 3000 {
		t.Errorf("the browser is at %d, want 3000", y)
	}
	for range 50 {
		if doc.Get("documentElement").Get("style").Get("minHeight").String() == "" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the document stays as high as the page before")
}
