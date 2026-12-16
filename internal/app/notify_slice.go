// SPDX-License-Identifier: MIT

package app

import "time"

const (
	// notifySliceBudget is how long one slice of the notification catch-up job
	// may hold the main thread before it yields.
	notifySliceBudget = 5 * time.Millisecond
	// notifySliceYield is the pause between slices, long enough for the browser
	// to paint a frame and handle scrolling or taps.
	notifySliceYield = 12 * time.Millisecond
)

// runStepsWithin calls step until it reports done or budget has passed since the
// slice began, and reports whether the work finished and how many steps ran. It
// always runs at least one step, so a slow step still makes progress. The
// per-slice guards (workspace, revision, pause) are the caller's job: checking
// them once around a slice rather than around every step is what keeps the
// slice cheap.
func runStepsWithin(budget time.Duration, now func() time.Time, step func() bool) (done bool, steps int) {
	start := now()
	for {
		steps++
		if step() {
			return true, steps
		}
		if now().Sub(start) >= budget {
			return false, steps
		}
	}
}
