// SPDX-License-Identifier: MIT

// Package airelay passes requests of the app on to an AI service, for a service that takes no calls from
// a web page and for a household that wants its server in between. It knows its services and what may be
// asked of each. The key comes with every request and is the person's own. Nothing is kept or logged:
// neither keys nor what is sent nor answers.
package airelay

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
)

// The services there are.
const (
	OpenAI = "openai"
	Jev    = "typesafe"
)

// Path is where the server has the relay. After it come the name of a service and what is asked of it:
// "/v1/relay/openai/chat/completions".
const Path = "/v1/relay/"

type allowedAsk struct {
	method string
	path   string
	limit  int64
}

type service struct {
	address string
	// asks are the only requests that are passed on, with the static upstream path and max bytes.
	asks map[string]allowedAsk
}

func services() map[string]service {
	const file = 48 << 20 // a statement with its pictures, written as text
	return map[string]service{
		OpenAI: {aiprovider.OpenAI(), map[string]allowedAsk{
			"GET /models":            {http.MethodGet, "/models", 0},
			"POST /chat/completions": {http.MethodPost, "/chat/completions", file},
			"POST /responses":        {http.MethodPost, "/responses", file},
		}},
		Jev: {"https://api.typesafe.ai/v1", map[string]allowedAsk{
			"GET /models":     {http.MethodGet, "/models", 0},
			"POST /systemone": {http.MethodPost, "/systemone", 1 << 20},
		}},
	}
}

// longest is how long one answer may take. A model that thinks first needs minutes.
const longest = 15 * time.Minute

// errMoved is a service that names another address. A key is never sent there.
var errMoved = errors.New("airelay: the service answered with a redirect")

type relay struct {
	client   *http.Client
	services map[string]service
}

// New returns the relay. addresses replaces those of services, for tests.
func New(addresses map[string]string) http.Handler {
	r := relay{services: services(), client: &http.Client{
		Timeout:       longest,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errMoved },
	}}
	for name, address := range addresses {
		known := r.services[name]
		known.address = address
		r.services[name] = known
	}
	return r
}

func (r relay) ServeHTTP(w http.ResponseWriter, asked *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// A server allows a page seconds, and a file takes longer to send and to read.
	in := http.NewResponseController(w)
	_, _ = in.SetReadDeadline(time.Now().Add(longest)), in.SetWriteDeadline(time.Now().Add(longest))
	if !fromHere(asked) {
		http.Error(w, "Only CashFlux itself may ask here.", http.StatusForbidden)
		return
	}
	name, what, _ := strings.Cut(strings.TrimPrefix(asked.URL.Path, Path), "/")
	to, known := r.services[name]
	ask, allowed := to.asks[asked.Method+" /"+what]
	if !known || !allowed {
		http.NotFound(w, asked)
		return
	}
	key := asked.Header.Get("Authorization")
	if token, ok := strings.CutPrefix(key, "Bearer "); !ok || strings.TrimSpace(token) == "" {
		http.Error(w, "A key is needed.", http.StatusUnauthorized)
		return
	}
	var body io.Reader
	if ask.method == http.MethodPost {
		body = http.MaxBytesReader(w, asked.Body, ask.limit)
	}
	out, err := http.NewRequestWithContext(asked.Context(), ask.method, to.address+ask.path, body)
	if err != nil {
		http.Error(w, "The request cannot be passed on.", http.StatusBadRequest)
		return
	}
	// Nothing else about the person goes along: no cookies, no address, no browser.
	out.Header.Set("Authorization", key)
	out.Header.Set("User-Agent", "cashflux")
	if body != nil {
		out.Header.Set("Content-Type", "application/json")
		out.ContentLength = asked.ContentLength
	}
	answer, err := r.client.Do(out)
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		http.Error(w, "This is too large to pass on.", http.StatusRequestEntityTooLarge)
		return
	case err != nil:
		http.Error(w, "The AI service cannot be reached.", http.StatusBadGateway)
		return
	}
	defer answer.Body.Close()
	w.Header().Set("Content-Type", kindOf(answer.Header.Get("Content-Type")))
	if wait := answer.Header.Get("Retry-After"); wait != "" {
		w.Header().Set("Retry-After", wait)
	}
	w.WriteHeader(answer.StatusCode)
	pass(w, answer.Body)
}

// kindOf lets a service answer with data only, and never with a page that a browser would run.
func kindOf(said string) string {
	for _, kind := range []string{"application/json", "text/event-stream"} {
		if strings.HasPrefix(said, kind) {
			return said
		}
	}
	return "text/plain; charset=utf-8"
}

// pass hands on every piece of an answer when it comes, so that it can be read while it is written.
func pass(w http.ResponseWriter, answer io.Reader) {
	out, piece := http.NewResponseController(w), make([]byte, 16<<10)
	for {
		n, err := answer.Read(piece)
		if n > 0 {
			if _, lost := w.Write(piece[:n]); lost != nil {
				return
			}
			_ = out.Flush() // a writer that cannot do it hands on everything at the end
		}
		if err != nil {
			return
		}
	}
}

// fromHere reports whether a page of this server asks. A browser says so by itself.
func fromHere(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	from, err := url.Parse(origin)
	return err == nil && strings.EqualFold(from.Host, r.Host)
}
