// SPDX-License-Identifier: MIT

//go:build js && wasm

package serverlink

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type captureRoundTripper struct {
	got *http.Request
}

func (c *captureRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	c.got = req
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader("{}")),
		Header:     make(http.Header),
	}, nil
}

func TestNoRedirectClientSetsFetchErrorAndUsesDefaultClientTransport(t *testing.T) {
	old := http.DefaultClient.Transport
	capRT := &captureRoundTripper{}
	http.DefaultClient.Transport = capRT
	t.Cleanup(func() { http.DefaultClient.Transport = old })

	req, err := http.NewRequest(http.MethodGet, "https://server.test/v1/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := NoRedirectClient(5 * time.Second).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if capRT.got == nil {
		t.Fatal("request did not reach default client transport")
	}
	if got := capRT.got.Header.Get("js.fetch:redirect"); got != "error" {
		t.Fatalf("js.fetch:redirect = %q, want error", got)
	}
	if got := capRT.got.Header.Get("js.fetch:credentials"); got != "omit" {
		t.Fatalf("js.fetch:credentials = %q, want omit", got)
	}
	if req.Header.Get("js.fetch:redirect") != "" {
		t.Fatal("caller request headers were mutated")
	}
}
