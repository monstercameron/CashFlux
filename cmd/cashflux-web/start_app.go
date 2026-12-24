// SPDX-License-Identifier: MIT

//go:build js && wasm && !preview

package main

import (
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// openPreview is only there in previews.
func openPreview(*appstate.App) (device.Drawer, kernel.Observer) { return nil, nil }

// startsEmpty is only there in previews.
func startsEmpty() bool { return false }

// connectServices is only there in previews.
func connectServices(*device.Device) {}
