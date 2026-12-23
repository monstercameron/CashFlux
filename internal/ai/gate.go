// SPDX-License-Identifier: MIT

package ai

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
)

// Route says where requests to an AI service go, as the person set it in Settings.
type Route struct {
	// Off means that AI is switched off on this device.
	Off bool
	// Address is the one in Settings, and empty for OpenAI.
	Address string
	// KeyFits reports whether a key was entered or confirmed for an address. An empty key fits all.
	KeyFits func(key, address string) bool
	// Full means that nothing is left of the monthly limit. No request that costs money is begun then,
	// and one that is under way goes on.
	Full bool
}

// The reasons a request is not made or is stopped. They are shown to the person.
const (
	refusedOff     = "AI is switched off in Settings, so nothing was sent."
	refusedAddress = "The address of the AI service in Settings can't be used, so nothing was sent. It has to start with https://, or be on this device or in your own network."
	refusedKey     = "Your key was entered for another address, so nothing was sent. Open Settings and confirm your key for the new address."
	refusedLimit   = "Your monthly limit for AI is reached, so nothing was sent."
	stopped        = "The settings for AI were changed, so this request was stopped."
)

// Refused reports whether a message is one of these reasons. It tells the person what to do, so it is
// shown as it is. What a service answers is not.
func Refused(message string) bool {
	return message == refusedOff || message == refusedAddress || message == refusedKey || message == refusedLimit || message == stopped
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

// admit returns the address a request with this key goes to, or why it is not made. Callers cannot
// choose an address, and one that cannot be used is never replaced by another. Only TryKey goes past
// this, because switching AI on needs its answer.
func admit(key string) (address string, why Failure) {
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
	return address, Failure{}
}

// admitServer returns why the household's server is not asked, or nothing.
func admitServer() Failure {
	if route().Off {
		return notSent(refusedOff)
	}
	return Failure{}
}

// lookEvery is how often a request that is under way asks whether it may go on.
var lookEvery = 500 * time.Millisecond

// pass is the leave for one request. All its attempts go to one address with one key, and it ends with
// the settings that allowed it.
type pass struct {
	address string
	// holds reports whether the settings still allow the request.
	holds func() bool
}

// enter returns the leave for a request with this key, or why it is not made.
func enter(key string) (p pass, why Failure) {
	address, why := admit(key)
	return pass{address: address, holds: func() bool {
		now, why := admit(key)
		return !why.refused() && now == address
	}}, why
}

// enterServer is enter for the household's server.
func enterServer() (p pass, why Failure) {
	return pass{holds: func() bool { return !admitServer().refused() }}, admitServer()
}

// paid passes on the leave for a request that costs money, unless nothing is left of the monthly limit.
func paid(p pass, why Failure) (pass, Failure) {
	if !why.refused() && route().Full {
		why = notSent(refusedLimit)
	}
	return p, why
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
