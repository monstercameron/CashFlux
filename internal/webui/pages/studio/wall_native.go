// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio

import "time"

// Native unit tests load whole-wall troubles right away after commit unless a test checks
// OpenWallStart directly.
const wallFullIdleDelay time.Duration = 0
