// SPDX-License-Identifier: MIT

package app

import (
	"errors"
	"net/http"
	"time"
)

var errRedirectRefused = errors.New("server redirected the request")

// toServer is how requests go to the household's server: to its address and nowhere else. When the
// server sends one on to another address, it ends with an error, because the session would go along.
type toServer struct {
	next http.RoundTripper
}

func (s toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("js.fetch:redirect", "error") // read by net/http in the browser, and not sent
	return s.next.RoundTrip(r)
}

// serverClient is the client for requests to the household's server. They may take as long as within,
// or as long as they need when it is 0.
func serverClient(within time.Duration) *http.Client {
	return &http.Client{
		Transport: toServer{http.DefaultTransport},
		Timeout:   within,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errRedirectRefused
		},
	}
}
