// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"strings"
	"syscall/js"
)

// BasePrefix returns the hosting subpath derived from document.baseURI without a trailing slash,
// or "" when hosted at the origin root ("/"). For example, <base href="/CashFlux/"> yields "/CashFlux".
//
// Temporary until GoWebFrameWerks exposes base-path helpers for subpath-hosted SPAs:
// https://github.com/monstercameron/CashFlux/issues/295
func BasePrefix() string {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return ""
	}
	raw := doc.Get("baseURI")
	if raw.Type() != js.TypeString || raw.String() == "" {
		return ""
	}
	urlCtor := js.Global().Get("URL")
	if !urlCtor.Truthy() {
		return ""
	}
	var parsed js.Value
	ok := true
	func() {
		defer func() {
			if recover() != nil {
				ok = false
			}
		}()
		parsed = urlCtor.New(raw.String())
	}()
	if !ok || !parsed.Truthy() {
		return ""
	}
	pathname := parsed.Get("pathname")
	if pathname.Type() != js.TypeString {
		return ""
	}
	return strings.TrimRight(pathname.String(), "/")
}
