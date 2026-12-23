// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNoRedirectClientRefuses302And307(t *testing.T) {
	var targetHits int
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits++
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect} {
		src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+"/steal", status)
		}))
		req, err := http.NewRequest(http.MethodGet, src.URL+"/v1/me", nil)
		if err != nil {
			src.Close()
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer secret-token")
		resp, err := NoRedirectClient(5 * time.Second).Do(req)
		src.Close()
		if resp != nil {
			_ = resp.Body.Close()
		}
		if !errors.Is(err, ErrRedirected) {
			t.Fatalf("status %d: err = %v, want ErrRedirected", status, err)
		}
	}
	if targetHits != 0 {
		t.Fatalf("redirect target received %d requests, want 0", targetHits)
	}
}
