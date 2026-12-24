// SPDX-License-Identifier: MIT

//go:build js && wasm

package ai

import (
	"maps"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/rpcworker"
)

// senders are all functions that make a request to the address in Settings, for a service that somebody agreed
// to. TestEverySenderIsHere holds that none is missing.
func senders(agreed aiprovider.Service, key string, refused func(string)) map[string]func() (cancel func()) {
	text := func(string, Usage) {}
	message := func(Message, Usage) {}
	piece := func(string) {}
	talk := []Message{{Role: RoleUser, Content: "Hello"}}
	schema := []byte(`{"type":"object"}`)
	const picture, file = "data:image/png;base64,AA==", "data:application/pdf;base64,AA=="
	return map[string]func() func(){
		"FetchModels": func() func() { return FetchModels(agreed, key, func([]string) {}, refused) },
		"SendChat":    func() func() { return SendChat(agreed, key, "m", talk, 0, text, refused) },
		"SendStructuredChat": func() func() {
			return SendStructuredChat(agreed, key, "m", talk, ChatOptions{}, "s", schema, text, refused)
		},
		"SendChatTools":  func() func() { return SendChatTools(agreed, key, "m", talk, 0, "", nil, message, refused) },
		"SendVisionChat": func() func() { return SendVisionChat(agreed, key, "m", "a", "b", picture, 0, text, refused) },
		"SendStructuredVisionChat": func() func() {
			return SendStructuredVisionChat(agreed, key, "m", "a", "b", picture, 0, "s", schema, text, refused)
		},
		"SendStructuredVisionChatWithOptions": func() func() {
			return SendStructuredVisionChatWithOptions(agreed, key, "m", "a", "b", picture, ChatOptions{}, "s", schema, text, refused)
		},
		"SendStructuredFileChat": func() func() {
			return SendStructuredFileChat(agreed, key, "m", "a", "b", "f.pdf", file, 0, "s", schema, text, refused)
		},
		"SendStructuredFileChatWithOptions": func() func() {
			return SendStructuredFileChatWithOptions(agreed, key, "m", "a", "b", "f.pdf", file, ChatOptions{}, "s", schema, text, refused)
		},
		"SendResponsesWebSearch": func() func() { return SendResponsesWebSearch(agreed, key, "m", "a", text, refused) },
		"AskStructured": func() func() {
			return AskStructured(agreed, key, "m", talk, ChatOptions{}, "s", schema, text, told(refused))
		},
		"AskAboutPicture": func() func() {
			return AskAboutPicture(agreed, key, "m", "a", "b", picture, ChatOptions{}, "s", schema, text, told(refused))
		},
		"AskAboutFile": func() func() {
			return AskAboutFile(agreed, key, "m", "a", "b", "f.pdf", file, ChatOptions{}, "s", schema, text, told(refused))
		},
		"Search":                 func() func() { return Search(agreed, key, "m", "a", text, told(refused)) },
		"SendResponsesChatTools": func() func() { return SendResponsesChatTools(agreed, key, "m", talk, 0, "", nil, message, refused) },
		"SendAnswerStreaming": func() func() {
			return SendAnswerStreaming(agreed, key, "m", talk, 0, "", nil, 100, piece, message, told(refused))
		},
		"SendResponsesChatToolsStreaming": func() func() {
			return SendResponsesChatToolsStreaming(agreed, key, "m", talk, 0, "", nil, piece, message, refused)
		},
	}
}

// serverSenders are all functions that make a request to the household's server.
func serverSenders(agreed aiprovider.Service, endpoint string, refused func(string)) map[string]func() (cancel func()) {
	text := func(string, Usage) {}
	message := func(Message, Usage) {}
	piece := func(string) {}
	talk := []Message{{Role: RoleUser, Content: "Hello"}}
	schema := []byte(`{"type":"object"}`)
	const picture = "data:image/png;base64,AA=="
	return map[string]func() func(){
		"FetchProxyModels": func() func() { return FetchProxyModels(agreed, endpoint, "token", func([]string) {}, refused) },
		"SendProxyChat":    func() func() { return SendProxyChat(agreed, endpoint, "token", "m", talk, 0, text, refused) },
		"AskProxy":         func() func() { return AskProxy(agreed, endpoint, "token", "m", talk, 0, text, told(refused)) },
		"SendProxyChatTools": func() func() {
			return SendProxyChatTools(agreed, endpoint, "token", "m", talk, 0, "", nil, message, refused)
		},
		"SendProxyChatToolsStreaming": func() func() {
			return SendProxyChatToolsStreaming(agreed, endpoint, "token", "m", talk, 0, "", nil, piece, message, refused)
		},
		"SendProxyAnswerStreaming": func() func() {
			return SendProxyAnswerStreaming(agreed, endpoint, "token", "m", talk, 0, "", nil, piece, message, told(refused))
		},
		"SendProxyStructuredVisionChat": func() func() {
			return SendProxyStructuredVisionChat(agreed, endpoint, "token", "m", "a", "b", picture, 0, "s", schema, text, refused)
		},
		"AskProxyAboutPicture": func() func() {
			return AskProxyAboutPicture(agreed, endpoint, "token", "m", "a", "b", picture, 0, "s", schema, text, told(refused))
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
				senders(direct(ownService), "sk-own", func(message string) { said <- message })[sender]()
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
	senders(direct(ownService), "sk-own", func(message string) { said <- message })["SendChat"]()
	if message := <-said; !strings.HasPrefix(message, ownService) || len(*asked) != 2 || (*asked)[1][0].String() != (*asked)[0][0].String() {
		t.Errorf("%d requests, and it said %q", len(*asked), message)
	}
}

// aRetry is longer than RetryDelayMS makes a function wait before its second attempt.
const aRetry = 700 * time.Millisecond

// A request that says how long its answer may take is sent once, whatever goes wrong.
func TestARequestWithItsOwnTimeIsSentOnce(t *testing.T) {
	options := ChatOptions{Within: time.Minute}
	for _, status := range []int{429, 500, 502, 503} {
		for name, send := range map[string]func(failed func(Failure)) func(){
			"texts": func(failed func(Failure)) func() {
				return AskStructured(direct(ownService), "sk-own", "m", nil, options, "s", []byte("{}"), func(string, Usage) {}, failed)
			},
			"a picture": func(failed func(Failure)) func() {
				return AskAboutPicture(direct(ownService), "sk-own", "m", "", "", "data:,", options, "s", []byte("{}"), func(string, Usage) {}, failed)
			},
			"a file": func(failed func(Failure)) func() {
				return AskAboutFile(direct(ownService), "sk-own", "m", "", "", "a.pdf", "data:,", options, "s", []byte("{}"), func(string, Usage) {}, failed)
			},
		} {
			asked := answering(t, status, "")
			setRoute(t, ownRoute())
			said := make(chan Failure, 2)
			send(func(why Failure) { said <- why })
			if why := <-said; why.Free() != (status != 502) {
				t.Errorf("%s, %d: %+v", name, status, why)
			}
			time.Sleep(aRetry)
			if len(*asked) != 1 {
				t.Errorf("%s, %d: %d requests were made", name, status, len(*asked))
			}
		}
	}
}

// An answer that took too long, or broke off, may have cost.
func TestAnAnswerThatBreaksOffIsNotFree(t *testing.T) {
	real := js.Global().Get("fetch")
	t.Cleanup(func() { js.Global().Set("fetch", real) })
	for name, fetch := range map[string]string{
		"too late": `(address, options) => new Promise((_, fail) => options.signal.addEventListener("abort", () => fail(new Error("aborted"))))`,
		"broken":   `async () => ({ status: 200, text: () => Promise.reject(new Error("dropped")) })`,
	} {
		js.Global().Set("fetch", js.Global().Call("eval", fetch))
		setRoute(t, ownRoute())
		said := make(chan Failure, 2)
		AskStructured(direct(ownService), "sk-own", "m", nil, ChatOptions{Within: 50 * time.Millisecond}, "s", []byte("{}"), func(string, Usage) {}, func(why Failure) { said <- why })
		if why := <-said; why.Free() || why.Cause != CauseOther || why.Message == "" {
			t.Errorf("%s: %+v", name, why)
		}
	}
}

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
	talk.cancel = SendAnswerStreaming(direct(ownService), "sk-own", "m", []Message{{Role: RoleUser, Content: "Hello"}}, 0, "", nil, 100,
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
		senders(direct(ownService), "sk-own", func(message string) { said <- message })["SendAnswerStreaming"]()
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
	send := senders(direct(ownService), "sk-own", func(message string) { said = message })
	full.Server = home
	setRoute(t, full)
	send["SendProxyChat"] = func() func() {
		return SendProxyChat(byServer(home), home, "token", "m", []Message{{Role: RoleUser, Content: "Hello"}}, 0, func(string, Usage) {}, func(message string) { said = message })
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
	send := senders(direct(ownService), "sk-own", func(string) {})
	send["TryKey"] = func() func() {
		return TryKey(direct(ownService), ownService, "", "sk-new", func([]string) {}, func(Failure) {})
	}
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
		senders(Pressed(false), "sk-own", func(string) {})["SendChat"]()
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
		c.route.Server = home
		setRoute(t, c.route)
		refused := ""
		for sender, send := range senders(direct(ownService), "sk-own", func(s string) { refused = s }) {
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
		SendProxyChat(byServer(home), home, "token", "m", nil, 0, func(string, Usage) {}, func(s string) { refused = s })()
		if off := refused == refusedOff; off != c.route.Off {
			t.Errorf("%s: the server said %q", name, refused)
		}
		refused = ""
		FetchProxyModels(byServer(home), home, "token", func([]string) {}, func(s string) { refused = s })()
		if off := refused == refusedOff; off != c.route.Off {
			t.Errorf("%s: the list of the server said %q", name, refused)
		}
	}
	// Switching AI on asks with the new key first, at the address that is on the page and at no other.
	setRoute(t, Route{Off: true, Address: "https://other.example", KeyFits: fits})
	asked = nil
	TryKey(direct(own), own+"/", "", "sk-new", func([]string) {}, func(why Failure) { t.Errorf("switching AI on: %+v", why) })
	if len(asked) != 1 || asked[0] != own+"/models" {
		t.Errorf("trying a key asked %v", asked)
	}
	refused := ""
	TryKey(direct("my-server"), "my-server", "", "sk-new", func([]string) {}, told(func(s string) { refused = s }))
	if len(asked) != 1 || refused != refusedAddress {
		t.Errorf("an address that is not one asked %v and said %q", asked, refused)
	}
}

// Whoever sends names the service that somebody agreed to, and any other one gets nothing.
func TestOnlyTheAgreedServiceIsAsked(t *testing.T) {
	asked := answering(t, 400, "")
	given, ready := household(t)
	ready()
	r := ownRoute()
	r.Server, r.KeyFits = home, func(string, string) bool { return true }
	setRoute(t, r)
	for name, agreed := range map[string]aiprovider.Service{
		"nobody agreed": "", "another address": direct("https://other.example/v1"), "another server": byServer("https://other.example"),
	} {
		said := ""
		all := senders(agreed, "sk-own", func(why string) { said = why })
		maps.Copy(all, serverSenders(agreed, home, func(why string) { said = why }))
		all["TryKey"] = func() func() {
			return TryKey(agreed, ownService, "", "sk-own", func([]string) {}, told(func(why string) { said = why }))
		}
		all["RealProvider.Chat"] = func() func() {
			return RealProvider{agreed}.Chat("sk-own", "m", nil, 0, func(string, Usage) {}, func(why string) { said = why })
		}
		for sender, begin := range all {
			said = ""
			begin()
			if said != refusedService || len(*asked) != 0 {
				t.Errorf("%s, %s: %d requests, and it said %q", name, sender, len(*asked), said)
			}
			*asked = nil
		}
	}
	// The kind of connection is part of it: one address, once with the own key and once by the server there.
	r.Server = ownService
	setRoute(t, r)
	said := ""
	for sender, begin := range serverSenders(direct(ownService), ownService, func(why string) { said = why }) {
		if begin(); said != refusedService || len(*asked) != 0 {
			t.Errorf("%s: %d requests, and it said %q", sender, len(*asked), said)
		}
	}
	for sender, begin := range senders(byServer(ownService), "sk-own", func(why string) { said = why }) {
		if begin(); said != refusedService || len(*asked) != 0 {
			t.Errorf("%s: %d requests, and it said %q", sender, len(*asked), said)
		}
	}
	time.Sleep(20 * time.Millisecond) // the worker would get them a moment later
	if n := given(rpcprotocol.KindUnary) + given(rpcprotocol.KindStreamOpen); n != 0 {
		t.Errorf("%d requests to the household's server", n)
	}
}

// household stands in for the worker that carries requests to the household's server, and returns what it was
// given. It takes nothing before ready is called.
func household(t *testing.T) (given func(rpcprotocol.Kind) int, ready func()) {
	t.Helper()
	if rpcworker.Default() != nil {
		t.Fatal("another worker is there already")
	}
	var kinds []rpcprotocol.Kind
	object := js.Global().Get("Object")
	worker, page := object.New(), js.Global().Get("document")
	take := js.FuncOf(func(_ js.Value, args []js.Value) any {
		kinds = append(kinds, rpcprotocol.Kind(args[0].Get("kind").String()))
		return nil
	})
	end := js.FuncOf(func(js.Value, []js.Value) any { return nil })
	begin := js.FuncOf(func(js.Value, []js.Value) any { return worker })
	worker.Set("postMessage", take)
	worker.Set("terminate", end)
	real := js.Global().Get("Worker")
	js.Global().Set("Worker", begin)
	js.Global().Set("document", map[string]any{"baseURI": "https://app.example/"})
	_, err := rpcworker.StartDefault()
	js.Global().Set("Worker", real)
	js.Global().Set("document", page)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		worker.Call("onerror", object.New()) // the next one who needs a worker starts a new one
		take.Release()
		begin.Release()
	})
	given = func(kind rpcprotocol.Kind) (n int) {
		for _, k := range kinds {
			if k == kind {
				n++
			}
		}
		return n
	}
	return given, func() {
		worker.Call("onmessage", map[string]any{"data": map[string]any{"version": rpcprotocol.Version, "kind": string(rpcprotocol.KindReady)}})
	}
}

// Every request that is under way ends when another service is set, and none is made again.
func TestAnotherServiceEndsEveryRequest(t *testing.T) {
	every := lookEvery
	lookEvery = 5 * time.Millisecond
	t.Cleanup(func() { lookEvery = every })
	asked := 0
	real := js.Global().Get("fetch")
	fake := js.FuncOf(func(js.Value, []js.Value) any {
		asked++
		return js.Global().Get("Promise").New(js.Global().Get("Function").New()) // no answer yet
	})
	js.Global().Set("fetch", fake)
	t.Cleanup(func() { js.Global().Set("fetch", real); fake.Release() })
	given, ready := household(t)
	ready()
	made := func() int { return asked + given(rpcprotocol.KindUnary) + given(rpcprotocol.KindStreamOpen) }
	first := ownRoute()
	first.Server = home
	for name, next := range map[string]Route{
		"another service": {Address: "https://other.example/v1", Server: "https://other.example", KeyFits: func(string, string) bool { return true }},
		"another server":  {Address: ownService, Server: "https://other.example", KeyFits: first.KeyFits},
		"no server":       {Address: ownService, KeyFits: first.KeyFits},
	} {
		said := make(chan string, 4)
		hear := func(why string) { said <- why }
		byHousehold := serverSenders(byServer(home), home, hear)
		all := senders(direct(ownService), "sk-own", hear)
		maps.Copy(all, byHousehold)
		for sender, begin := range all {
			setRoute(t, first)
			before, ended := made(), given(rpcprotocol.KindStreamCancel)
			begin()
			time.Sleep(20 * time.Millisecond) // the worker gets it a moment later
			if n := made() - before; n != 1 {
				t.Fatalf("%s: %d requests", sender, n)
			}
			SetRoute(func() Route { return next })
			select {
			case why := <-said:
				if why != changed.Message {
					t.Errorf("%s, %s: it said %q", name, sender, why)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s, %s: it goes on", name, sender)
			}
			time.Sleep(20 * time.Millisecond)
			if byHousehold[sender] != nil && given(rpcprotocol.KindStreamCancel) != ended+1 {
				t.Errorf("%s, %s: the server is not told to end it", name, sender)
			}
		}
		setRoute(t, first) // going back does not begin them again
		before := made()
		time.Sleep(aRetry)
		if made() != before || len(said) != 0 {
			t.Errorf("%s: %d requests more, and %d answers", name, made()-before, len(said))
		}
	}
}

// The way to the household's server can take a while to be there. What was asked before that is looked at
// again then, at the moment of sending.
func TestAServerThatIsThereLater(t *testing.T) {
	every := lookEvery
	lookEvery = time.Hour // so that the sending itself has to ask
	t.Cleanup(func() { lookEvery = every })
	route := ownRoute()
	route.Server = home
	for sender := range serverSenders("", "", nil) {
		for name, c := range map[string]struct {
			next  Route
			sends int
		}{
			"the same":       {route, 1},
			"AI off":         {Route{Off: true, Server: home}, 0},
			"another server": {Route{Server: "https://other.example"}, 0},
		} {
			t.Run(sender+", "+name, func(t *testing.T) {
				given, ready := household(t)
				setRoute(t, route)
				said := make(chan string, 2)
				end := serverSenders(byServer(home), home, func(why string) { said <- why })[sender]()
				defer end()
				time.Sleep(20 * time.Millisecond)
				SetRoute(func() Route { return c.next })
				ready()
				time.Sleep(20 * time.Millisecond)
				if n := given(rpcprotocol.KindUnary) + given(rpcprotocol.KindStreamOpen); n != c.sends {
					t.Errorf("%d requests", n)
				}
				if c.sends == 0 && (len(said) != 1 || <-said != changed.Message) {
					t.Error("it does not say why")
				}
			})
		}
	}
}

// Whatever takes an agreement is in the lists above, so that a new way to send is tested too.
func TestEverySenderIsHere(t *testing.T) {
	all := senders("", "", nil)
	maps.Copy(all, serverSenders("", "", nil))
	for _, name := range sending {
		if all[name] == nil && name != "TryKey" {
			t.Errorf("%s is not tested", name)
		}
	}
	if len(all) != len(sending)-1 {
		t.Errorf("%d are tested, and there are %d", len(all), len(sending)-1)
	}
}
