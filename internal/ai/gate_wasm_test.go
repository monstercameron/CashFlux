// SPDX-License-Identifier: MIT

//go:build js && wasm

package ai

import (
	"strings"
	"syscall/js"
	"testing"
	"time"
)

// call is one request that the page made.
type call struct {
	address string
	options js.Value
}

// page takes the place of fetch. Every request is answered with status and body, or stays open when
// status is 0.
func page(t *testing.T, status int, body string) chan call {
	t.Helper()
	calls := make(chan call, 16)
	old := js.Global().Get("fetch")
	fetch := js.FuncOf(func(_ js.Value, args []js.Value) any {
		calls <- call{args[0].String(), args[1]}
		if status == 0 {
			return js.Global().Get("Promise").New(js.Global().Get("Function").New("return function(){}").Invoke())
		}
		return js.Global().Get("Promise").Call("resolve", js.Global().Get("Response").New(body, map[string]any{"status": status}))
	})
	js.Global().Set("fetch", fetch)
	t.Cleanup(func() { js.Global().Set("fetch", old); fetch.Release() })
	return calls
}

// every is each way to ask a service without the household's server.
func every(onAnswer func(), onError func(string)) map[string]func() func() {
	hello := []Message{{Role: RoleUser, Content: "hello"}}
	text := func(string, Usage) { onAnswer() }
	message := func(Message, Usage) { onAnswer() }
	return map[string]func() func(){
		"models":   func() func() { return FetchModels("sk-1", "", func([]string) { onAnswer() }, onError) },
		"question": func() func() { return SendChat("sk-1", "", "gpt-4o", hello, 0, text, onError) },
		"responses": func() func() {
			return SendResponsesChatTools("sk-1", "", "gpt-5.4-mini", hello, 0, "", nil, message, onError)
		},
		"stream": func() func() {
			return SendResponsesChatToolsStreaming("sk-1", "", "gpt-5.4-mini", hello, 0, "", nil, func(string) {}, message, onError)
		},
	}
}

func TestEveryRequestFollowsSettings(t *testing.T) {
	for name := range every(nil, nil) {
		t.Run(name, func(t *testing.T) {
			switchOff := at(t, "http://localhost:11434/v1")
			calls, told := page(t, 0, ""), make(chan string, 4)
			send := every(func() { t.Error("an answer came") }, func(message string) { told <- message })[name]

			switchOff(true)
			send()
			if message := <-told; message != notSent || len(calls) != 0 {
				t.Errorf("while AI is off: %q, %d requests", message, len(calls))
			}

			switchOff(false)
			send()
			made := <-calls
			if !strings.HasPrefix(made.address, "http://localhost:11434/v1/") {
				t.Errorf("asked %s", made.address)
			}
			if got := made.options.Get("redirect").String(); got != "error" {
				t.Errorf("redirect is %s", got)
			}
			switchOff(true)
			select {
			case message := <-told:
				if message != stopped || !made.options.Get("signal").Get("aborted").Bool() {
					t.Errorf("told %q, aborted %v", message, made.options.Get("signal").Get("aborted").Bool())
				}
			case <-time.After(10 * time.Second):
				t.Error("the request goes on")
			}
		})
	}
}

// The service is busy, so the request would be made again after a moment.
func TestNothingIsSentAgainAfterAIIsOff(t *testing.T) {
	switchOff := at(t, "")
	lookEvery = time.Minute // so that only the next attempt itself can notice
	calls := page(t, 503, `{"error":{"message":"busy"}}`)
	cancel := SendChat("sk-1", "", "gpt-4o", []Message{{Role: RoleUser, Content: "hello"}}, 0, func(string, Usage) {}, func(string) {})
	defer cancel()
	<-calls
	switchOff(true)
	ms, _ := RetryDelayMS(0)
	time.Sleep(time.Duration(ms)*time.Millisecond + 500*time.Millisecond)
	if len(calls) != 0 {
		t.Errorf("%d more requests", len(calls))
	}
}
