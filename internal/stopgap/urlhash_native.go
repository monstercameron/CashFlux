// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

// HasURLHash reports false outside browser builds.
func HasURLHash() bool { return false }

// ScrollToURLHash is a no-op outside browser builds.
func ScrollToURLHash() {}
