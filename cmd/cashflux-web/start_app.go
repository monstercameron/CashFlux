// SPDX-License-Identifier: MIT

//go:build js && wasm && !preview

package main

import "github.com/monstercameron/CashFlux/internal/device"

// startsEmpty is only there in previews.
func startsEmpty() bool { return false }

// connectServices is only there in previews.
func connectServices(*device.Device) {}
