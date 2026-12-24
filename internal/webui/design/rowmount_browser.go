// SPDX-License-Identifier: MIT

//go:build js && wasm

package design

import "time"

// Browser builds mount the first screenful synchronously and stream remaining rows one per
// macrotask slice so opening stays responsive while keeping Ctrl+F, printing, and keyboard walking
// intact.
var rowMountPace = mountPace{initial: 6, step: 1, delay: 16 * time.Millisecond}

func recordLastRowMount(*rowMount) {}
