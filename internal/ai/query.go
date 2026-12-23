// SPDX-License-Identifier: MIT

//go:build js && wasm

package ai

import (
	"syscall/js"
	"time"
)

// query is one request whose answer is read whole.
type query struct {
	method, path, key string
	body              []byte
	// within is how long each attempt may take. 0 is as long as it takes.
	within time.Duration
	// once says not to try again.
	once bool
}

// send makes a request, and once more when a failure can pass by itself (see IsRetryable and
// RetryDelayMS). Every attempt asks the settings again, and a change of them ends the request in between.
// Exactly one of the callbacks runs, and none after cancel.
func (p pass) send(q query, onSuccess func([]byte), onError func(Failure)) (cancel func()) {
	over := false
	leave := noopCancel // ends the looking at the settings
	quit := noopCancel  // ends the attempt that runs, or the wait for the next
	finish := func(tell func()) {
		if over {
			return
		}
		over = true
		leave()
		quit()
		tell()
	}
	end := func() { finish(func() { onError(changed) }) }

	var attempt func(n int)
	attempt = func(n int) {
		if n > 0 && !p.holds() {
			end()
		}
		if over {
			return
		}
		retryOrFail := func(status int, why Failure) {
			ms, again := RetryDelayMS(n)
			if q.once || !again || !IsRetryable(status) {
				finish(func() { onError(why) })
				return
			}
			next := time.AfterFunc(time.Duration(ms)*time.Millisecond, func() { attempt(n + 1) })
			quit = func() { next.Stop() }
		}
		late := false
		abort := fetch(p.address+q.path, options(q.method, q.key, q.body), q.within, func() { late = true }, func(status int, data []byte, reached bool) {
			switch {
			case over:
			case late:
				retryOrFail(0, Failure{Message: "The AI request took too long. Please try again."})
			case !reached && status > 0: // it had begun to answer
				retryOrFail(0, Failure{Message: "The connection to " + ServiceName(p.address) + " dropped part-way through the answer. Try asking again."})
			case !reached:
				retryOrFail(0, unreachable(p.address))
			case status >= 400:
				retryOrFail(status, answered(p.address, status, data))
			default:
				finish(func() { onSuccess(data) })
			}
		})
		quit = abort
	}
	attempt(0)
	leave = p.watch(end)
	return func() { finish(noopCancel) }
}

// fetch makes one attempt and gives done what came back, once. reached is false when nothing did, also
// because it was aborted or took longer than within, for which it calls late first.
func fetch(address string, options map[string]any, within time.Duration, late func(), done func(status int, data []byte, reached bool)) (abort func()) {
	controller := js.Global().Get("AbortController").New()
	options["signal"] = controller.Get("signal")
	abort = func() { controller.Call("abort") }
	enough := noopCancel
	if within > 0 {
		timer := time.AfterFunc(within, func() {
			late()
			abort()
		})
		enough = func() { timer.Stop() }
	}
	status := 0
	var onHead, onText, onFail js.Func
	settled := func() {
		enough()
		onHead.Release()
		onText.Release()
		onFail.Release()
	}
	onHead = js.FuncOf(func(_ js.Value, args []js.Value) any {
		status = args[0].Get("status").Int()
		return args[0].Call("text")
	})
	onText = js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := []byte(args[0].String())
		settled()
		done(status, data, true)
		return nil
	})
	onFail = js.FuncOf(func(js.Value, []js.Value) any {
		settled()
		done(status, nil, false)
		return nil
	})
	js.Global().Call("fetch", address, options).Call("then", onHead).Call("then", onText).Call("catch", onFail)
	return abort
}
