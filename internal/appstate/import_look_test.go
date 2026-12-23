// SPDX-License-Identifier: MIT

package appstate

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/theme"
)

// Imported households keep valid embedded fonts, banners and theme colors, and leave out or replace
// unsafe values on JSON import, SQLite import and DatasetFromFile.
func TestImportsKeepOnlySafeAppearance(t *testing.T) {
	const (
		goodPhoto = `{"kind":"image","value":"data:image/png;base64,iVBORw0KGgo=","name":"Hero"}`
		badPhoto  = `{"kind":"image","value":"https://example.com/a.png","name":"Hero"}`
		goodFont  = `[{"family":"My Font (1)","mime":"font/woff2","dataUrl":"data:font/woff2;base64,d09GMgABAAAA"}]`
		badFonts  = `[{"family":"A","mime":"font/woff2","dataUrl":"https://example.com/a.woff2"}]`
		goodTheme = `{"name":"Mine","accent":"#123456"}`
		badTheme  = `{"name":"Mine","accent":"#123456","bgCard":"url(https://example.com/a.png)"}`
	)
	for _, tc := range []struct {
		name, banner, fonts, th       string
		wantBanner, wantFonts, badCol bool
	}{
		{"valid", goodPhoto, goodFont, goodTheme, true, true, false},
		{"unsafe", badPhoto, badFonts, badTheme, false, false, true},
	} {
		ds := store.EmptyDataset()
		ds.SettingsKV = map[string]string{
			theme.BannerKey: tc.banner, theme.FontsKey: tc.fonts, theme.ThemeKey: tc.th,
			"cashflux:other": "kept",
		}
		ds.KV = map[string]string{theme.BannerKey: tc.banner}
		asJSON, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		asSQLite, err := serializeSQLiteDataset(ds)
		if err != nil {
			t.Fatal(err)
		}
		for kind, load := range map[string]func(*App) error{
			"JSON":   func(a *App) error { return a.ImportJSONWithBlobs(asJSON) },
			"SQLite": func(a *App) error { return a.ImportSQLite(asSQLite) },
		} {
			t.Run(tc.name+" "+kind, func(t *testing.T) {
				a, err := New(nil, false)
				if err != nil {
					t.Fatal(err)
				}
				if err := load(a); err != nil {
					t.Fatal(err)
				}
				got, err := a.Store().Snapshot()
				if err != nil {
					t.Fatal(err)
				}
				for _, values := range []map[string]string{got.KV, got.SettingsKV} {
					if b := values[theme.BannerKey]; tc.wantBanner && b != tc.banner || !tc.wantBanner && b != "" {
						t.Errorf("banner = %q", b)
					}
				}
				if f := got.SettingsKV[theme.FontsKey]; tc.wantFonts && f != tc.fonts || !tc.wantFonts && f != "" {
					t.Errorf("fonts = %q", f)
				}
				if gotTheme := got.SettingsKV[theme.ThemeKey]; strings.Contains(gotTheme, "example.com") || !strings.Contains(gotTheme, "#123456") {
					t.Errorf("theme = %q", gotTheme)
				}
				if got.SettingsKV["cashflux:other"] != "kept" {
					t.Error("unrelated setting dropped")
				}
			})
		}
		t.Run(tc.name+" DatasetFromFile", func(t *testing.T) {
			out, err := DatasetFromFile(asJSON, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := store.Import(out)
			if err != nil {
				t.Fatal(err)
			}
			if b := got.SettingsKV[theme.BannerKey]; tc.wantBanner && b != tc.banner || !tc.wantBanner && b != "" {
				t.Errorf("banner = %q", b)
			}
			if strings.Contains(got.SettingsKV[theme.ThemeKey], "example.com") {
				t.Errorf("theme = %q", got.SettingsKV[theme.ThemeKey])
			}
		})
	}
}

func TestBackupAppearanceFiltersUnsafeAndKeepsConnection(t *testing.T) {
	const (
		goodPhoto = `{"kind":"image","value":"data:image/png;base64,iVBORw0KGgo=","name":"Hero"}`
		badPhoto  = `{"kind":"image","value":"https://example.com/a.png","name":"Hero"}`
		badFonts  = `[{"family":"A","mime":"font/woff2","dataUrl":"https://example.com/a.woff2"}]`
		badTheme  = `{"name":"Mine","accent":"#123456","bgCard":"url(https://example.com/a.png)","density":"huge"}`
	)
	curPrefs := connection("mine", "my-code")
	filePrefs := connection("theirs", "their-code")

	values, leftOut := BackupAppearance(`{"name":"Mine","accent":"#123456"}`, "", goodPhoto, filePrefs, curPrefs)
	if leftOut || values[theme.BannerKey] != goodPhoto || !strings.Contains(values["cashflux:prefs"], "my-code") || strings.Contains(values["cashflux:prefs"], "their-code") {
		t.Errorf("valid backup: leftOut=%v values=%v", leftOut, values)
	}

	values, leftOut = BackupAppearance(badTheme, badFonts, badPhoto, filePrefs, curPrefs)
	if !leftOut {
		t.Error("expected leftOut=true for unsafe backup appearance")
	}
	if values[theme.BannerKey] != "" || values[theme.FontsKey] != "" {
		t.Errorf("unsafe banner/fonts kept: %v", values)
	}
	if strings.Contains(values[theme.ThemeKey], "example.com") || strings.Contains(values[theme.ThemeKey], "huge") || !strings.Contains(values[theme.ThemeKey], "#123456") {
		t.Errorf("unsafe theme not cleaned: %q", values[theme.ThemeKey])
	}
}
