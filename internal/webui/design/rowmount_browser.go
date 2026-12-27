// SPDX-License-Identifier: MIT

//go:build js && wasm

package design

import "time"

// Browser builds mount the first screenful at once, advance right away while a pending spacer is
// near the viewport (such as on desktop or while scrolling), and mount far-below-the-fold rows
// once the browser is idle so opening a long list does not block on off-screen DOM. Those come one by
// one, because drawing a row takes long on a phone and a tap waits for the one that is being drawn.
var rowMountPace = mountPace{initial: 4, step: 2, delay: time.Millisecond, idleDelay: 1500 * time.Millisecond}

func recordLastRowMount(*rowMount) {}
