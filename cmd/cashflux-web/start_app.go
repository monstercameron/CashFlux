// SPDX-License-Identifier: MIT

//go:build js && wasm && !preview

package main

// startsEmpty is only there in previews.
func startsEmpty() bool { return false }
