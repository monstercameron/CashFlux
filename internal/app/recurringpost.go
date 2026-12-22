// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"log/slog"

	"github.com/monstercameron/CashFlux/internal/uistate"
)

// postDueRecurringOnBoot books everything that became due since the app was last open. Doing it again
// books nothing twice. An item that could not be booked is named in a notice and stays due. The
// kernel saves the dataset. Called once during boot, after autosave is armed.
func postDueRecurringOnBoot() {
	if bootFinancialJobsPaused() {
		return
	}
	host, err := uistate.Kernel()
	if err == nil {
		_, err = host.Recurring.PostDue(context.Background())
	}
	if err != nil {
		slog.Error("boot auto-post of due recurring failed", "err", err)
	}
}
