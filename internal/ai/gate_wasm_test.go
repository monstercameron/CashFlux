// SPDX-License-Identifier: MIT

//go:build js && wasm

package ai

import (
	"strings"
	"syscall/js"
	"testing"
)

// senders are all functions that can make a request leave the app.
func senders(key string, refused func(string)) map[string]func() {
	text := func(string, Usage) {}
	message := func(Message, Usage) {}
	talk := []Message{{Role: RoleUser, Content: "Hello"}}
	schema := []byte(`{"type":"object"}`)
	const picture = "data:image/png;base64,AA=="
	return map[string]func(){
		"FetchModels":              func() { FetchModels(key, func([]string) {}, refused) },
		"SendChat":                 func() { SendChat(key, "m", talk, 0, text, refused) },
		"SendStructuredChat":       func() { SendStructuredChat(key, "m", talk, ChatOptions{}, "s", schema, text, refused) },
		"SendChatTools":            func() { SendChatTools(key, "m", talk, 0, "", nil, message, refused) },
		"SendVisionChat":           func() { SendVisionChat(key, "m", "a", "b", picture, 0, text, refused) },
		"SendStructuredVisionChat": func() { SendStructuredVisionChat(key, "m", "a", "b", picture, 0, "s", schema, text, refused) },
		"SendStructuredFileChat": func() {
			SendStructuredFileChat(key, "m", "a", "b", "f.pdf", "data:application/pdf;base64,AA==", 0, "s", schema, text, refused)
		},
		"SendResponsesWebSearch": func() { SendResponsesWebSearch(key, "m", "a", text, refused) },
		"SendResponsesChatTools": func() { SendResponsesChatTools(key, "m", talk, 0, "", nil, message, refused) },
		"SendResponsesChatToolsStreaming": func() {
			SendResponsesChatToolsStreaming(key, "m", talk, 0, "", nil, func(string) {}, message, refused)
		},
	}
}

func TestEveryRequestGoesThroughTheGate(t *testing.T) {
	var asked []string
	fetch := js.Global().Get("fetch")
	fake := js.FuncOf(func(_ js.Value, args []js.Value) any {
		asked = append(asked, args[0].String())
		// A promise that never settles: only the address matters here.
		return js.Global().Get("Promise").New(js.Global().Get("Function").New())
	})
	js.Global().Set("fetch", fake)
	t.Cleanup(func() { js.Global().Set("fetch", fetch); fake.Release() })

	const own = "http://localhost:11434/v1"
	fits := func(key, address string) bool { return key == "sk-own" && address == own }
	for name, c := range map[string]struct {
		route Route
		says  string
	}{
		"own address":     {Route{Address: own, KeyFits: fits}, ""},
		"off":             {Route{Off: true, Address: own, KeyFits: fits}, refusedOff},
		"no address":      {Route{Address: "my-server", KeyFits: fits}, refusedAddress},
		"another address": {Route{Address: "https://other.example", KeyFits: fits}, refusedKey},
	} {
		setRoute(t, c.route)
		refused := ""
		for sender, send := range senders("sk-own", func(s string) { refused = s }) {
			asked, refused = nil, ""
			send()
			if refused != c.says {
				t.Errorf("%s, %s: said %q, want %q", name, sender, refused, c.says)
			}
			if c.says != "" && len(asked) != 0 || c.says == "" && (len(asked) != 1 || !strings.HasPrefix(asked[0], own+"/")) {
				t.Errorf("%s, %s: asked %v", name, sender, asked)
			}
		}
		refused = ""
		SendProxyChat("https://server.example", "token", "m", nil, 0, func(string, Usage) {}, func(s string) { refused = s })()
		if off := refused == refusedOff; off != c.route.Off {
			t.Errorf("%s: the server said %q", name, refused)
		}
		refused = ""
		FetchProxyModels("https://server.example", "token", func([]string) {}, func(s string) { refused = s })()
		if off := refused == refusedOff; off != c.route.Off {
			t.Errorf("%s: the list of the server said %q", name, refused)
		}
	}
	setRoute(t, Route{Off: true, Address: own, KeyFits: fits})
	asked = nil
	TestKey("sk-own", func([]string) {}, func(s string) { t.Errorf("testing a key while AI is off: %s", s) })
	if len(asked) != 1 || asked[0] != own+"/models" {
		t.Errorf("testing a key asked %v", asked)
	}
}
