// SPDX-License-Identifier: MIT

package ai

import (
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
)

const home = "https://home.example"

func direct(address string) aiprovider.Service { return aiprovider.ServiceAt(address, false) }

func byServer(address string) aiprovider.Service { return aiprovider.ServiceAt(address, true) }

func setRoute(t *testing.T, r Route) {
	t.Helper()
	old := route
	SetRoute(func() Route { return r })
	t.Cleanup(func() { route = old })
}

func TestNothingIsSentBeforeTheRouteIsKnown(t *testing.T) {
	if address, why := admit("sk-1", direct("https://api.openai.com/v1")); address != "" || why != notSent(refusedOff) {
		t.Fatalf("got %q, %+v", address, why)
	}
	if admitServer(home, byServer(home)) != notSent(refusedOff) {
		t.Fatal("the server would be asked")
	}
}

func TestRefused(t *testing.T) {
	for message, want := range map[string]bool{refusedOff: true, refusedAddress: true, refusedKey: true, refusedLimit: true, refusedService: true, changed.Message: true, "": false, "HTTP 500: AI is switched off": false} {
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
			c.route.Server = home
			setRoute(t, c.route)
			if address, says := admit(c.key, Pressed(false)); address != c.address || says.Message != c.says || says.refused() != (c.says != "") {
				t.Fatalf("got %q, %+v, want %q, %q", address, says, c.address, c.says)
			}
			if off := admitServer(home, Pressed(true)).refused(); off != c.route.Off {
				t.Fatalf("the server is refused: %v", off)
			}
		})
	}
}

// With nothing left of the monthly limit no request that costs money begins (#577). What is under way
// goes on, because it is paid for already, and the list of models costs nothing.
func TestTheMonthlyLimit(t *testing.T) {
	r := Route{Server: home, Address: "http://localhost:11434/v1", KeyFits: func(string, string) bool { return true }}
	setRoute(t, r)
	agreed := direct(r.Address)
	p, why := paid(enter("sk-own", agreed))
	server, whyServer := paid(enterServer(home, byServer(home)))
	if why.refused() || whyServer.refused() {
		t.Fatalf("%+v, %+v", why, whyServer)
	}
	r.Full = true
	SetRoute(func() Route { return r })
	if !p.holds() || !server.holds() {
		t.Error("a request that is under way is ended")
	}
	if _, why := enter("sk-own", agreed); why.refused() {
		t.Errorf("the models cannot be listed: %+v", why)
	}
	_, why = paid(enter("sk-own", agreed))
	_, whyServer = paid(enterServer(home, byServer(home)))
	if why != notSent(refusedLimit) || whyServer != notSent(refusedLimit) {
		t.Errorf("%+v, %+v", why, whyServer)
	}
	r.Off = true
	if _, why := paid(enter("sk-own", agreed)); why != notSent(refusedOff) {
		t.Errorf("%+v", why)
	}
}

// A request ends with the settings that allowed it, whatever was changed.
func TestARequestEndsWithItsSettings(t *testing.T) {
	const own = "http://localhost:11434/v1"
	every := lookEvery
	lookEvery = time.Millisecond
	t.Cleanup(func() { lookEvery = every })
	agreed := direct(own)
	allowed := Route{Server: home, Address: own, KeyFits: func(key, _ string) bool { return key == "sk-own" }}
	for name, changed := range map[string]Route{
		"AI off":             {Off: true, Server: home, Address: own, KeyFits: allowed.KeyFits},
		"another address":    {Server: home, Address: "https://other.example/v1", KeyFits: func(string, string) bool { return true }},
		"no key any more":    {Server: home, Address: own, KeyFits: func(string, string) bool { return false }},
		"no server any more": {Address: own, KeyFits: allowed.KeyFits},
		"another server":     {Server: "https://other.example", Address: own, KeyFits: allowed.KeyFits},
	} {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			now := allowed
			SetRoute(func() Route { mu.Lock(); defer mu.Unlock(); return now })
			t.Cleanup(func() { SetRoute(func() Route { return Route{Off: true} }) })
			p, why := enter("sk-own", agreed)
			if why.refused() || p.address != own || !p.holds() {
				t.Fatalf("%+v, %+v", p, why)
			}
			ended := make(chan struct{}, 2)
			leave := p.watch(func() { ended <- struct{}{} })
			defer leave()
			left := p.watch(func() { t.Error("a request that is over was ended") })
			left()
			server, why := enterServer(home, byServer(home))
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
			if p.holds() || server.holds() != (!changed.Off && changed.Server == home) {
				t.Errorf("may go on: %v, %v", p.holds(), server.holds())
			}
		})
	}
}

// What somebody agreed to holds for one service, and when nobody agreed to any, nothing is sent.
func TestAnAgreementHoldsForOneService(t *testing.T) {
	const own = "http://localhost:11434/v1"
	setRoute(t, Route{Server: home, Address: own + "/", KeyFits: func(string, string) bool { return true }})
	for name, agreed := range map[string]aiprovider.Service{
		"none": "", "another address": direct("https://other.example/v1"), "a server there": byServer(own), "the address of the server": direct(home), "something else": own,
	} {
		if address, why := admit("sk-own", agreed); address != "" || why != notSent(refusedService) {
			t.Errorf("%s: %q, %+v", name, address, why)
		}
		if why := admitServer(home, agreed); why != notSent(refusedService) {
			t.Errorf("%s, by the server: %+v", name, why)
		}
	}
	if why := admitServer("https://other.example", byServer("https://other.example")); why != notSent(refusedService) {
		t.Errorf("a server that is not the one of the settings: %+v", why)
	}
	if Pressed(false) != direct(own) || Pressed(true) != byServer(home) {
		t.Errorf("a press agrees to %q and %q", Pressed(false), Pressed(true))
	}
	setRoute(t, Route{Address: "my-server"})
	if Pressed(false) != "" || Pressed(true) != "" {
		t.Error("a press agrees to a service that there is not")
	}
	if why := admitServer("", ""); why != notSent(refusedService) {
		t.Errorf("no server at all: %+v", why)
	}
}

// A request through the app's own server needs an agreement of its own, and goes to that server.
func TestThroughTheRelay(t *testing.T) {
	const openAI, relay = "https://api.openai.com/v1", "https://home.example/v1/relay/openai"
	fits := func(string, string) bool { return true }
	setRoute(t, Route{Relay: relay, KeyFits: fits})
	if _, why := enter("sk-1", direct(openAI)); why != notSent(refusedService) {
		t.Errorf("agreed to for the direct way: %+v", why)
	}
	p, why := enter("sk-1", byServer(openAI))
	if why.refused() || p.to() != relay || !p.holds() || Pressed(false) != byServer(openAI) {
		t.Errorf("goes to %q, %+v", p.to(), why)
	}
	setRoute(t, Route{KeyFits: fits})
	if p.holds() {
		t.Error("it goes on after the switch was turned")
	}
	if p, why := enter("sk-1", direct(openAI)); why.refused() || p.to() != openAI {
		t.Errorf("goes to %q, %+v", p.to(), why)
	}
}

func TestPaidForLimitUnpricedConcurrentAndBroken(t *testing.T) {
	const own = "http://localhost:11434/v1"
	var brokenModel string
	var brokenUsed Usage
	var brokenAt time.Time
	r := Route{
		Address:  own,
		KeyFits:  func(string, string) bool { return true },
		HasLimit: true,
		BookBroken: func(model string, used Usage, started time.Time) {
			brokenModel, brokenUsed, brokenAt = model, used, started
		},
	}
	setRoute(t, r)
	agreed := direct(own)

	// Unpriced model is refused when a monthly limit is set.
	p, why := enter("sk", agreed)
	if _, fail, _ := paidFor(p, why, "unknown-model"); fail != notSent(refusedUnpriced) {
		t.Fatalf("unpriced model: got %+v, want refusedUnpriced", fail)
	}

	// First priced request reserves the slot; a second concurrent one is refused.
	p1, why1 := enter("sk", agreed)
	_, fail1, finish1 := paidFor(p1, why1, "gpt-5.4-mini")
	if fail1.refused() {
		t.Fatalf("first request refused: %+v", fail1)
	}
	p2, why2 := enter("sk", agreed)
	if _, fail2, _ := paidFor(p2, why2, "gpt-5.4-mini"); fail2 != notSent(refusedBusyLimit) {
		t.Fatalf("concurrent request: got %+v, want refusedBusyLimit", fail2)
	}

	// Finishing a broken (reached, not completed) request releases the slot and calls BookBroken.
	used := Usage{PromptTokens: 12, CompletionTokens: 3, TotalTokens: 15}
	finish1(used, true, false)
	if brokenModel != "gpt-5.4-mini" || brokenUsed != used || brokenAt.IsZero() {
		t.Fatalf("BookBroken got (%q, %+v, %v)", brokenModel, brokenUsed, brokenAt)
	}

	// A completed request releases the slot without calling BookBroken.
	brokenModel = ""
	p3, why3 := enter("sk", agreed)
	_, fail3, finish3 := paidFor(p3, why3, "gpt-5.4-mini")
	if fail3.refused() {
		t.Fatalf("request after release refused: %+v", fail3)
	}
	finish3(used, true, true)
	if brokenModel != "" {
		t.Fatalf("BookBroken called on completed request: %q", brokenModel)
	}
}
