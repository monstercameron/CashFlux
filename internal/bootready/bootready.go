// SPDX-License-Identifier: MIT

// Package bootready decides when the app may announce that it has booted.
package bootready

// When calls done once mounted reports true, asking schedule to look again until
// then. The router renders its first screen on a later task, so readiness that
// is announced straight after mounting can reach a listener before there is
// anything on screen to click or focus.
//
// schedule must run its argument asynchronously: running it inline would spin
// without ever letting the render it is waiting for happen.
func When(mounted func() bool, schedule func(func()), done func()) {
	if mounted() {
		done()
		return
	}
	schedule(func() { When(mounted, schedule, done) })
}
