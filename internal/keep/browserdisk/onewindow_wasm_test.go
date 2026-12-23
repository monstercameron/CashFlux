// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk_test

import (
	"sync"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
)

// likeTheBrowser gives a name to one at a time, until the promise its callback returns has settled. Node has
// locks of its own only from version 24 on.
const likeTheBrowser = `(() => {
	let last = Promise.resolve();
	return { request(name, work) {
		const turn = last.then(() => work({ name }));
		last = turn.catch(() => {});
		return turn;
	} };
})()`

// withLocks replaces the locks of the browser until the test ends.
func withLocks(t *testing.T, locks string) {
	t.Helper()
	navigator := js.Global().Get("navigator")
	js.Global().Get("Object").Call("defineProperty", navigator, "locks", map[string]any{"configurable": true, "value": js.Global().Call("eval", locks)})
	t.Cleanup(func() { js.Global().Get("Reflect").Call("deleteProperty", navigator, "locks") })
}

// Of several at the same time, one works while the others wait, and each has its turn.
func TestOneWindow(t *testing.T) {
	t.Run("a stand-in", func(t *testing.T) {
		withLocks(t, likeTheBrowser)
		oneAtATime(t)
	})
	t.Run("the real one", func(t *testing.T) {
		if !js.Global().Get("navigator").Get("locks").Truthy() {
			t.Skip("there are no locks here")
		}
		oneAtATime(t)
	})
}

func oneAtATime(t *testing.T) {
	t.Helper()
	var wait sync.WaitGroup
	var mu sync.Mutex
	inside, most, done := 0, 0, 0
	count := func(change int) {
		mu.Lock()
		defer mu.Unlock()
		if inside += change; change < 0 {
			done++
		}
		most = max(most, inside)
	}
	for range 3 {
		wait.Go(func() {
			if err := browserdisk.OneWindow(t.Context(), "test", func() {
				count(1)
				time.Sleep(20 * time.Millisecond)
				count(-1)
			}); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if most != 1 || done != 3 {
		t.Errorf("%d at once, %d in all", most, done)
	}
}

func TestOneWindowWithoutTheBrowser(t *testing.T) {
	for name, c := range map[string]struct {
		locks string
		runs  bool
	}{
		"it knows no locks": {"undefined", true},
		"it refuses":        {"({request: async () => { throw Error('no') }})", false},
	} {
		t.Run(name, func(t *testing.T) {
			withLocks(t, c.locks)
			ran := false
			if err := browserdisk.OneWindow(t.Context(), "test", func() { ran = true }); ran != c.runs || (err == nil) != c.runs {
				t.Errorf("ran %v, %v", ran, err)
			}
		})
	}
}
