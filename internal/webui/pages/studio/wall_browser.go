// SPDX-License-Identifier: MIT

//go:build js && wasm

package studio

import "time"

// wallFullIdleDelay waits until after the first board has painted and settled before loading
// whole-wall troubles (from secondary boards and own figures) in the background.
const wallFullIdleDelay = 1200 * time.Millisecond
