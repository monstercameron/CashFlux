// SPDX-License-Identifier: MIT

package ai

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
)

// Route says where requests to an AI service go, as the person set it in Settings.
type Route struct {
	// Off means that AI is switched off on this device.
	Off bool
	// Server is the household's server while AI is asked through it, and empty while it is not.
	Server string
	// Address is the one in Settings, and empty for OpenAI.
	Address string
	// Relay is the address on the app's own server that passes requests on to Address, and empty while they go
	// straight there. The key and the answers are the same, and whoever agreed to one way did not to the other.
	Relay string
	// KeyFits reports whether a key was entered or confirmed for an address. An empty key fits all.
	KeyFits func(key, address string) bool
	// Full means that nothing is left of the monthly limit. No request that costs money is begun then,
	// and one that is under way goes on.
	Full bool
	// HasLimit reports whether the household has set a monthly spending limit.
	HasLimit bool
	// BookBroken, when set, records a request that reached the service and did not finish normally
	// (broken off, cancelled, timed out, or empty reply). started is when the request began so it is
	// booked into that month even if the month rolled over while waiting.
	BookBroken func(model string, used Usage, started time.Time)
}

// The reasons a request is not made or is stopped. They are shown to the person.
const (
	refusedOff       = "AI is switched off in Settings, so nothing was sent."
	refusedAddress   = "The address of the AI service in Settings can't be used, so nothing was sent. It has to start with https://, or be on this device or in your own network."
	refusedKey       = "Your key was entered for another address, so nothing was sent. Open Settings and confirm your key for the new address."
	refusedLimit     = "Your monthly limit for AI is reached, so nothing was sent."
	refusedUnpriced  = "The cost of this AI model is not known, so nothing was sent while a monthly limit is set."
	refusedBusyLimit = "Another AI request is already running against your monthly limit, so nothing was sent yet."
	refusedService   = "The settings for AI are not the ones you agreed to any more, so nothing was sent. Please try again."
	stopped          = "The settings for AI were changed, so this request was stopped."
)

// Refused reports whether a message is one of these reasons. It tells the person what to do, so it is
// shown as it is. What a service answers is not.
func Refused(message string) bool {
	return message == refusedOff || message == refusedAddress || message == refusedKey ||
		message == refusedLimit || message == refusedUnpriced || message == refusedBusyLimit ||
		message == refusedService || message == stopped
}

// route is asked before every request. Until SetRoute was called nothing is sent.
var route = func() Route { return Route{Off: true} }

// SetRoute tells this package where requests go. It is asked again for each one.
func SetRoute(current func() Route) { route = current }

// changed is why a request that was under way ends.
var changed = Failure{CauseStopped, stopped}

// notSent is the failure of a request that is not made for one of these reasons.
func notSent(reason string) Failure {
	if reason == refusedOff {
		return Failure{CauseOff, reason}
	}
	return Failure{CauseNotSent, reason}
}

// Pressed is the service that the settings name at this moment, for a request that a person has just asked for
// with a press. byServer is whether it goes through the household's server. It is taken once, when the person
// presses, and passed on to all that follows from that. What the app sends by itself needs the service that
// somebody agreed to before, so callers_test.go lists who may use this.
func Pressed(byServer bool) aiprovider.Service {
	r := route()
	if byServer {
		return aiprovider.ServiceAt(r.Server, true)
	}
	address, err := aiprovider.Address(r.Address)
	if err != nil {
		return ""
	}
	return aiprovider.ServiceAt(address, r.Relay != "")
}

// admit returns the address a request with this key goes to, or why it is not made. Callers cannot
// choose an address, and one that cannot be used is never replaced by another. agreed is the service that
// somebody agreed to for this request: any other gets nothing, and with none nothing is sent.
func admit(key string, agreed aiprovider.Service) (address string, why Failure) {
	r := route()
	if r.Off {
		return "", notSent(refusedOff)
	}
	address, err := aiprovider.Address(r.Address)
	if err != nil {
		return "", notSent(refusedAddress)
	}
	if key != "" && (r.KeyFits == nil || !r.KeyFits(key, address)) {
		return "", notSent(refusedKey)
	}
	if agreed == "" || agreed != aiprovider.ServiceAt(address, r.Relay != "") {
		return "", notSent(refusedService)
	}
	return address, Failure{}
}

// admitServer returns why the household's server at an address is not asked, or nothing.
func admitServer(endpoint string, agreed aiprovider.Service) Failure {
	r := route()
	switch at := aiprovider.ServiceAt(endpoint, true); {
	case r.Off:
		return notSent(refusedOff)
	case agreed == "" || agreed != at || at != aiprovider.ServiceAt(r.Server, true):
		return notSent(refusedService)
	}
	return Failure{}
}

// lookEvery is how often a request that is under way asks whether it may go on.
var lookEvery = 500 * time.Millisecond

// pass is the leave for one request. All its attempts go to one address with one key, and it ends with
// the settings that allowed it.
type pass struct {
	address string
	// relay is the address that it goes to instead, when the app's own server passes it on.
	relay string
	// holds reports whether the settings still allow the request.
	holds func() bool
}

// to is where the request goes: its service, or the server that passes it on.
func (p pass) to() string {
	if p.relay != "" {
		return p.relay
	}
	return p.address
}

// enter returns the leave for a request with this key to the service somebody agreed to, or why it is not made.
// It ends too when the household's server is asked instead from now on.
func enter(key string, agreed aiprovider.Service) (p pass, why Failure) {
	begun := route()
	address, why := admit(key, agreed)
	return pass{address: address, relay: begun.Relay, holds: func() bool {
		now, why := admit(key, agreed)
		current := route()
		return !why.refused() && now == address && current.Server == begun.Server && current.Relay == begun.Relay
	}}, why
}

// enterServer is enter for the household's server.
func enterServer(endpoint string, agreed aiprovider.Service) (p pass, why Failure) {
	return pass{holds: func() bool { return !admitServer(endpoint, agreed).refused() }}, admitServer(endpoint, agreed)
}

// paid passes on the leave for a request that costs money, unless nothing is left of the monthly limit.
func paid(p pass, why Failure) (pass, Failure) {
	if !why.refused() && route().Full {
		why = notSent(refusedLimit)
	}
	return p, why
}

var (
	paidMu     sync.Mutex
	paidInView int
)

// finishPaid releases one reserved paid request and, if it reached the service without completing
// normally, records it via Route.BookBroken.
type finishPaid func(used Usage, reached, completed bool)

func noopFinishPaid(Usage, bool, bool) {}

// paidFor checks the monthly limit, model pricing, and concurrent limit guard before a paid request
// starts, returning a finish callback that must be called when the request ends.
func paidFor(p pass, why Failure, model string) (pass, Failure, finishPaid) {
	p, why = paid(p, why)
	if why.refused() {
		return p, why, noopFinishPaid
	}
	r := route()
	started := time.Now()
	reserved := false
	if r.HasLimit {
		if model != "" {
			if _, ok := PriceOf(model); !ok {
				return p, notSent(refusedUnpriced), noopFinishPaid
			}
		}
		paidMu.Lock()
		if paidInView > 0 {
			paidMu.Unlock()
			return p, notSent(refusedBusyLimit), noopFinishPaid
		}
		paidInView++
		reserved = true
		paidMu.Unlock()
	}
	var once sync.Once
	finish := func(used Usage, reached, completed bool) {
		once.Do(func() {
			if reserved {
				paidMu.Lock()
				paidInView--
				paidMu.Unlock()
			}
			if !completed && reached && r.BookBroken != nil {
				r.BookBroken(model, used, started)
			}
		})
	}
	return p, why, finish
}

// modelOf reads the model name from an encoded JSON request body.
func modelOf(body []byte) string {
	var head struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &head); err != nil {
		return ""
	}
	return head.Model
}

// watch calls end once as soon as the settings no longer allow the request, whoever changed them and
// however. After leave it does not begin to.
func (p pass) watch(end func()) (leave func()) {
	left := make(chan struct{})
	go func() {
		look := time.NewTicker(lookEvery)
		defer look.Stop()
		for {
			select {
			case <-left:
				return
			case <-look.C:
				if !p.holds() {
					end()
					return
				}
			}
		}
	}()
	return func() { close(left) }
}
