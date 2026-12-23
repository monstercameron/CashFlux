// SPDX-License-Identifier: MIT

//go:build js && wasm

package ai

import (
	"strings"
	"syscall/js"
	"testing"
	"time"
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
		"AskStructured":          func() { AskStructured(key, "m", talk, ChatOptions{}, "s", schema, text, told(refused)) },
		"AskAboutPicture":        func() { AskAboutPicture(key, "m", "a", "b", picture, ChatOptions{}, "s", schema, text, told(refused)) },
		"AskAboutFile": func() {
			AskAboutFile(key, "m", "a", "b", "f.pdf", "data:application/pdf;base64,AA==", ChatOptions{}, "s", schema, text, told(refused))
		},
		"Search":                 func() { Search(key, "m", "a", text, told(refused)) },
		"SendResponsesChatTools": func() { SendResponsesChatTools(key, "m", talk, 0, "", nil, message, refused) },
		"SendAnswerStreaming": func() {
			SendAnswerStreaming(key, "m", talk, 0, "", nil, 100, func(string) {}, message, told(refused))
		},
		"SendResponsesChatToolsStreaming": func() {
			SendResponsesChatToolsStreaming(key, "m", talk, 0, "", nil, func(string) {}, message, refused)
		},
	}
}

// answering makes fetch answer with a status, and returns the requests with their options.
func answering(t *testing.T, status int, body string) *[][2]js.Value {
	t.Helper()
	asked := &[][2]js.Value{}
	real := js.Global().Get("fetch")
	fake := js.FuncOf(func(_ js.Value, args []js.Value) any {
		*asked = append(*asked, [2]js.Value{args[0], args[1]})
		answer := js.Global().Get("Response").New(body, map[string]any{"status": status})
		return js.Global().Get("Promise").Call("resolve", answer)
	})
	js.Global().Set("fetch", fake)
	t.Cleanup(func() { js.Global().Set("fetch", real); fake.Release() })
	return asked
}

const ownService = "http://localhost:11434/v1"

func ownRoute() Route {
	return Route{Address: ownService, KeyFits: func(key, _ string) bool { return key == "sk-own" }}
}

// A second attempt asks the settings again, and goes nowhere when they changed in between.
func TestASecondAttemptAsksTheSettings(t *testing.T) {
	for name, next := range map[string]Route{
		"AI off":          {Off: true},
		"another address": {Address: "https://other.example/v1", KeyFits: func(string, string) bool { return true }},
	} {
		for sender, path := range map[string]string{"SendChat": "/chat/completions", "SendResponsesWebSearch": "/responses"} {
			t.Run(name+", "+sender, func(t *testing.T) {
				every := lookEvery
				lookEvery = time.Hour // so that the attempt itself has to ask
				t.Cleanup(func() { lookEvery = every })
				asked := answering(t, 503, "")
				setRoute(t, ownRoute())
				said := make(chan string, 2)
				senders("sk-own", func(message string) { said <- message })[sender]()
				time.Sleep(100 * time.Millisecond) // the first answer is there, and the wait goes on
				SetRoute(func() Route { return next })
				if message := <-said; message != changed.Message {
					t.Errorf("it said %q", message)
				}
				if len(*asked) != 1 || (*asked)[0][0].String() != ownService+path {
					t.Errorf("%d requests were made", len(*asked))
				}
			})
		}
	}
}

// Without a change there is a second attempt, to the same address.
func TestASecondAttempt(t *testing.T) {
	asked := answering(t, 503, "")
	setRoute(t, ownRoute())
	said := make(chan string, 2)
	senders("sk-own", func(message string) { said <- message })["SendChat"]()
	if message := <-said; !strings.HasPrefix(message, ownService) || len(*asked) != 2 || (*asked)[1][0].String() != (*asked)[0][0].String() {
		t.Errorf("%d requests, and it said %q", len(*asked), message)
	}
}

// aRetry is longer than RetryDelayMS makes a function wait before its second attempt.
const aRetry = 700 * time.Millisecond

// begun is a talk whose first piece is there and whose answer goes on.
type begun struct {
	asked  []js.Value // the options of each request
	said   chan string
	cancel func()
}

func beginTalk(t *testing.T) *begun {
	t.Helper()
	talk := &begun{said: make(chan string, 4)}
	real := js.Global().Get("fetch")
	begin := js.FuncOf(func(_ js.Value, args []js.Value) any {
		event := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"You \"}\n\n"
		args[0].Call("enqueue", js.Global().Get("TextEncoder").New().Call("encode", event))
		return nil // the answer goes on, so the stream stays open
	})
	fake := js.FuncOf(func(_ js.Value, args []js.Value) any {
		talk.asked = append(talk.asked, args[1])
		stream := js.Global().Get("ReadableStream").New(map[string]any{"start": begin})
		return js.Global().Get("Promise").Call("resolve", js.Global().Get("Response").New(stream))
	})
	js.Global().Set("fetch", fake)
	t.Cleanup(func() { js.Global().Set("fetch", real); fake.Release(); begin.Release() })
	setRoute(t, ownRoute())
	pieces := make(chan string, 4)
	talk.cancel = SendAnswerStreaming("sk-own", "m", []Message{{Role: RoleUser, Content: "Hello"}}, 0, "", nil, 100,
		func(piece string) { pieces <- piece }, func(Message, Usage) { talk.said <- "an answer" }, func(why Failure) { talk.said <- why.Message })
	if piece := <-pieces; piece != "You " {
		t.Fatalf("%q", piece)
	}
	return talk
}

// What is under way ends when AI is switched off, and what came in until then stays.
func TestSwitchingOffEndsAStream(t *testing.T) {
	every := lookEvery
	lookEvery = 5 * time.Millisecond
	t.Cleanup(func() { lookEvery = every })
	talk := beginTalk(t)
	SetRoute(func() Route { return Route{Off: true} })
	if message := <-talk.said; message != changed.Message || !talk.asked[0].Get("signal").Get("aborted").Bool() {
		t.Errorf("it said %q", message)
	}
	time.Sleep(20 * time.Millisecond)
	if len(talk.said) != 0 || len(talk.asked) != 1 {
		t.Errorf("then it said %d things more, after %d requests", len(talk.said), len(talk.asked))
	}
}

// Who stops an answer half way ends the request, and no other one follows.
func TestStoppingEndsAStream(t *testing.T) {
	talk := beginTalk(t)
	talk.cancel()
	if !talk.asked[0].Get("signal").Get("aborted").Bool() {
		t.Error("the request goes on")
	}
	time.Sleep(aRetry)
	if len(talk.said) != 0 || len(talk.asked) != 1 {
		t.Errorf("it said %d things, after %d requests", len(talk.said), len(talk.asked))
	}
}

// A talk that fails is not tried a second time by itself.
func TestATalkIsNotRepeated(t *testing.T) {
	for _, status := range []int{429, 503} {
		asked := answering(t, status, "")
		setRoute(t, ownRoute())
		said := make(chan string, 2)
		senders("sk-own", func(message string) { said <- message })["SendAnswerStreaming"]()
		if message := <-said; message == "" {
			t.Errorf("%d: no reason", status)
		}
		time.Sleep(aRetry)
		if len(said) != 0 || len(*asked) != 1 {
			t.Errorf("%d: %d requests", status, len(*asked))
		}
	}
}

// Whatever costs money is not sent when nothing is left of the monthly limit (#577).
func TestNothingPaidIsSentOverTheLimit(t *testing.T) {
	asked := answering(t, 400, "")
	full := ownRoute()
	full.Full = true
	setRoute(t, full)
	said := ""
	send := senders("sk-own", func(message string) { said = message })
	send["SendProxyChat"] = func() {
		SendProxyChat("https://home.example", "token", "m", []Message{{Role: RoleUser, Content: "Hello"}}, 0, func(string, Usage) {}, func(message string) { said = message })
	}
	delete(send, "FetchModels")
	for sender, begin := range send {
		said = ""
		begin()
		if said != refusedLimit || len(*asked) != 0 {
			t.Errorf("%s: %d requests, and it said %q", sender, len(*asked), said)
		}
	}
}

// Every request has the options that keep it at its address.
func TestEveryRequestKeepsToItsAddress(t *testing.T) {
	asked := answering(t, 400, "")
	setRoute(t, ownRoute())
	send := senders("sk-own", func(string) {})
	send["TryKey"] = func() { TryKey(ownService, "sk-new", func([]string) {}, func(Failure) {}) }
	for sender, begin := range send {
		*asked = nil
		begin()
		if len(*asked) != 1 {
			t.Fatalf("%s: %d requests", sender, len(*asked))
		}
		for option, want := range map[string]string{"redirect": "error", "credentials": "omit", "referrerPolicy": "no-referrer", "cache": "no-store"} {
			if got := (*asked)[0][1].Get(option); got.IsUndefined() || got.String() != want {
				t.Errorf("%s: %s is %v", sender, option, got)
			}
		}
	}
	time.Sleep(20 * time.Millisecond) // the answers come in before fetch is the real one again
}

// OpenAI is told not to keep a chat completion, and other services do not get the word.
func TestACompletionIsNotKept(t *testing.T) {
	asked := answering(t, 400, "")
	for address, told := range map[string]bool{"": true, ownService: false} {
		setRoute(t, Route{Address: address, KeyFits: func(string, string) bool { return true }})
		*asked = nil
		senders("sk-own", func(string) {})["SendChat"]()
		if len(*asked) != 1 || strings.Contains((*asked)[0][1].Get("body").String(), `"store":false`) != told {
			t.Errorf("%q: %d requests", address, len(*asked))
		}
	}
	time.Sleep(20 * time.Millisecond) // as above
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
	// Switching AI on asks with the new key first, at the address that is on the page and at no other.
	setRoute(t, Route{Off: true, Address: "https://other.example", KeyFits: fits})
	asked = nil
	TryKey(own+"/", "sk-new", func([]string) {}, func(why Failure) { t.Errorf("switching AI on: %+v", why) })
	if len(asked) != 1 || asked[0] != own+"/models" {
		t.Errorf("trying a key asked %v", asked)
	}
	refused := ""
	TryKey("my-server", "sk-new", func([]string) {}, told(func(s string) { refused = s }))
	if len(asked) != 1 || refused != refusedAddress {
		t.Errorf("an address that is not one asked %v and said %q", asked, refused)
	}
}
