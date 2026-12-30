// SPDX-License-Identifier: MIT

// Package heaproom says how much memory the app in the browser may fill before Go looks for what is no
// longer used.
//
// Go looks when as much is new as was in use the last time. The app uses little, about 26 MB with 6,500
// payments, so it looked at every second or third page that somebody opened. There is one thread in a
// browser, and a phone needs a tenth of a second and more for it, in the middle of the page that is about
// to appear.
package heaproom

import "runtime/debug"

const (
	// percent is how much may be new, compared with what is in use. That is about 26 MB more at the peak.
	percent = 200
	// limit is where Go begins to look more often again, so that a very large household does not take three
	// times what it uses.
	limit = 384 << 20
)

// Give sets both for the whole program. Call it before anything else.
func Give() {
	debug.SetGCPercent(percent)
	debug.SetMemoryLimit(limit)
}
