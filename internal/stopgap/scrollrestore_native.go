// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

// TrackPageScroll is a no-op outside browser builds.
func TrackPageScroll() {}

// TryRestoreScroll is a no-op outside browser builds.
func TryRestoreScroll() {}
