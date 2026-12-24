// SPDX-License-Identifier: MIT

package ai

import (
	"bytes"
	"net/url"
	"strings"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
)

// options are those of every request that fetch makes for this package. The service's address is the
// only place it goes to: a service that sends it on to another one gets an error, because the household's
// data and the key would go along. body is nil for a request without one.
func options(method, key string, body []byte) map[string]any {
	headers := map[string]any{}
	if key = strings.TrimSpace(key); key != "" {
		headers["Authorization"] = "Bearer " + key
	}
	out := map[string]any{
		"method": method, "headers": headers,
		"redirect": "error", "credentials": "omit", "referrerPolicy": "no-referrer", "cache": "no-store",
	}
	if body != nil {
		headers["Content-Type"] = "application/json"
		out["body"] = string(body)
	}
	return out
}

// ServiceName is what the service at an address is called: OpenAI, or its address.
func ServiceName(address string) string {
	if own, err := aiprovider.Address(""); err == nil && (address == "" || address == own) {
		return "OpenAI"
	}
	return address
}

func unreachable(address string) Failure {
	return Failure{CauseNotReached, "Couldn't reach " + ServiceName(address) + ". Check your internet connection and try again."}
}

// NotKept returns a body for /chat/completions that tells OpenAI not to keep the request. Without the word
// a setting of the account decides there, and some accounts keep them. Other services may refuse a word they
// do not know, so they do not get it. Bodies for /responses always have it.
func NotKept(address string, body []byte) []byte {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() != "openai.com" && !strings.HasSuffix(u.Hostname(), ".openai.com") {
		return body
	}
	fields, ok := bytes.CutPrefix(body, []byte("{"))
	if !ok {
		return body
	}
	return append([]byte(`{"store":false,`), fields...)
}
