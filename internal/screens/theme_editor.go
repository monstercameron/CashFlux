// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/browser"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/theme"
	"github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// ThemeEditor is the appearance theme editor component: pick a built-in preset,
// tweak design tokens (surface/text/accent colors, corner radius, text scale,
// fonts, icon weight, dashboard banner), see live contrast validation, and
// export/import/reset. Every change applies and persists immediately.
func ThemeEditor() uic.Node {
	cur := uic.UseState(uistate.LoadTheme())
	importMsg := uic.UseState("")
	fonts := uic.UseState(uistate.LoadFonts())
	fontMsg := uic.UseState("")
	prefsAtom := uistate.UsePrefs()
	t := cur.Get()

	applyNamed := func(next theme.Theme, keepName bool) {
		if !keepName || strings.TrimSpace(next.Name) == "" {
			next.Name = "Custom"
		}
		uistate.ApplyTheme(next)
		uistate.PersistTheme(next)
		p := prefsAtom.Get()
		p.Compact = next.Density == theme.Compact
		p.Scale = int(next.Scale*100 + 0.5)
		if next.IsLight() {
			p.Theme = prefs.ThemeLight
		} else {
			p.Theme = prefs.ThemeDark
		}
		prefsAtom.Set(p)
		uistate.PersistPrefs(p)
		cur.Set(next)
		uistate.BumpDataRevision()
	}
	apply := func(next theme.Theme) { applyNamed(next, false) }
	applyPreset := func(next theme.Theme) { applyNamed(next, true) }

	uploadFont := func() {
		browser.PickFileNamed(".woff2,.woff,.ttf,.otf", func(name, mime string, data []byte) {
			if mime == "" {
				mime = theme.FontMIMEForName(name)
			}
			if errs := theme.ValidateFontUpload(mime, len(data)); len(errs) > 0 {
				fontMsg.Set(strings.Join(errs, " "))
				return
			}
			family := themeFontFamilyFromName(name)
			fonts.Set(uistate.AddFont(theme.FontAsset{Family: family, MIME: mime, DataURL: artifacts.DataURL(mime, data)}))
			fontMsg.Set("")
			next := t
			next.FontUI = family
			apply(next)
		})
	}
	removeFont := func(family string) {
		fonts.Set(uistate.RemoveFont(family))
		next := t
		changed := false
		if next.FontUI == family {
			next.FontUI = "Inter"
			changed = true
		}
		if next.FontDisplay == family {
			next.FontDisplay = "Fraunces"
			changed = true
		}
		if changed {
			apply(next)
		}
	}
	var fontRows []uic.Node
	for _, f := range fonts.Get() {
		fontRows = append(fontRows, uic.CreateElement(themeFontRow, themeFontRowProps{Family: f.Family, OnRemove: removeFont}))
	}

	banner := uic.UseState(uistate.LoadBanner())
	bannerMsg := uic.UseState("")
	setBanner := func(b theme.Banner) {
		uistate.PersistBanner(b)
		uistate.ApplyBanner(b)
		banner.Set(b)
	}
	uploadBanner := func() {
		browser.PickFileNamed(".png,.jpg,.jpeg,.webp,.gif", func(name, mime string, data []byte) {
			if mime == "" {
				mime = theme.ImageMIMEForName(name)
			}
			if errs := theme.ValidateImageUpload(mime, len(data)); len(errs) > 0 {
				bannerMsg.Set(strings.Join(errs, " "))
				return
			}
			bannerMsg.Set("")
			setBanner(theme.ImageBanner(artifacts.DataURL(mime, data), name))
		})
	}
	bannerPresets := theme.BannerPresets()
	bannerOpts := make([]ui.SegOption, 0, len(bannerPresets))
	bannerByName := make(map[string]theme.Banner, len(bannerPresets))
	for _, p := range bannerPresets {
		bannerByName[p.Name] = p
		bannerOpts = append(bannerOpts, ui.SegOption{Value: p.Name, Label: p.Name})
	}
	activeBannerName := ""
	if !banner.Get().None() {
		activeBannerName = banner.Get().Name
	}
	bannerSegmented := ui.Segmented(ui.SegmentedProps{
		Label:    uistate.T("app1.bannerCardTitle"),
		Selected: activeBannerName,
		Options:  bannerOpts,
		OnSelect: func(name string) {
			if p, ok := bannerByName[name]; ok {
				bannerMsg.Set("")
				setBanner(p)
			}
		},
	})

	setColor := func(field, hex string) {
		n := t
		switch field {
		case "bgBase":
			n.BgBase = hex
		case "bgCard":
			n.BgCard = hex
		case "border":
			n.Border = hex
		case "text":
			n.Text = hex
		case "textDim":
			n.TextDim = hex
		case "accent":
			n.Accent = hex
		case "up":
			n.Up = hex
		case "down":
			n.Down = hex
		}
		apply(n)
	}

	onRadius := uic.UseEvent(func(e uic.Event) {
		if n, err := strconv.Atoi(e.GetValue()); err == nil {
			nt := t
			nt.Radius = n
			apply(nt)
		}
	})
	onScale := uic.UseEvent(func(e uic.Event) {
		if pct, err := strconv.Atoi(e.GetValue()); err == nil {
			nt := t
			nt.Scale = float64(pct) / 100
			apply(nt)
		}
	})
	onFontUI := uic.UseEvent(func(e uic.Event) {
		nt := t
		nt.FontUI = e.GetValue()
		apply(nt)
	})
	onFontDisplay := uic.UseEvent(func(e uic.Event) {
		nt := t
		nt.FontDisplay = e.GetValue()
		apply(nt)
	})

	// Built-in presets via shared Segmented control so selection respects the active theme cleanly.
	presets := theme.Presets()
	presetOpts := make([]ui.SegOption, 0, len(presets))
	presetByName := make(map[string]theme.Theme, len(presets))
	activePreset := ""
	for _, p := range presets {
		presetByName[p.Name] = p
		presetOpts = append(presetOpts, ui.SegOption{
			Value: p.Name,
			Label: p.Name,
			Title: uistate.T("themeEd.usePreset", p.Name),
		})
		if strings.EqualFold(t.Name, p.Name) {
			activePreset = p.Name
		}
	}
	presetSegmented := ui.Segmented(ui.SegmentedProps{
		Label:    uistate.T("themeEd.title"),
		Selected: activePreset,
		Options:  presetOpts,
		OnSelect: func(name string) {
			if p, ok := presetByName[name]; ok {
				applyPreset(p)
			}
		},
	})

	// Color tokens, each its own field component (keeps the change hook stable).
	colorTokens := []struct{ label, field, val string }{
		{uistate.T("themeEd.colBgBase"), "bgBase", t.BgBase},
		{uistate.T("themeEd.colBgCard"), "bgCard", t.BgCard},
		{uistate.T("themeEd.colBorder"), "border", t.Border},
		{uistate.T("themeEd.colText"), "text", t.Text},
		{uistate.T("themeEd.colTextDim"), "textDim", t.TextDim},
		{uistate.T("themeEd.colAccent"), "accent", t.Accent},
		{uistate.T("themeEd.colUp"), "up", t.Up},
		{uistate.T("themeEd.colDown"), "down", t.Down},
	}
	var colorFields []uic.Node
	for _, c := range colorTokens {
		colorFields = append(colorFields, uic.CreateElement(themeColorField, themeColorFieldProps{
			Label: c.label, Field: c.field, Value: c.val, OnSet: setColor,
		}))
	}

	// Live contrast validation in a shared Callout.
	var warnings []uic.Node
	for _, is := range t.Validate() {
		warnings = append(warnings, Li(is.Field+": "+is.Message))
	}
	var validationCallout uic.Node
	if len(warnings) > 0 {
		validationCallout = ui.Callout(ui.CalloutProps{
			Tone: ui.CalloutWarn,
			Body: Div(
				P(css.Class(tw.Text12, tw.FontSemibold), uistate.T("themeEd.warnHead")),
				Ul(css.Class(tw.Text12, "theme-contrast-list"), warnings),
			),
		})
	} else {
		validationCallout = ui.Callout(ui.CalloutProps{
			Tone: ui.CalloutOK,
			Body: Span(uistate.T("themeEd.allGood")),
		})
	}

	scalePct := strconv.Itoa(int(t.Scale*100 + 0.5))

	presetsColorsCard := ui.Card(ui.CardProps{
		TestID: "appearance-colors-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.Text15, tw.FontSemibold), uistate.T("app1.presetsCardTitle")),
			ui.Pill(ui.PillProps{Label: appearanceThemeLabel(t.Name), Tone: ui.PillNeutral}),
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.Text12, tw.TextDim), uistate.T("themeEd.lede")),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2), presetSegmented),
			Div(css.Class("theme-color-grid"), colorFields),
			validationCallout,
		),
	})

	typographyCard := ui.Card(ui.CardProps{
		TestID: "appearance-typography-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.Text15, tw.FontSemibold), uistate.T("app1.typographyCardTitle")),
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
			ui.SettingList(
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("themeEd.radius"),
					Description: uistate.T("app1.radiusDesc"),
					Action: Input(css.Class("set-input"), Style(map[string]string{"width": "5.5rem", "min-width": "5.5rem"}), Type("number"),
						Attr("min", "0"), Attr("max", "48"), Attr("step", "1"),
						Attr("aria-label", uistate.T("themeEd.radiusAria")), Value(strconv.Itoa(t.Radius)), OnChange(onRadius)),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("themeEd.textSize"),
					Description: uistate.T("app1.textSizeDesc"),
					Action: Input(css.Class("set-input"), Style(map[string]string{"width": "5.5rem", "min-width": "5.5rem"}), Type("number"),
						Attr("min", "70"), Attr("max", "200"), Attr("step", "5"),
						Attr("aria-label", uistate.T("themeEd.textSizeAria")), Value(scalePct), OnChange(onScale)),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title: uistate.T("themeEd.fontUI"),
					Action: Select(css.Class("set-input"), Attr("aria-label", uistate.T("themeEd.fontUI")),
						OnChange(onFontUI), themeFontOptions(t.FontUI, fonts.Get())),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title: uistate.T("themeEd.fontDisplay"),
					Action: Select(css.Class("set-input"), Attr("aria-label", uistate.T("themeEd.fontDisplay")),
						OnChange(onFontDisplay), themeFontOptions(t.FontDisplay, fonts.Get())),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("app1.fontsRowTitle"),
					Description: uistate.T("themeEd.fontFormats"),
					Action: ui.ActionButton(ui.ActionButtonProps{
						Label:   uistate.T("themeEd.uploadFont"),
						Kind:    ui.ActionQuiet,
						Class:   "btn-sm",
						OnClick: uploadFont,
					}),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title: uistate.T("themeEd.iconWeight"),
					Action: ui.Segmented(ui.SegmentedProps{
						Label: uistate.T("themeEd.iconWeight"),
						Options: []ui.SegOption{
							{Value: "1.2", Label: uistate.T("themeEd.iconThin")},
							{Value: "1.6", Label: uistate.T("themeEd.iconRegular")},
							{Value: "2.2", Label: uistate.T("themeEd.iconBold")},
						},
						Selected: strconv.FormatFloat(t.IconStroke, 'g', -1, 64),
						OnSelect: func(v string) {
							if f, err := strconv.ParseFloat(v, 64); err == nil {
								nt := t
								nt.IconStroke = f
								apply(nt)
							}
						},
					}),
				}),
			),
			If(fontMsg.Get() != "", ui.Callout(ui.CalloutProps{Tone: ui.CalloutWarn, Body: Span(fontMsg.Get())})),
			If(len(fontRows) > 0, Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1, tw.Py1), fontRows)),
		),
	})

	bannerPill := ui.Pill(ui.PillProps{Label: uistate.T("app1.bannerNonePill"), Tone: ui.PillNeutral})
	if !banner.Get().None() {
		bannerPill = ui.Pill(ui.PillProps{Label: uistate.T("app1.bannerActivePill", banner.Get().Name), Tone: ui.PillPositive})
	}
	bannerCard := ui.Card(ui.CardProps{
		TestID: "appearance-banner-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.Text15, tw.FontSemibold), uistate.T("app1.bannerCardTitle")),
			bannerPill,
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.Text12, tw.TextDim), uistate.T("themeEd.bannerLede")),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2), bannerSegmented),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.ItemsCenter, tw.Gap2),
				ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("themeEd.uploadImage"), Kind: ui.ActionQuiet, Class: "btn-sm", OnClick: uploadBanner}),
				ui.ActionButton(ui.ActionButtonProps{
					Label:    uistate.T("themeEd.removeBanner"),
					Kind:     ui.ActionQuiet,
					Class:    "btn-sm",
					Disabled: banner.Get().None(),
					OnClick: func() {
						bannerMsg.Set("")
						setBanner(theme.Banner{})
					},
				}),
			),
			P(css.Class(tw.Text12, tw.TextDim), uistate.T("themeEd.imageFormats")),
			If(bannerMsg.Get() != "", ui.Callout(ui.CalloutProps{Tone: ui.CalloutWarn, Body: Span(bannerMsg.Get())})),
		),
	})

	backupCard := ui.Card(ui.CardProps{
		TestID: "appearance-backup-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.Text15, tw.FontSemibold), uistate.T("app1.backupCardTitle")),
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
			ui.SettingList(
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("app1.exportTitle"),
					Description: uistate.T("app1.exportDesc"),
					Action: Fragment(
						ui.ActionButton(ui.ActionButtonProps{
							Label: uistate.T("themeEd.export"),
							Kind:  ui.ActionQuiet,
							Class: "btn-sm",
							OnClick: func() {
								if b, err := t.ToJSON(); err == nil {
									browser.DownloadBytes("cashflux-theme.json", "application/json", b)
								}
							},
						}),
						ui.ActionButton(ui.ActionButtonProps{
							Label: uistate.T("themeEd.import"),
							Kind:  ui.ActionQuiet,
							Class: "btn-sm",
							OnClick: func() {
								browser.PickFile(".json", func(data []byte) {
									next, err := theme.FromJSON(data)
									if err != nil {
										importMsg.Set(uistate.T("themeEd.badImport"))
										return
									}
									importMsg.Set("")
									apply(next)
								})
							},
						}),
					),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("app1.resetTitle"),
					Description: uistate.T("app1.resetDesc"),
					Action: ui.ActionButton(ui.ActionButtonProps{
						Label: uistate.T("themeEd.reset"),
						Kind:  ui.ActionQuiet,
						Class: "btn-sm",
						OnClick: func() {
							importMsg.Set("")
							uistate.ClearTheme()
							def := uistate.DefaultTheme()
							uistate.ApplyTheme(def)
							cur.Set(def)
							uistate.BumpDataRevision()
						},
					}),
				}),
			),
			If(importMsg.Get() != "", ui.Callout(ui.CalloutProps{Tone: ui.CalloutWarn, Body: Span(importMsg.Get())})),
		),
	})

	return Div(css.Class("theme-editor", tw.Flex, tw.FlexCol, tw.Gap4),
		Div(css.Class("card-grid-2"),
			presetsColorsCard,
			typographyCard,
		),
		Div(css.Class("card-grid-2"),
			bannerCard,
			backupCard,
		),
	)
}

// curatedFonts are the font families offered for the UI and display fonts.
var curatedFonts = []struct{ value, labelKey string }{
	{"Inter", ""},
	{"Fraunces", ""},
	{"ui-sans-serif, system-ui, sans-serif", "themeEd.fontSystemSans"},
	{"ui-serif, Georgia, serif", "themeEd.fontSystemSerif"},
	{"ui-monospace, SFMono-Regular, monospace", "themeEd.fontMonospace"},
}

// themeFontOptions renders the curated font <option>s plus any uploaded custom
// families, with the current one selected.
func themeFontOptions(current string, uploaded []theme.FontAsset) []uic.Node {
	seen := map[string]bool{}
	var opts []uic.Node
	for _, f := range curatedFonts {
		seen[f.value] = true
		label := f.value
		if f.labelKey != "" {
			label = uistate.T(f.labelKey)
		}
		opts = append(opts, Option(Value(f.value), SelectedIf(f.value == current), label))
	}
	for _, f := range uploaded {
		if f.Family == "" || seen[f.Family] {
			continue
		}
		seen[f.Family] = true
		opts = append(opts, Option(Value(f.Family), SelectedIf(f.Family == current), uistate.T("themeEd.uploadedSuffix", f.Family)))
	}
	return opts
}

// themeFontFamilyFromName derives a CSS font-family name from an uploaded file's
// name by stripping any directory and extension.
func themeFontFamilyFromName(name string) string {
	base := name
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	if i := strings.LastIndex(base, "."); i > 0 {
		base = base[:i]
	}
	base = strings.TrimSpace(base)
	if base == "" {
		return "Custom font"
	}
	return base
}

// themeFontRowProps configures one uploaded-font row with a remove control.
type themeFontRowProps struct {
	Family   string
	OnRemove func(family string)
}

// themeFontRow lists one uploaded custom font with a remove button. Own component
// so each remove hook stays stable across the list.
func themeFontRow(props themeFontRowProps) uic.Node {
	return Div(css.Class(tw.Flex, tw.ItemsCenter, tw.JustifyBetween, tw.Gap2, tw.TextXs),
		Span(css.Class("muted", tw.Truncate), props.Family),
		ui.ActionButton(ui.ActionButtonProps{
			Label:     uistate.T("themeEd.remove"),
			Kind:      ui.ActionQuiet,
			Class:     "btn-sm",
			AriaLabel: uistate.T("themeEd.removeFamily", props.Family),
			Title:     uistate.T("themeEd.removeFamily", props.Family),
			OnClick: func() {
				if props.OnRemove != nil {
					props.OnRemove(props.Family)
				}
			},
		}),
	)
}

// themeColorFieldProps configures one color-token picker.
type themeColorFieldProps struct {
	Label string
	Field string
	Value string
	OnSet func(field, hex string)
}

// themeColorField renders a labeled native color picker inside a structured
// dark swatch pill showing label + hex value. Own component so each input's
// change hook stays stable across the field list.
func themeColorField(props themeColorFieldProps) uic.Node {
	on := uic.UseEvent(func(e uic.Event) {
		if props.OnSet != nil {
			props.OnSet(props.Field, e.GetValue())
		}
	})
	val := props.Value
	if val == "" {
		val = "#000000"
	}
	return Label(css.Class("theme-color-item"),
		Input(css.Class("theme-color-swatch"), Type("color"), Attr("aria-label", props.Label), Value(val), OnChange(on)),
		Span(css.Class("theme-color-meta"),
			Span(css.Class("theme-color-name"), props.Label),
			Span(css.Class("theme-color-hex"), val),
		),
	)
}
