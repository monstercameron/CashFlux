// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"log/slog"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

func init() { uistate.ServerCredential = serverCredential }

// serverCredential returns the server the app is connected to, with the credential that a request to
// that server may carry.
func serverCredential() (address, token string) {
	pr := uistate.LoadPrefs().Normalize()
	if pr.BackendDisabled {
		return "", ""
	}
	return pr.ServerURL, effectiveServerToken(pr)
}

// probeAdminAccess asks the kernel, without holding anything up, whether the person may look at the
// server, and shows the menu entry of the admin page if so. The page then opens on the same answer,
// which the kernel keeps for a while.
func probeAdminAccess() {
	go func() {
		host, err := uistate.Kernel()
		if err != nil {
			slog.Debug("admin access is not known", "err", err)
			return
		}
		found, err := host.Admin.Overview(context.Background())
		if err != nil {
			slog.Debug("admin access is not known", "err", err)
			return
		}
		uistate.SetAdminConsoleAvailable(found.Access == admin.Granted)
	}()
}
