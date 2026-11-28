// SPDX-License-Identifier: MIT

package i18n

func init() {
	for key, value := range map[string]string{
		"app1.title":               "Appearance & theme",
		"app1.subtitle":            "Tune light or dark mode, motion, accent color, layout density, typography, and ambient sound — applied live on this device.",
		"app1.heroTitle":           "%s mode · %s density",
		"app1.pillInstant":         "Live preview",
		"app1.pipelineMode":        "Mode & motion",
		"app1.pipelineMotionSub":   "Motion: %s",
		"app1.pipelineTheme":       "Theme & accent",
		"app1.pipelineAccentSub":   "Accent %s",
		"app1.pipelineLayout":      "Layout & type",
		"app1.pipelineTypeSub":     "%s · %d%% scale",
		"app1.modeCardTitle":       "Mode, motion & density",
		"app1.modeRowDesc":         "Choose dark, light, or follow your operating system automatically.",
		"app1.accentRowDesc":       "Highlights active tabs, primary buttons, and key status badges.",
		"app1.presetsCardTitle":    "Presets & colors",
		"app1.typographyCardTitle": "Typography & shape",
		"app1.radiusDesc":          "Corner roundness in pixels (0–48).",
		"app1.textSizeDesc":        "Overall interface scale in percent (70–200%).",
		"app1.fontsRowTitle":       "Custom fonts",
		"app1.bannerCardTitle":     "Dashboard banner",
		"app1.bannerActivePill":    "Active: %s",
		"app1.bannerNonePill":      "None",
		"app1.backupCardTitle":     "Theme backup & reset",
		"app1.exportTitle":         "Export or import theme",
		"app1.exportDesc":          "Save your current colors, fonts, and spacing as JSON or load one from another device.",
		"app1.resetTitle":          "Reset to default theme",
		"app1.resetDesc":           "Clear custom overrides so CashFlux follows your Dark / Light / System mode cleanly.",
		"app1.musicCardTitle":      "Background music",
		"app1.musicOnDesc":         "Gentle ambient audio while you review your finances.",
		"app1.musicVolumeDesc":     "Adjust playback volume for this device.",
		"app1.musicPlayingPill":    "Playing · %d%%",
		"app1.musicMutedPill":      "Off",
	} {
		english[key] = value
	}
}
