// SPDX-License-Identifier: MIT

package ai

import "testing"

func setRoute(t *testing.T, r Route) {
	t.Helper()
	old := route
	SetRoute(func() Route { return r })
	t.Cleanup(func() { route = old })
}

func TestNothingIsSentBeforeTheRouteIsKnown(t *testing.T) {
	if address, refusal := admit("sk-1", false); address != "" || refusal != refusedOff {
		t.Fatalf("got %q, %q", address, refusal)
	}
	if admitServer() != refusedOff {
		t.Fatal("the server would be asked")
	}
}

func TestRefused(t *testing.T) {
	for message, want := range map[string]bool{refusedOff: true, refusedAddress: true, refusedKey: true, "": false, "HTTP 500: AI is switched off": false} {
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
		pressed       bool
		address, says string
	}{
		"own address":             {Route{Address: own, KeyFits: fits}, "sk-own", false, own, ""},
		"without a key":           {Route{Address: own, KeyFits: fits}, "", false, own, ""},
		"OpenAI when none is set": {Route{KeyFits: func(string, string) bool { return true }}, "sk-1", false, "https://api.openai.com/v1", ""},
		"off":                     {Route{Off: true, Address: own, KeyFits: fits}, "sk-own", false, "", refusedOff},
		"off, a person tests":     {Route{Off: true, Address: own, KeyFits: fits}, "sk-own", true, own, ""},
		"an address that is not one never becomes OpenAI": {Route{Address: "my-server", KeyFits: fits}, "sk-own", false, "", refusedAddress},
		"the key of another address":                      {Route{Address: "https://other.example/v1", KeyFits: fits}, "sk-own", false, "", refusedKey},
		"the key of another address, a person tests":      {Route{Address: "https://other.example/v1", KeyFits: fits}, "sk-own", true, "", refusedKey},
		"nobody knows about the key":                      {Route{Address: own}, "sk-own", false, "", refusedKey},
	} {
		t.Run(name, func(t *testing.T) {
			setRoute(t, c.route)
			if address, says := admit(c.key, c.pressed); address != c.address || says != c.says {
				t.Fatalf("got %q, %q, want %q, %q", address, says, c.address, c.says)
			}
			if off := admitServer() != ""; off != c.route.Off {
				t.Fatalf("the server is refused: %v", off)
			}
		})
	}
}
