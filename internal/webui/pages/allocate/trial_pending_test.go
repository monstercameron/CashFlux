// SPDX-License-Identifier: MIT

package allocate

import (
	"sync"
	"testing"
)

func TestTapsThatWaitAreTakenOnce(t *testing.T) {
	var w pendingStep
	w.add("card", 1)
	w.add("card", 1)
	w.add("card", -1)
	if got := w.take("trip"); got != 0 {
		t.Errorf("another place took %d steps", got)
	}
	if got := w.take("card"); got != 1 {
		t.Errorf("the place took %d steps, want 1", got)
	}
	if got := w.take("card"); got != 0 {
		t.Errorf("the same taps counted again: %d", got)
	}
	w.add("card", 2)
	w.clear()
	if got := w.take("card"); got != 0 {
		t.Errorf("%d steps were left after they were cleared", got)
	}
}

// A tap and the answer of the kernel come from different goroutines: every tap counts exactly once.
func TestNoTapIsLostOrCountedTwice(t *testing.T) {
	const taps = 1000
	var (
		w     pendingStep
		wg    sync.WaitGroup
		taken [2]int
	)
	for i := range taken {
		wg.Go(func() {
			for range taps {
				if i == 0 {
					w.add("card", 1)
				}
				taken[i] += w.take("card")
			}
		})
	}
	wg.Wait()
	if got := taken[0] + taken[1] + w.take("card"); got != taps {
		t.Errorf("%d of %d taps counted", got, taps)
	}
}
