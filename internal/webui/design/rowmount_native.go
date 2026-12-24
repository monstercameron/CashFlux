// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

// Native unit tests mount all rows synchronously unless a test sets rowMountPace.
var rowMountPace = mountPace{}

var lastRowMountForTest *rowMount

func recordLastRowMount(m *rowMount) { lastRowMountForTest = m }
