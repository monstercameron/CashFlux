// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"errors"
	"log/slog"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// applyStandingCovers does the covers between budgets that repeat every period and are due.
func applyStandingCovers() {
	host, err := uistate.Kernel()
	if err == nil {
		_, err = host.Budgets.ApplyStandingCovers(context.Background())
	}
	if err != nil && !errors.Is(err, kernel.ErrForbidden) {
		slog.Error("apply standing budget covers", "err", err)
	}
}
