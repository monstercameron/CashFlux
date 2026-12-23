// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"errors"
	"net/http"
	"time"
)

// errRedirected says that a service answered from another address, which was not asked.
var errRedirected = errors.New("the service answered with a redirect, which is not followed")

// newOutboundClient returns the client for requests of the server to another service. All of them carry
// a key or a code, so they go to the address they are made for and nowhere else: a redirect ends in
// errRedirected. limit is how long a request may take; without one the caller has to end it.
func newOutboundClient(limit time.Duration) *http.Client {
	return &http.Client{Timeout: limit, CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirected }}
}

// whyNoAnswer is what people read about a request that failed: redirected when the service answered with
// a redirect, and otherwise when not.
func whyNoAnswer(err error, redirected, otherwise string) string {
	if errors.Is(err, errRedirected) {
		return redirected
	}
	return otherwise
}

// What people read when a service answered with a redirect.
const (
	saysNotSignedIn = "Signing in did not work, because the sign-in service answered from another address. You are not signed in. Please try again, and tell whoever looks after your server if it happens again."
	saysNotBought   = "The payment page could not be opened, because the payment service answered from another address. Nothing was bought or changed. Please try again, and tell whoever looks after your server if it happens again."
)
