// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"syscall/js"
	"testing"
)

func TestSessionRequestsStayAtTheServer(t *testing.T) {
	asked := map[string]string{}
	old := js.Global().Get("fetch")
	fetch := js.FuncOf(func(_ js.Value, args []js.Value) any {
		asked[args[0].String()] = args[1].Get("redirect").String()
		return js.Global().Get("Promise").Call("reject", js.Global().Get("Error").New("sent on"))
	})
	js.Global().Set("fetch", fetch)
	t.Cleanup(func() { js.Global().Set("fetch", old); fetch.Release() })

	const server = "https://money.example.test"
	if err := sessionHTTP(t.Context(), server, "/v1/made-up", "made-up", "", false, nil, nil); err == nil {
		t.Error("a session request that was sent on counts as done")
	}
	if result, _ := fetchCookieRefresh(t.Context(), server, "made-up"); result.err == nil {
		t.Error("a refresh that was sent on counts as done")
	}
	for _, path := range []string{"/v1/made-up", "/v1/auth/refresh"} {
		if got := asked[server+path]; got != "error" {
			t.Errorf("%s: redirect is %q", path, got)
		}
	}
}
