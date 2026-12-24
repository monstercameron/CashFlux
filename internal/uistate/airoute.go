// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/appstate"
)

// aiKeys knows for which address each key of this session was entered.
var aiKeys aicred.Addresses

func init() { ai.SetRoute(aiRoute) }

// aiRoute reads from Settings, before every request, where it may go.
func aiRoute() ai.Route {
	if appstate.Default == nil {
		return ai.Route{Off: true}
	}
	pr := CurrentPrefs().Normalize()
	out := ai.Route{
		Off:        AIDisabled(pr),
		Address:    aiAddress(),
		KeyFits:    aiKeys.Fits,
		Full:       appstate.Default.AISpendLimitReached(),
		HasLimit:   appstate.Default.AISpendCap() > 0,
		BookBroken: bookBrokenAI,
	}
	if BackendAIActive(pr) {
		out.Server = pr.ServerURL
	}
	return out
}

func bookBrokenAI(model string, used ai.Usage, started time.Time) {
	app := appstate.Default
	if app == nil {
		return
	}
	if used.TotalTokens > 0 || used.PromptTokens > 0 || used.CompletionTokens > 0 {
		app.RecordAISpendAt("other", model, used, started)
		return
	}
	app.RecordAISpendUnknownAt("other", started)
}

// PressedAI is the service that the settings name at this moment, for a request that a person has just asked for
// with a press. byServer is whether it goes through the household's server. See ai.Pressed.
func PressedAI(byServer bool) aiprovider.Service { return ai.Pressed(byServer) }

// BookAI adds what an answer of an AI service used to this month. feature says what it was for, as in
// appstate.RecordAISpend.
func BookAI(feature, model string, used ai.Usage) {
	if app := appstate.Default; app != nil {
		app.RecordAISpend(feature, model, used)
	}
}

func aiAddress() string {
	if appstate.Default == nil {
		return ""
	}
	return appstate.Default.Settings().OpenAIBaseURL
}

// AIKeyEntered says that a person entered or confirmed a key for the address in Settings.
func AIKeyEntered(key string) { aiKeys.Entered(key, aiAddress()) }

// AIKeyLoaded says for which address the key saved on this device was entered. Keys saved by earlier
// versions do not say, and count for the address that is set now, which is where they went before.
func AIKeyLoaded(key, address string) {
	if address == "" {
		address = aiAddress()
	}
	aiKeys.Entered(key, address)
}

// AIKeyAddress returns the address a key was entered for, or "" when nobody confirmed it.
func AIKeyAddress(key string) string { return aiKeys.Of(key) }

// AIKeyWaits reports whether a key is held back because the address in Settings is another one than
// it was entered for.
func AIKeyWaits(key string) bool {
	address, err := aiprovider.Address(aiAddress())
	return err == nil && !aiKeys.Fits(key, address)
}

// AIServiceName is what the service of the address in Settings is called: OpenAI or its address.
func AIServiceName() string {
	if address := strings.TrimSpace(aiAddress()); address != "" {
		return address
	}
	return "OpenAI"
}
