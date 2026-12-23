// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/appstate"
)

func init() { ai.SetRoute(aiRoute) }

// aiRoute says where requests to the AI service go now, as it is in Settings.
func aiRoute() ai.Route {
	r := ai.Route{Off: AIDisabled(LoadPrefs())}
	if app := appstate.Default; app != nil {
		r.Address = app.Settings().OpenAIBaseURL
	}
	return r
}
