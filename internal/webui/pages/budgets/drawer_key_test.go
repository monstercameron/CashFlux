// SPDX-License-Identifier: MIT

package budgets

import (
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

func TestPureDrawerKeyStableAcrossRepeatedAndConcurrentReads(t *testing.T) {
	kept := rx.New("")
	state := func(*rx.Track) (panel, string, bool) {
		return panel{verb: editVerb, id: "food"}, "edit=food", false
	}
	key := pureDrawerKey(state, kept.Get)

	if got1, got2 := key(rx.Untracked()), key(rx.Untracked()); got1 != "" || got2 != "" {
		t.Fatalf("clean viewer form key = (%q, %q), want empty", got1, got2)
	}
	if kept.Peek() != "" {
		t.Fatalf("kept mutated to %q on clean form read", kept.Peek())
	}

	kept.Set("edit=food")
	if got1, got2 := key(rx.Untracked()), key(rx.Untracked()); got1 != "edit=food" || got2 != "edit=food" {
		t.Fatalf("kept dirty viewer form key = (%q, %q), want edit=food", got1, got2)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				if got := key(rx.Untracked()); got != "edit=food" {
					t.Errorf("concurrent key = %q, want edit=food", got)
				}
			}
		}()
	}
	wg.Wait()
}
