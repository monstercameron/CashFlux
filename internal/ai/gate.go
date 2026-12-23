// SPDX-License-Identifier: MIT

package ai

import (
	"strings"
	"sync/atomic"
	"time"
)

// DefaultBaseURL is the OpenAI API base, for when Settings have no other address.
const DefaultBaseURL = "https://api.openai.com/v1"

// Route says whether requests to an AI service are made, and where they go, as the person set it in
// Settings.
type Route struct {
	// Off means that AI is switched off on this device.
	Off bool
	// Address is the one in Settings, and empty for OpenAI.
	Address string
}

// The reasons a request is not made or is stopped. They are shown to the person.
const (
	notSent = "AI is switched off in Settings, so nothing was sent."
	stopped = "AI was switched off in Settings, so this request was stopped."
)

// route is asked for every request. Until SetRoute was called nothing is sent.
var route = func() Route { return Route{Off: true} }

// SetRoute tells this package where requests go. It is asked again for each one.
func SetRoute(current func() Route) { route = current }

// addressOf returns where a request goes: to the address the caller has, or else to the one in Settings.
func addressOf(given string) string {
	for _, address := range []string{given, route().Address, DefaultBaseURL} {
		if address = strings.TrimRight(strings.TrimSpace(address), "/"); address != "" {
			return address
		}
	}
	return ""
}

// lookEvery is how often a request that is under way asks whether AI is still on.
var lookEvery = 500 * time.Millisecond

// whileOn makes one request as long as AI is on. start begins it and returns how to cancel it. It calls
// finish before it hands over a result, and does not when finish says that the request is over. Failures
// go to the onError it is given. After the end, or after cancel, nothing is reported any more.
func whileOn(onError func(string), start func(finish func() bool, onError func(string)) (cancel func())) (cancel func()) {
	if route().Off {
		onError(notSent)
		return func() {}
	}
	var over atomic.Bool
	left := make(chan struct{})
	finish := func() bool {
		if !over.CompareAndSwap(false, true) {
			return false
		}
		close(left)
		return true
	}
	quit := start(finish, func(message string) {
		if finish() {
			onError(message)
		}
	})
	go func() {
		look := time.NewTicker(lookEvery)
		defer look.Stop()
		for {
			select {
			case <-left:
				return
			case <-look.C:
				if route().Off && finish() {
					quit()
					onError(stopped)
					return
				}
			}
		}
	}()
	return func() {
		if finish() {
			quit()
		}
	}
}

// options are those of every request that the browser makes for this package. It goes to the address of
// the service and nowhere else: when the service sends it on to another one, it ends with an error,
// because the household's data and the key would go along. body is nil for a request without one.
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
