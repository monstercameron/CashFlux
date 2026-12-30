// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap_test

import (
	"context"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// pageToPrint is a window whose frames are drawn by hand and whose print window never says that it closed.
const pageToPrint = `(() => {
	const names = ["print", "document", "addEventListener", "removeEventListener", "requestAnimationFrame", "cancelAnimationFrame"];
	const before = names.map(name => [name, Object.getOwnPropertyDescriptor(globalThis, name)]);
	const { error } = console;
	const page = { waits: false, said: "" };
	let frames = new Map(), last = 0;
	const set = (name, value) => Object.defineProperty(globalThis, name, { value, configurable: true, writable: true });
	const deaf = { addEventListener() {}, removeEventListener() {} };
	set("print", () => { page.waits = true; });
	set("document", { ...deaf, readyState: "complete", visibilityState: "visible", title: "" });
	set("addEventListener", deaf.addEventListener);
	set("removeEventListener", deaf.removeEventListener);
	set("requestAnimationFrame", f => { frames.set(++last, f); page.waits = true; return last; });
	set("cancelAnimationFrame", id => { frames.delete(id); });
	console.error = (...words) => { page.said += words.join(" "); };
	page.draw = () => { const now = frames; frames = new Map(); now.forEach(f => f(0)); };
	page.restore = () => {
		console.error = error;
		for (const [name, was] of before) if (was) Object.defineProperty(globalThis, name, was); else delete globalThis[name];
	};
	return page;
})()`

// Whoever presses Print and leaves the page at once leaves nothing behind that the browser still calls.
func TestLeavingWhileThePrintWindowOpens(t *testing.T) {
	page := js.Global().Call("eval", pageToPrint)
	t.Cleanup(func() { page.Call("restore") })
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	said := make(chan error, 1)
	go func() { said <- design.Print(ctx) }()
	for start := time.Now(); !page.Get("waits").Bool(); time.Sleep(time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatal("no print window was asked for")
		}
	}
	leave()
	select {
	case <-said:
	case <-time.After(5 * time.Second):
		t.Fatal("it never returns")
	}
	page.Call("draw")
	if words := page.Get("said").String(); words != "" {
		t.Errorf("the browser says %q", words)
	}
}
