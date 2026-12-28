// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

// HoldPageHeight is a no-op outside browser builds.
func HoldPageHeight() {}
