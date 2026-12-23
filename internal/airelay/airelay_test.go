// SPDX-License-Identifier: MIT

package airelay_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/airelay"
)

// upstream is an AI service that remembers what it was asked.
func upstream(t *testing.T, answer http.HandlerFunc) (relay http.Handler, asked *[]*http.Request, bodies *[]string) {
	t.Helper()
	asked, bodies = new([]*http.Request), new([]string)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*asked, *bodies = append(*asked, r), append(*bodies, string(body))
		answer(w, r)
	}))
	t.Cleanup(s.Close)
	return airelay.New(map[string]string{airelay.OpenAI: s.URL + "/v1", airelay.Jev: s.URL + "/jev"}), asked, bodies
}

func ask(relay http.Handler, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://cashflux.example"+airelay.Path+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer sk-own")
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	relay.ServeHTTP(w, r)
	return w
}

func says(status int, kind, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Set-Cookie", "theirs=1")
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestItPassesOnOnlyWhatIsNeeded(t *testing.T) {
	relay, asked, bodies := upstream(t, says(http.StatusOK, "application/json", `{"ok":true}`))
	w := ask(relay, "POST", "openai/chat/completions", `{"model":"m"}`, "Cookie", "session=secret", "X-Forwarded-For", "10.0.0.7",
		"User-Agent", "Mozilla", "Origin", "http://cashflux.example", "Sec-Fetch-Site", "same-origin")
	if w.Code != http.StatusOK || w.Body.String() != `{"ok":true}` || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("answered %d %q %v", w.Code, w.Body, w.Header())
	}
	got := (*asked)[0]
	if got.URL.Path != "/v1/chat/completions" || got.Header.Get("Authorization") != "Bearer sk-own" || (*bodies)[0] != `{"model":"m"}` {
		t.Errorf("asked %s with %q", got.URL.Path, (*bodies)[0])
	}
	for _, name := range []string{"Cookie", "X-Forwarded-For", "Origin", "Referer"} {
		if got.Header.Get(name) != "" {
			t.Errorf("%s went along", name)
		}
	}
	if got.Header.Get("User-Agent") != "cashflux" {
		t.Errorf("the browser is named: %q", got.Header.Get("User-Agent"))
	}
	ask(relay, "POST", "typesafe/systemone", `{}`)
	ask(relay, "GET", "typesafe/models", "")
	if len(*asked) != 3 || (*asked)[1].URL.Path != "/jev/systemone" || (*asked)[2].Method != "GET" {
		t.Errorf("Jev was asked %d times", len(*asked)-1)
	}
}

func TestItRefuses(t *testing.T) {
	relay, asked, _ := upstream(t, says(http.StatusOK, "application/json", `{}`))
	for name, test := range map[string]struct {
		method, path, body string
		headers            []string
		want               int
	}{
		"another service":   {"POST", "example/chat/completions", "{}", nil, http.StatusNotFound},
		"another request":   {"POST", "openai/files", "{}", nil, http.StatusNotFound},
		"a way out":         {"POST", "openai/../../admin", "{}", nil, http.StatusNotFound},
		"another method":    {"DELETE", "openai/models", "", nil, http.StatusNotFound},
		"no key":            {"POST", "openai/responses", "{}", []string{"Authorization", ""}, http.StatusUnauthorized},
		"an empty key":      {"POST", "openai/responses", "{}", []string{"Authorization", "Bearer  "}, http.StatusUnauthorized},
		"another page":      {"POST", "openai/responses", "{}", []string{"Origin", "https://evil.example"}, http.StatusForbidden},
		"another site":      {"POST", "openai/responses", "{}", []string{"Sec-Fetch-Site", "cross-site"}, http.StatusForbidden},
		"far too much text": {"POST", "typesafe/systemone", strings.Repeat("x", 1<<20+1), nil, http.StatusRequestEntityTooLarge},
	} {
		if w := ask(relay, test.method, test.path, test.body, test.headers...); w.Code != test.want {
			t.Errorf("%s: got %d %q, want %d", name, w.Code, w.Body, test.want)
		}
	}
	for _, r := range *asked {
		if r.URL.Path != "/jev/systemone" { // the one that broke off
			t.Errorf("%s was asked", r.URL.Path)
		}
	}
}

func TestWhatAServiceAnswers(t *testing.T) {
	for name, test := range map[string]struct {
		answer http.HandlerFunc
		status int
		kind   string
	}{
		"a refusal": {says(http.StatusTooManyRequests, "application/json", `{"error":{}}`), http.StatusTooManyRequests, "application/json"},
		"a page":    {says(http.StatusOK, "text/html", "<script>"), http.StatusOK, "text/plain; charset=utf-8"},
		"a stream":  {says(http.StatusOK, "text/event-stream", "data: 1\n\n"), http.StatusOK, "text/event-stream"},
		"a redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://evil.example", http.StatusFound)
		}, http.StatusBadGateway, "text/plain; charset=utf-8"},
	} {
		relay, asked, _ := upstream(t, test.answer)
		w := ask(relay, "POST", "openai/responses", "{}")
		if w.Code != test.status || w.Header().Get("Content-Type") != test.kind || len(*asked) != 1 {
			t.Errorf("%s: got %d %q after %d requests", name, w.Code, w.Header().Get("Content-Type"), len(*asked))
		}
		if test.status < 500 && w.Header().Get("Retry-After") != "7" {
			t.Errorf("%s: nobody says when to try again", name)
		}
	}
}

func TestNobodyThere(t *testing.T) {
	relay := airelay.New(map[string]string{airelay.OpenAI: "http://127.0.0.1:1"})
	w := ask(relay, "GET", "openai/models", "")
	if w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), "127.0.0.1") {
		t.Errorf("got %d %q", w.Code, w.Body)
	}
}
