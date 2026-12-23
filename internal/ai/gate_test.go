// SPDX-License-Identifier: MIT

package ai

import (
	"sync"
	"testing"
	"time"
)

func setRoute(t *testing.T, r Route) {
	t.Helper()
	old := route
	SetRoute(func() Route { return r })
	t.Cleanup(func() { route = old })
}

func TestNothingIsSentBeforeTheRouteIsKnown(t *testing.T) {
	if address, why := admit("sk-1"); address != "" || why != notSent(refusedOff) {
		t.Fatalf("got %q, %+v", address, why)
	}
	if admitServer() != notSent(refusedOff) {
		t.Fatal("the server would be asked")
	}
}

func TestRefused(t *testing.T) {
	for message, want := range map[string]bool{refusedOff: true, refusedAddress: true, refusedKey: true, refusedLimit: true, changed.Message: true, "": false, "HTTP 500: AI is switched off": false} {
		if Refused(message) != want {
			t.Errorf("%q: got %v", message, !want)
		}
	}
}

func TestAdmit(t *testing.T) {
	const own = "http://localhost:11434/v1"
	fits := func(key, address string) bool { return key == "" || key == "sk-own" && address == own }
	for name, c := range map[string]struct {
		route         Route
		key           string
		address, says string
	}{
		"own address":             {Route{Address: own, KeyFits: fits}, "sk-own", own, ""},
		"without a key":           {Route{Address: own, KeyFits: fits}, "", own, ""},
		"OpenAI when none is set": {Route{KeyFits: func(string, string) bool { return true }}, "sk-1", "https://api.openai.com/v1", ""},
		"off":                     {Route{Off: true, Address: own, KeyFits: fits}, "sk-own", "", refusedOff},
		"an address that is not one never becomes OpenAI": {Route{Address: "my-server", KeyFits: fits}, "sk-own", "", refusedAddress},
		"the key of another address":                      {Route{Address: "https://other.example/v1", KeyFits: fits}, "sk-own", "", refusedKey},
		"nobody knows about the key":                      {Route{Address: own}, "sk-own", "", refusedKey},
	} {
		t.Run(name, func(t *testing.T) {
			setRoute(t, c.route)
			if address, says := admit(c.key); address != c.address || says.Message != c.says || says.refused() != (c.says != "") {
				t.Fatalf("got %q, %+v, want %q, %q", address, says, c.address, c.says)
			}
			if off := admitServer().refused(); off != c.route.Off {
				t.Fatalf("the server is refused: %v", off)
			}
		})
	}
}

// With nothing left of the monthly limit no request that costs money begins (#577). What is under way
// goes on, because it is paid for already, and the list of models costs nothing.
func TestTheMonthlyLimit(t *testing.T) {
	r := Route{Address: "http://localhost:11434/v1", KeyFits: func(string, string) bool { return true }}
	setRoute(t, r)
	p, why := paid(enter("sk-own"))
	server, whyServer := paid(enterServer())
	if why.refused() || whyServer.refused() {
		t.Fatalf("%+v, %+v", why, whyServer)
	}
	r.Full = true
	SetRoute(func() Route { return r })
	if !p.holds() || !server.holds() {
		t.Error("a request that is under way is ended")
	}
	if _, why := enter("sk-own"); why.refused() {
		t.Errorf("the models cannot be listed: %+v", why)
	}
	_, why = paid(enter("sk-own"))
	_, whyServer = paid(enterServer())
	if why != notSent(refusedLimit) || whyServer != notSent(refusedLimit) {
		t.Errorf("%+v, %+v", why, whyServer)
	}
	r.Off = true
	if _, why := paid(enter("sk-own")); why != notSent(refusedOff) {
		t.Errorf("%+v", why)
	}
}

// A request ends with the settings that allowed it, whatever was changed.
func TestARequestEndsWithItsSettings(t *testing.T) {
	const own = "http://localhost:11434/v1"
	every := lookEvery
	lookEvery = time.Millisecond
	t.Cleanup(func() { lookEvery = every })
	allowed := Route{Address: own, KeyFits: func(key, _ string) bool { return key == "sk-own" }}
	for name, changed := range map[string]Route{
		"AI off":          {Off: true, Address: own, KeyFits: allowed.KeyFits},
		"another address": {Address: "https://other.example/v1", KeyFits: allowed.KeyFits},
		"no key any more": {Address: own, KeyFits: func(string, string) bool { return false }},
	} {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			now := allowed
			SetRoute(func() Route { mu.Lock(); defer mu.Unlock(); return now })
			t.Cleanup(func() { SetRoute(func() Route { return Route{Off: true} }) })
			p, why := enter("sk-own")
			if why.refused() || p.address != own || !p.holds() {
				t.Fatalf("%+v, %+v", p, why)
			}
			ended := make(chan struct{}, 2)
			leave := p.watch(func() { ended <- struct{}{} })
			defer leave()
			left := p.watch(func() { t.Error("a request that is over was ended") })
			left()
			server, why := enterServer()
			if why.refused() {
				t.Fatal(why)
			}
			mu.Lock()
			now = changed
			mu.Unlock()
			select {
			case <-ended:
			case <-time.After(5 * time.Second):
				t.Fatal("it was not ended")
			}
			if p.holds() || server.holds() == changed.Off {
				t.Errorf("may go on: %v, %v", p.holds(), server.holds())
			}
		})
	}
}
