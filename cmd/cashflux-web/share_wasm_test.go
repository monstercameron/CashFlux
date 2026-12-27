// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"context"
	"errors"
	"syscall/js"
	"testing"
	"time"
)

// Somebody who left Documents while the browser still looked for shared files left a released handler
// behind, and the browser wrote "call to released function" to the console when it answered.
func TestAwaitValueAnswersAfterItsAskerLeft(t *testing.T) {
	console, said := js.Global().Get("console"), ""
	before := console.Get("error")
	listen := js.FuncOf(func(_ js.Value, args []js.Value) any { said += args[0].String(); return nil })
	defer listen.Release()
	console.Set("error", listen)
	defer console.Set("error", before)
	for name, answer := range map[string]string{"an answer": "yes => yes(false)", "a failure": "(_, no) => no(Error('late'))"} {
		slow := js.Global().Call("eval", "(() => { let end; const p = new Promise((yes, no) => { end = () => ("+answer+")(yes, no) }); p.end = end; return p })()")
		ctx, leave := context.WithCancel(t.Context())
		leave()
		if _, err := awaitValue(ctx, slow); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: err = %v", name, err)
		}
		slow.Call("end")
		time.Sleep(20 * time.Millisecond)
		if said != "" {
			t.Errorf("%s: the console says %q", name, said)
		}
	}
	got, err := awaitValue(t.Context(), js.Global().Call("eval", "Promise.resolve(true)"))
	if err != nil || !got.Bool() {
		t.Errorf("got %v, %v", got, err)
	}
	if _, err := awaitValue(t.Context(), js.Global().Call("eval", "Promise.reject(Error('no room'))")); err == nil || err.Error() != "no room" {
		t.Errorf("err = %v", err)
	}
}
