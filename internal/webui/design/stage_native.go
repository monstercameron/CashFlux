// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import "github.com/monstercameron/CashFlux/internal/stopgap"

const (
	defaultStageEnabled = false
	defaultStageDelay   = 0
)

func hasURLHash() bool { return stopgap.HasURLHash() }

func scrollToURLHash() { stopgap.ScrollToURLHash() }
