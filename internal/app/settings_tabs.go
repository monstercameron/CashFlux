// SPDX-License-Identifier: MIT

package app

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/ui"
)

// settingsTabOrder defines the left-to-right order of tabs in Settings so tab
// transitions can glide in the direction of navigation.
var settingsTabOrder = []string{
	"household",
	"prefs",
	"appearance",
	"alerts",
	"ai",
	"cloud",
	"data",
	"advanced",
}

// normalizeSettingsTab canonicalizes a Settings route tab slug, defaulting
// empty values to "household".
func normalizeSettingsTab(tab string) string {
	t := strings.ToLower(strings.TrimSpace(tab))
	if t == "" {
		return "household"
	}
	return t
}

// settingsTabTransitionClass returns the CSS class list for a Settings tab
// panel entering from prev to next, delegating to the shared ui.TabPanelClass.
func settingsTabTransitionClass(prev, next string) string {
	nextNorm := normalizeSettingsTab(next)
	return "settings-tab-panel " + ui.TabPanelClass(settingsTabOrder, prev, nextNorm)
}
