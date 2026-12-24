// SPDX-License-Identifier: MIT

package serverlink

import (
	"errors"
	"net/http"
	"time"
)

// ErrRedirected is returned when a server answers with an HTTP redirect.
var ErrRedirected = errors.New("server redirected the request")

type stayRoundTripper struct{}

func (stayRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	stayHere(clone, false)
	rt := http.DefaultClient.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	return rt.RoundTrip(clone)
}

// NoRedirectClient returns an HTTP client that refuses every redirect (natively via CheckRedirect
// and in browser wasm via fetch redirect:"error"). It resolves http.DefaultClient.Transport (then
// http.DefaultTransport) on each call so tests that replace the default transport continue to work.
func NoRedirectClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: stayRoundTripper{},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return ErrRedirected
		},
	}
}
