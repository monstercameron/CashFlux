// SPDX-License-Identifier: MIT

//go:build js && wasm

package serverlink

import "net/http"

// stayHere tells fetch to fail at a redirect. Without it the browser follows one by itself, and
// CheckRedirect never hears of it. Cookies go only with a request that needs them.
func stayHere(request *http.Request, cookies bool) {
	request.Header.Set("js.fetch:redirect", "error")
	request.Header.Set("js.fetch:credentials", "omit")
	if cookies {
		request.Header.Set("js.fetch:credentials", "same-origin")
	}
}
