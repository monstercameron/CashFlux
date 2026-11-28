// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/theme"
	"github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// appearanceThemeWord maps a theme mode to its display word for the hero.
func appearanceThemeWord(t prefs.Theme) string {
	return uistate.T(appearanceThemeKey(t))
}

// appearanceMotionWord maps a motion preference to its display word.
func appearanceMotionWord(m prefs.Motion) string {
	return uistate.T(appearanceMotionKey(m))
}

// Appearance is the dedicated appearance screen reachable at /appearance and
// mounted inside Settings → Appearance. Built with the shared StatusHero,
// Pipeline, Card, SettingList, Segmented, SwatchPicker, and ThemeEditor
// primitives so every control applies live and stays consistent with the rest
// of Settings.
func Appearance() uic.Node {
	prefsAtom := uistate.UsePrefs()
	pr := prefsAtom.Get()
	// The hero reads the APPLIED look (accent + active theme tokens). A theme
	// edit can change them without touching prefs, so subscribe to the shared
	// revision the editor bumps.
	_ = uistate.UseDataRevision().Get()

	savePrefs := func(p prefs.Prefs) {
		uistate.ApplyPrefs(p)
		uistate.PersistPrefs(p)
		prefsAtom.Set(p)
		// A saved custom theme pins the shell to its own luminance, so a mode
		// flip must re-base it (keeping accent/fonts/shape) or it silently loses.
		uistate.SyncThemeToMode(p)
		// Re-derive + apply the theme so inline CSS vars (--text-dim, surfaces…)
		// track the new light/dark mode identically to boot.
		uistate.ApplyTheme(uistate.LoadTheme())
	}

	curTheme := uistate.LoadTheme()
	accent := uistate.CurrentAccent()
	modeWord := appearanceThemeWord(pr.Theme)
	motionWord := appearanceMotionWord(pr.Motion)
	densityWord := uistate.T(appearanceDensityKey(curTheme.Density))
	scalePct := int(curTheme.Scale*100 + 0.5)
	if scalePct <= 0 {
		scalePct = 100
	}

	pipeline := ui.Pipeline(ui.PipelineProps{
		AriaLabel: uistate.T("app1.title"),
		TestID:    "appearance-summary-pipeline",
		Nodes: []ui.PipelineNode{
			{
				Label:  uistate.T("app1.pipelineMode"),
				Value:  modeWord,
				Detail: uistate.T("app1.pipelineMotionSub", motionWord),
				Tone:   ui.PipelineAccent,
			},
			{
				Label:  uistate.T("app1.pipelineTheme"),
				Value:  appearanceThemeLabel(curTheme.Name),
				Detail: uistate.T("app1.pipelineAccentSub", accent),
				Tone:   ui.PipelineAccent,
			},
			{
				Label:  uistate.T("app1.pipelineLayout"),
				Value:  densityWord,
				Detail: uistate.T("app1.pipelineTypeSub", appearanceFontShort(curTheme.FontUI), scalePct),
				Tone:   ui.PipelineNeutral,
			},
		},
	})

	modeCard := Div(ID("sec-appearance-mode"),
		ui.Card(ui.CardProps{
			TestID: "appearance-mode-card",
			Header: Div(css.Class("card-head"),
				H3(css.Class(tw.Text15, tw.FontSemibold), uistate.T("app1.modeCardTitle")),
			),
			Body: ui.SettingList(
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("settings.appearance"),
					Description: uistate.T("app1.modeRowDesc"),
					Action: ui.Segmented(ui.SegmentedProps{
						Label: uistate.T("settings.appearance"),
						Options: []ui.SegOption{
							{Value: string(prefs.ThemeDark), Label: uistate.T("settings.themeDark")},
							{Value: string(prefs.ThemeLight), Label: uistate.T("settings.themeLight")},
							{Value: string(prefs.ThemeSystem), Label: uistate.T("settings.themeSystem")},
						},
						Selected: string(pr.Theme),
						OnSelect: func(v string) {
							p := prefsAtom.Get()
							p.Theme = prefs.Theme(v)
							savePrefs(p)
						},
					}),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("settings.motion"),
					Description: uistate.T("settings.motionHint"),
					Action: ui.Segmented(ui.SegmentedProps{
						Label: uistate.T("settings.motion"),
						Options: []ui.SegOption{
							{Value: string(prefs.MotionFull), Label: uistate.T("settings.motionFull")},
							{Value: string(prefs.MotionSubtle), Label: uistate.T("settings.motionSubtle")},
							{Value: string(prefs.MotionOff), Label: uistate.T("settings.motionOff")},
						},
						Selected: string(pr.Motion),
						OnSelect: func(v string) {
							p := prefsAtom.Get()
							p.Motion = prefs.Motion(v)
							savePrefs(p)
						},
					}),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("settings.accent"),
					Description: uistate.T("app1.accentRowDesc"),
					Action: Div(Attr("role", "group"), Attr("aria-label", uistate.T("settings.accent")),
						ui.SwatchPicker(ui.SwatchPickerProps{
							Colors:   []string{"#2e8b57", "#cfa14e", "#7c83ff", "#d8716f"},
							Selected: pr.Accent,
							OnSelect: func(c string) {
								p := prefsAtom.Get()
								p.Accent = c
								savePrefs(p)
							},
						}),
					),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("settings.densityLabel"),
					Description: uistate.T("settings.densityHint"),
					TestID:      "appearance-density",
					Action: ui.Segmented(ui.SegmentedProps{
						Label: uistate.T("settings.densityLabel"),
						Options: []ui.SegOption{
							{Value: string(theme.Comfortable), Label: uistate.T("settings.densityComfortable")},
							{Value: string(theme.Compact), Label: uistate.T("settings.densityCompact")},
						},
						Selected: string(curTheme.Density),
						OnSelect: func(v string) {
							t := uistate.LoadTheme()
							t.Density = theme.Density(v)
							uistate.ApplyTheme(t)
							uistate.PersistTheme(t)
							// Mirror into legacy prefs (one appearance system, two stores in lockstep).
							p := prefsAtom.Get()
							p.Compact = t.Density == theme.Compact
							savePrefs(p)
							uistate.BumpDataRevision()
						},
					}),
				}),
			),
		}),
	)

	return Div(css.Class("appearance-screen", tw.Flex, tw.FlexCol, tw.Gap4),
		Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			H2(css.Class(tw.Text18, tw.FontSemibold), uistate.T("app1.title")),
			P(css.Class(tw.Text14, tw.TextDim), uistate.T("app1.subtitle")),
		),
		ui.StatusHero(ui.StatusHeroProps{
			Tone:     ui.StatusHeroAccent,
			Title:    uistate.T("app1.heroTitle", modeWord, densityWord),
			Subtitle: uistate.T("appearance.takeaway", modeWord, motionWord),
			Pills: []uic.Node{
				ui.Pill(ui.PillProps{Label: uistate.T("app1.pillInstant"), Tone: ui.PillAccent}),
				ui.Pill(ui.PillProps{Label: accent, Tone: ui.PillNeutral}),
			},
			Footer: pipeline,
			TestID: "appearance-status-card",
		}),
		modeCard,
		uic.CreateElement(ThemeEditor),
	)
}
