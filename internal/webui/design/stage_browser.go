// SPDX-License-Identifier: MIT

//go:build js && wasm

package design

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

const (
	defaultStageEnabled = true
	defaultStageDelay   = 16 * time.Millisecond
)

func hasURLHash() bool { return stopgap.HasURLHash() }

func scrollToURLHash() { stopgap.ScrollToURLHash() }
