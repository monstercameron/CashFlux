// SPDX-License-Identifier: MIT

package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The relay is there for pages of this server that bring a key, and it is off when the operator turned
// the AI of the server off. What it passes on is tested in package airelay, so nothing is asked here.
func TestRelay(t *testing.T) {
	ask := func(cfg Config, change func(*http.Request)) int {
		r := httptest.NewRequest(http.MethodGet, "/v1/relay/openai/models", nil)
		change(r)
		w := httptest.NewRecorder()
		NewMux(cfg).ServeHTTP(w, r)
		return w.Code
	}
	if got := ask(Config{}, func(*http.Request) {}); got != http.StatusUnauthorized {
		t.Errorf("without a key: %d", got)
	}
	if got := ask(Config{}, func(r *http.Request) { r.Header.Set("Origin", "https://elsewhere.example") }); got != http.StatusForbidden {
		t.Errorf("another page: %d", got)
	}
	if got := ask(Config{AIProxyDisabled: true}, func(*http.Request) {}); got != http.StatusNotFound {
		t.Errorf("switched off: %d", got)
	}
	mux, last := NewMux(Config{}), 0
	for range relayPerMinute + 1 {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/relay/openai/models", nil))
		last = w.Code
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("too many: %d", last)
	}
}
