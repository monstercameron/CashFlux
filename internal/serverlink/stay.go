// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import "net/http"

// stayHere has nothing to do where net/http itself sends the request: CheckRedirect refuses a redirect,
// and only one client has the Jar.
func stayHere(*http.Request, bool) {}
