// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
)

// The open dataset runs its workflows on the kernel the pages use, so that they are saved and what
// they have to say is shown.
func init() {
	elsewhere := appstate.NewAutomations
	appstate.NewAutomations = func(app *appstate.App) (appstate.Automations, error) {
		if app != appstate.Default {
			return elsewhere(app)
		}
		host, err := Kernel()
		if err != nil {
			return nil, err
		}
		return apphost.Automations(app, host), nil
	}
}
