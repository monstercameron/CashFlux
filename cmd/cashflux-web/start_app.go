// SPDX-License-Identifier: MIT

//go:build js && wasm && !preview

package main

import (
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
)

// addExamples is only there in previews.
func addExamples(*appstate.App) error { return nil }

// startsEmpty is only there in previews.
func startsEmpty() bool { return false }

// connectServices is only there in previews.
func connectServices(*device.Device) {}
