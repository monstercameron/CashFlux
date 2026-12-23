// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/theme"
)

// A household from somewhere else brings its look along, but only what the app can show by itself.
func TestImportsTakeOverOnlyALookThatCanBeUsed(t *testing.T) {
	const (
		photo = `{"kind":"image","value":"data:image/png;base64,iVBORw0KGgo=","name":"Hero"}`
		away  = `{"kind":"image","value":"https://example.com/a.png","name":"Hero"}`
		fonts = `[{"family":"A","mime":"font/woff2","dataUrl":"https://example.com/a.woff2"}]`
	)
	for _, tc := range []struct {
		name, banner, fonts     string
		wantBanner, wantNoFonts bool
	}{
		{"usable", photo, "", true, true},
		{"not usable", away, fonts, false, true},
	} {
		ds := store.EmptyDataset()
		ds.SettingsKV = map[string]string{theme.BannerKey: tc.banner, "cashflux:other": "kept"}
		if tc.fonts != "" {
			ds.SettingsKV[theme.FontsKey] = tc.fonts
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
		for name, load := range map[string]func(*App) error{
			"JSON":   func(a *App) error { return a.ImportJSONWithBlobs(asJSON) },
			"SQLite": func(a *App) error { return a.ImportSQLite(asSQLite) },
		} {
			t.Run(tc.name+" "+name, func(t *testing.T) {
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
					if banner := values[theme.BannerKey]; tc.wantBanner && banner != tc.banner || !tc.wantBanner && banner != "" {
						t.Errorf("banner is %q", banner)
					}
				}
				if saved := got.SettingsKV[theme.FontsKey]; tc.wantNoFonts && saved != "" {
					t.Errorf("fonts are %q", saved)
				}
				if got.SettingsKV["cashflux:other"] != "kept" {
					t.Error("another setting is gone")
				}
			})
		}
	}
}
