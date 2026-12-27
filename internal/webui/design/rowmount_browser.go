// SPDX-License-Identifier: MIT

//go:build js && wasm

package design

import "time"

// Browser builds mount the first screenful at once and the other rows in small chunks. The pacer
// gives the browser a turn before each step, so keeping steps at 8 rows finishes a 25-row page in
// two browser turns instead of seven while keeping every mount chunk short.
var rowMountPace = mountPace{initial: 10, step: 8, delay: time.Millisecond}

func recordLastRowMount(*rowMount) {}
