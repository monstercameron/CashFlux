// SPDX-License-Identifier: MIT

//go:build js && wasm

package design

import "time"

// Browser builds mount the first screenful at once and the other rows a few at a time. The pacer gives
// the browser a turn before each step, so the delay itself only has to be more than nothing: waiting a
// whole frame for every single row made a list of 25 rows ready a third of a second later.
var rowMountPace = mountPace{initial: 6, step: 3, delay: time.Millisecond}

func recordLastRowMount(*rowMount) {}
