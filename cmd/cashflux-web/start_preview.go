// SPDX-License-Identifier: MIT

//go:build js && wasm && preview

package main

import (
	"net/url"
	"syscall/js"
)

// startsEmpty reports that the address asks for the app of a new person, who has entered nothing:
// /budgets?start=empty. It counts for the page load, and nothing keeps it.
func startsEmpty() bool {
	address, err := url.Parse(js.Global().Get("location").Get("href").String())
	return err == nil && address.Query().Get("start") == "empty"
}
