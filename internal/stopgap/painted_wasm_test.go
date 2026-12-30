// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"context"
	"errors"
	"syscall/js"
	"testing"
	"time"
)

// frameByHand lets a test draw the frame that Painted waits for, and holds back the timeout of that frame.
// It is written in JavaScript because Go waits with the same functions of the browser.
const frameByHand = `(() => {
	const { requestAnimationFrame, cancelAnimationFrame, setTimeout, clearTimeout } = globalThis;
	const hand = { asked: false, held: 0, cleared: false };
	let draw;
	globalThis.requestAnimationFrame = f => { draw = f; hand.asked = true; return 1; };
	globalThis.cancelAnimationFrame = () => {};
	globalThis.clearTimeout = id => { if (id === "held") hand.cleared = true; else clearTimeout(id); };
	hand.draw = () => {
		globalThis.setTimeout = (f, ms) => { if (ms) return setTimeout(f, ms); hand.held++; return "held"; }; // Go waits 1 ms at least
		try { draw(0); } finally { globalThis.setTimeout = setTimeout; }
	};
	hand.restore = () => Object.assign(globalThis, { requestAnimationFrame, cancelAnimationFrame, clearTimeout });
	return hand;
})()`

// Whoever stops waiting takes the timeout back. When the page was busy for long, it called a function that
// was gone, and the browser reported an error.
func TestPaintedTakesItsTimeoutBack(t *testing.T) {
	hand := js.Global().Call("eval", frameByHand)
	t.Cleanup(func() { hand.Call("restore") })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	said := make(chan error, 1)
	go func() { said <- Painted(ctx) }()
	for !hand.Get("asked").Bool() {
		time.Sleep(time.Millisecond)
	}
	hand.Call("draw")
	cancel()
	select {
	case err := <-said:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("it says %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it never returns")
	}
	if held := hand.Get("held").Int(); held != 1 || !hand.Get("cleared").Bool() {
		t.Errorf("%d timeouts, taken back: %t", held, hand.Get("cleared").Bool())
	}
}
