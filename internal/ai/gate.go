// SPDX-License-Identifier: MIT

package ai

import (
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
}

// The reasons a request is not made. They are shown to the person.
const (
	refusedOff     = "AI is switched off in Settings, so nothing was sent."
	refusedAddress = "The address of the AI service in Settings can't be used, so nothing was sent. It has to start with https://, or be on this device or in your own network."
	refusedKey     = "Your key was entered for another address, so nothing was sent. Open Settings and confirm your key for the new address."
)

// Refused reports whether a message is one of these reasons. It tells the person what to do, so it is
// shown as it is. What a service answers is not.
func Refused(message string) bool {
	return message == refusedOff || message == refusedAddress || message == refusedKey
}

// route is asked before every request. Until SetRoute was called nothing is sent.
var route = func() Route { return Route{Off: true} }

// SetRoute tells this package where requests go. It is asked again for each one.
func SetRoute(current func() Route) { route = current }

// admit returns the address a request with this key goes to, or why it is not made. Callers cannot
// choose an address, and one that cannot be used is never replaced by another. pressed is set while a
// person tests a key, which works while AI is off.
func admit(key string, pressed bool) (address, refusal string) {
	r := route()
	if r.Off && !pressed {
		return "", refusedOff
	}
	address, err := aiprovider.Address(r.Address)
	if err != nil {
		return "", refusedAddress
	}
	if key != "" && (r.KeyFits == nil || !r.KeyFits(key, address)) {
		return "", refusedKey
	}
	return address, ""
}

// admitServer returns why the household's server is not asked, or nothing.
func admitServer() string {
	if route().Off {
		return refusedOff
	}
	return ""
}
