// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// appLockHero renders the top StatusHero for Settings → Advanced summarizing
// whether local device passcode encryption is active, paused, or off.
func appLockHero(onChange func(), langCount int) uic.Node {
	c := loadAppLock()
	active := c.Enabled && !c.Suspended
	tone, titleKey, pillKey := advancedLockState(c.Enabled, c.Suspended)

	pillTone := ui.PillNeutral
	switch tone {
	case ui.StatusHeroPositive:
		pillTone = ui.PillPositive
	case ui.StatusHeroWarn:
		pillTone = ui.PillAttention
	}
	pills := []uic.Node{
		ui.Pill(ui.PillProps{Label: uistate.T(pillKey), Tone: pillTone}),
	}

	subtitle := uistate.T("applock.statusOff")
	lockDetail := uistate.T("adv1.lockManualPill")
	if !c.Enabled {
		lockDetail = uistate.T("applock.statusOff")
	} else if active {
		subtitle = uistate.T("applock.statusOn")
		if c.AutoLockMinutes > 0 {
			subtitle = fmt.Sprintf(uistate.T("applock.statusOnAuto"), c.AutoLockMinutes)
			lockDetail = uistate.T("adv1.lockAutoPill", c.AutoLockMinutes)
			pills = append(pills, ui.Pill(ui.PillProps{Label: lockDetail, Tone: ui.PillNeutral}))
		} else {
			pills = append(pills, ui.Pill(ui.PillProps{Label: lockDetail, Tone: ui.PillNeutral}))
		}
	} else {
		subtitle = uistate.T("applock.statusSuspended")
		lockDetail = uistate.T("adv1.lockPausedPill")
	}

	lockPipeTone := ui.PipelineNeutral
	switch tone {
	case ui.StatusHeroPositive:
		lockPipeTone = ui.PipelinePositive
	case ui.StatusHeroWarn:
		lockPipeTone = ui.PipelineWarn
	}

	if langCount < 1 {
		langCount = 1
	}
	langVal := uistate.T("adv1.languageOne")
	if langCount > 1 {
		langVal = uistate.T("adv1.languagesCount", langCount)
	}
	logCount := 0
	if a := appstate.Default; a != nil && a.LogRing() != nil {
		logCount = len(a.LogRing().Entries())
	}
	logVal := uistate.T("adv1.logEmpty")
	if logCount > 0 {
		logVal = uistate.T("adv1.logEntries", logCount)
	}

	pipeline := ui.Pipeline(ui.PipelineProps{
		AriaLabel: uistate.T("adv1.title"),
		TestID:    "advanced-summary-pipeline",
		Nodes: []ui.PipelineNode{
			{
				Label:  uistate.T("adv1.pipelineLock"),
				Value:  uistate.T(pillKey),
				Detail: lockDetail,
				Tone:   lockPipeTone,
			},
			{
				Label:  uistate.T("adv1.pipelineLang"),
				Value:  langVal,
				Detail: langDisplay(uistate.ActiveLanguage()),
				Tone:   ui.PipelineAccent,
			},
			{
				Label:  uistate.T("adv1.pipelineDiag"),
				Value:  logVal,
				Detail: uistate.T("adv1.pipelineDiagSub"),
				Tone:   ui.PipelineNeutral,
			},
		},
	})

	var primaryAction uic.Node
	switch {
	case !c.Enabled:
		primaryAction = ui.ActionButton(ui.ActionButtonProps{
			Label:   uistate.T("applock.cmdSet"),
			Kind:    ui.ActionPrimary,
			OnClick: func() { showAppLockSetup(onChange) },
		})
	case active:
		primaryAction = ui.ActionButton(ui.ActionButtonProps{
			Label:   uistate.T("applock.cmdLock"),
			Kind:    ui.ActionPrimary,
			OnClick: showAppLockGate,
		})
	default:
		primaryAction = ui.ActionButton(ui.ActionButtonProps{
			Label:   uistate.T("applock.cmdChange"),
			Kind:    ui.ActionPrimary,
			OnClick: func() { showAppLockSetup(onChange) },
		})
	}

	var notice uic.Node
	if !c.Enabled {
		notice = ui.Callout(ui.CalloutProps{
			Tone: ui.CalloutInfo,
			Body: Span(uistate.T("applock.sectionHint")),
		})
	}

	return ui.StatusHero(ui.StatusHeroProps{
		Tone:     tone,
		Title:    uistate.T(titleKey),
		Subtitle: subtitle,
		Pills:    pills,
		Action:   primaryAction,
		Notice:   notice,
		Footer:   pipeline,
		TestID:   "advanced-security-card",
	})
}

// appLockSection renders the Security card on Settings → Advanced using shared
// Card, ToggleRow, SettingRow/SettingList, Callout, and ActionButton primitives.
func appLockSection(onChange func()) uic.Node {
	c := loadAppLock()
	if !c.Enabled {
		return ui.Card(ui.CardProps{
			Header: Div(css.Class("card-head"),
				H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("applock.section")),
				ui.Pill(ui.PillProps{Label: uistate.T("adv1.lockOffPill"), Tone: ui.PillNeutral}),
			),
			Body: ui.SettingList(
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("applock.cmdSet"),
					Description: uistate.T("applock.statusOff"),
					Action: ui.ActionButton(ui.ActionButtonProps{
						Label:   uistate.T("applock.cmdSet"),
						OnClick: func() { showAppLockSetup(onChange) },
					}),
				}),
			),
		})
	}
	active := !c.Suspended
	statusPill := ui.Pill(ui.PillProps{Label: uistate.T("adv1.lockOnPill"), Tone: ui.PillPositive})
	if !active {
		statusPill = ui.Pill(ui.PillProps{Label: uistate.T("adv1.lockPausedPill"), Tone: ui.PillAttention})
	}
	return ui.Card(ui.CardProps{
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("applock.section")),
			statusPill,
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
				ui.ToggleRow(ui.ToggleRowProps{Label: uistate.T("applock.toggleActive"), On: active, OnChange: func(v bool) {
					// Also to resume: whoever has forgotten the passcode would be shut out.
					title := "applock.confirmPause"
					if v {
						title = "applock.confirmResume"
					}
					confirmPasscode(uistate.T(title), func() {
						setLockSuspended(!v)
						if onChange != nil {
							onChange()
						}
					})
				}}),
				ui.ToggleRow(ui.ToggleRowProps{Label: uistate.T("applock.toggleMeta"), On: !c.HideMeta, OnChange: func(v bool) {
					setLockHideMeta(!v)
					if onChange != nil {
						onChange()
					}
				}}),
				ui.ToggleRow(ui.ToggleRowProps{Label: uistate.T("applock.toggleQuotes"), On: !c.HideQuotes, OnChange: func(v bool) {
					setLockHideQuotes(!v)
					if onChange != nil {
						onChange()
					}
				}}),
			),
			ui.SettingList(
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("applock.cmdChange"),
					Description: uistate.T("adv1.lockChangeDesc"),
					Action: ui.ActionButton(ui.ActionButtonProps{
						Label:   uistate.T("applock.cmdChange"),
						OnClick: func() { showAppLockSetup(onChange) },
					}),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("cloud1.passkeysTitle"),
					Description: uistate.T("adv1.lockPasskeysDesc"),
					Action: ui.ActionButton(ui.ActionButtonProps{
						Label:   uistate.T("webauthn.manageBtn"),
						OnClick: showPasskeyManager,
					}),
				}),
			),
			ui.Callout(ui.CalloutProps{
				Tone: ui.CalloutInfo,
				Body: Span(uistate.T("applock.sectionHint")),
			}),
		),
	})
}

// appLockDangerCard renders the destructive "Remove passcode lock" action in a
// dedicated danger card when a passcode is enabled (mirroring Cloud & Data).
func appLockDangerCard(onChange func()) uic.Node {
	if !loadAppLock().Enabled {
		return Fragment()
	}
	return ui.Card(ui.CardProps{
		ClassParts: []any{"card-danger"},
		TestID:     "advanced-security-danger",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold, tw.TextDanger), uistate.T("cloud1.danger")),
		),
		Body: ui.SettingList(
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("applock.cmdRemove"),
				Description: uistate.T("adv1.lockRemoveDesc"),
				Danger:      true,
				Action: ui.ActionButton(ui.ActionButtonProps{
					Label: uistate.T("applock.cmdRemove"),
					Kind:  ui.ActionDanger,
					OnClick: func() {
						removeAppLock(func() {
							if onChange != nil {
								onChange()
							}
						})
					},
				}),
			}),
		),
	})
}
