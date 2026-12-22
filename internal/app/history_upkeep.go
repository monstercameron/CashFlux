// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/uistate"
)

// historyTidyDelay keeps clearing up the history away from the first seconds of a visit.
const historyTidyDelay = 30 * time.Second

// scheduleHistoryTidy clears up the history soon, and then once a day while the app stays open.
func scheduleHistoryTidy() {
	time.AfterFunc(historyTidyDelay, func() {
		tidyHistory()
		time.AfterFunc(24*time.Hour-historyTidyDelay, scheduleHistoryTidy)
	})
}

// tidyHistory drops what the history no longer has to keep. When that fails, the kernel logs it and the
// next day tries again. A member who may only look leaves it to the others.
func tidyHistory() {
	if host, err := uistate.Kernel(); err == nil {
		_, _ = host.Kernel.TrimHistory(context.Background())
	}
}
