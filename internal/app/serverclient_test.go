// SPDX-License-Identifier: MIT

package app

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type answerFunc func(*http.Request) (*http.Response, error)

func (f answerFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRequestsStayAtTheServer(t *testing.T) {
	var sent http.Header
	client := http.Client{Transport: toServer{answerFunc(func(r *http.Request) (*http.Response, error) {
		sent = r.Header
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})}}
	r, err := http.NewRequest(http.MethodGet, "https://money.example.test/v1/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer made-up")
	resp, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if sent.Get("js.fetch:redirect") != "error" || sent.Get("Authorization") != "Bearer made-up" {
		t.Errorf("sent %v", sent)
	}
	if r.Header.Get("js.fetch:redirect") != "" {
		t.Error("the request of the caller was changed")
	}
}

// Every request of this package that is not made for the app's own files goes through serverClient or
// says itself that it stays at its address.
func TestNoRequestToTheServerMayBeSentOn(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	other := regexp.MustCompile(`http\.(DefaultClient|Client\{|Get\(|Post\(|PostForm\(|Head\()`)
	method := regexp.MustCompile(`opts\.Set\("method"`)
	redirect := regexp.MustCompile(`opts\.Set\("redirect", "error"\)`)
	found := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "serverclient.go" {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if at := other.Find(data); at != nil {
			t.Errorf("%s uses %s", name, at)
		}
		made := len(method.FindAll(data, -1))
		if stays := len(redirect.FindAll(data, -1)); stays != made {
			t.Errorf("%s makes %d requests, and %d of them stay at the server", name, made, stays)
		}
		found += made
	}
	if found == 0 {
		t.Error("no request was found, so this test looks for the wrong words")
	}
}
