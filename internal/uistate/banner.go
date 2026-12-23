// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"encoding/json"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/theme"
)

const bannerStoreID = theme.BannerKey

// LoadBanner returns the saved dashboard banner (kept in its own localStorage
// slot, separate from the theme, since an uploaded image can be large). An empty
// or unreadable slot, or one with a banner that cannot be shown, yields none.
func LoadBanner() theme.Banner {
	raw := SettingKVGet(bannerStoreID)
	if raw == "" {
		return theme.Banner{}
	}
	var b theme.Banner
	if err := json.Unmarshal([]byte(raw), &b); err != nil || !b.Usable() {
		return theme.Banner{}
	}
	return b
}

// PersistBanner saves the dashboard banner to localStorage.
func PersistBanner(b theme.Banner) {
	data, err := json.Marshal(b)
	if err != nil {
		return
	}
	SettingKVSet(bannerStoreID, string(data))
}

// ApplyBanner reflects the banner onto the document root: it sets the
// --banner-bg custom property to the CSS background value and toggles a
// data-banner="on"/"off" attribute the stylesheet uses to show or collapse the
// dashboard banner band. Call it at boot and whenever the banner changes; the
// band repaints with no component re-render.
func ApplyBanner(b theme.Banner) {
	root := js.Global().Get("document").Get("documentElement")
	if root.IsNull() || root.IsUndefined() {
		return
	}
	css := b.CSS()
	if css == "" {
		root.Get("style").Call("removeProperty", "--banner-bg")
		root.Call("setAttribute", "data-banner", "off")
		return
	}
	root.Get("style").Call("setProperty", "--banner-bg", css)
	root.Call("setAttribute", "data-banner", "on")
}
