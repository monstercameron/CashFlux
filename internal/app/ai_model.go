// SPDX-License-Identifier: MIT

package app

const (
	// aiModeOff disables all AI requests on this device.
	aiModeOff = "off"
	// aiModeOn sends AI requests directly from this browser (OpenAI key or local endpoint).
	aiModeOn = "on"
	// aiModeServer proxies AI requests through the connected CashFlux server.
	aiModeServer = "server"
)

// deriveAIMode maps persisted preferences and server connectivity to the
// 3-state AI mode shown in Settings → AI ("off" | "on" | "server").
func deriveAIMode(aiDisabled, aiProxyDisabled, serverAvailable bool) string {
	switch {
	case aiDisabled:
		return aiModeOff
	case serverAvailable && !aiProxyDisabled:
		return aiModeServer
	default:
		return aiModeOn
	}
}

// applyAIMode translates a chosen 3-state AI mode back into the persisted
// preference flags. Turning AI off preserves the previous proxy preference.
func applyAIMode(mode string, aiDisabled, aiProxyDisabled bool) (nextAIDisabled, nextAIProxyDisabled bool) {
	switch mode {
	case aiModeOff:
		return true, aiProxyDisabled
	case aiModeOn:
		return false, true
	case aiModeServer:
		return false, false
	default:
		return aiDisabled, aiProxyDisabled
	}
}

// aiHeroState derives the StatusHero tone, headline i18n key, subtitle i18n key,
// and route badge i18n key for Settings → AI.
func aiHeroState(mode string, hasKey, localEndpoint bool) (tone, titleKey, subtitleKey, pillKey string) {
	switch {
	case mode == aiModeOff:
		return "neutral", "ai1.heroDisabledTitle", "ai1.heroDisabledSubtitle", "ai1.routeDisabledPill"
	case mode == aiModeServer:
		return "positive", "ai1.heroServerTitle", "ai1.heroServerSubtitle", "ai1.routeServerPill"
	case localEndpoint:
		return "positive", "ai1.heroLocalTitle", "ai1.heroLocalSubtitle", "ai1.routeLocalPill"
	case hasKey:
		return "positive", "ai1.heroDirectTitle", "ai1.heroDirectSubtitle", "ai1.routeDirectPill"
	default:
		return "neutral", "ai1.heroOffTitle", "ai1.heroOffSubtitle", "ai1.routeOffPill"
	}
}
