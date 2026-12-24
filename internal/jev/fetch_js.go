// SPDX-License-Identifier: MIT

//go:build js && wasm

package jev

import "net/http"

// quiet keeps the browser from sending cookies along. net/http takes this header as an order to the
// browser and does not send it.
func quiet(request *http.Request) { request.Header.Set("js.fetch:credentials", "omit") }
