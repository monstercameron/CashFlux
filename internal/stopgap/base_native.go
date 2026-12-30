// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

// BasePrefix returns "" outside browser builds.
func BasePrefix() string { return "" }
