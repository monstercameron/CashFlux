// SPDX-License-Identifier: MIT

package appstate

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/theme"
)

// ownNames are saved values that belong to this device, besides those that should not be saved at all.
var ownNames = []string{"cashflux:credvault", "cashflux:member-pins", "cashflux:applock", "cashflux:notify:lastSeen", artifacts.PlacesKey}

// ownGroups are the beginnings of such names: what was remembered for signing in, the passkeys,
// and when this device was last opened.
var ownGroups = []string{"cashflux:cred:", "cashflux:webauthn-", "cashflux:visit:"}

// OwnNames returns the exact saved-value keys that belong to this device, besides those marked ShouldNotPersist.
func OwnNames() []string { return slices.Clone(ownNames) }

// OwnGroups returns the key prefixes that belong to this device.
func OwnGroups() []string { return slices.Clone(ownGroups) }

// OfDevice reports whether the saved value with this name belongs to this device and not to the
// household. It is in no file and in nothing that is synced, and none is taken from there.
func OfDevice(name string) bool {
	return slices.Contains(ownNames, name) ||
		slices.ContainsFunc(ownGroups, func(group string) bool { return strings.HasPrefix(name, group) }) ||
		atrest.Classify(name) == atrest.ShouldNotPersist
}

// LeaveOut takes out of ds what belongs to this device, before it becomes a file or a copy: the AI
// service and its key, the connection to a server and the values that OfDevice names. It reports
// whether there was something.
func LeaveOut(ds *store.Dataset) bool {
	parts := ownParts{KV: ds.KV, SettingsKV: ds.SettingsKV}
	parts.Settings.OpenAIKey, parts.Settings.OpenAIBaseURL = ds.Settings.OpenAIKey, ds.Settings.OpenAIBaseURL
	had := parts.any()
	leaveOut(ds)
	return had
}

func leaveOut(ds *store.Dataset) {
	ds.Settings.OpenAIKey, ds.Settings.OpenAIBaseURL = "", ""
	ds.KV, ds.SettingsKV = withOwn(ds.KV, nil), withOwn(ds.SettingsKV, nil)
	ds.KV = withPreferences(ds.KV, prefs.WithoutConnection(ds.KV[prefs.StorageKey]))
	ds.SettingsKV = withPreferences(ds.SettingsKV, prefs.WithoutConnection(ds.SettingsKV[prefs.StorageKey]))
}

// keepOwn puts what belongs to this device into ds, which came from somewhere else, in place of what ds
// has of it. So an import neither connects the device to a server nor signs it out, and the device asks
// the AI service that it asked before.
func (a *App) keepOwn(ds *store.Dataset) error {
	here, err := a.store.Snapshot()
	if err != nil {
		return err
	}
	KeepOwn(ds, here)
	return nil
}

// KeepOwn puts what belongs to this device, as it is in here, into ds in place of what ds has of it.
func KeepOwn(ds *store.Dataset, here store.Dataset) {
	ds.Settings.OpenAIKey, ds.Settings.OpenAIBaseURL = here.Settings.OpenAIKey, here.Settings.OpenAIBaseURL
	ds.KV, ds.SettingsKV = withOwn(ds.KV, here.KV), withOwn(ds.SettingsKV, here.SettingsKV)
	// Older versions had the preferences among the other values. They only count when there are no newer.
	own := cmp.Or(here.SettingsKV[prefs.StorageKey], here.KV[prefs.StorageKey])
	ds.KV = withPreferences(ds.KV, prefs.WithConnectionOf(ds.KV[prefs.StorageKey], "{}"))
	ds.SettingsKV = withPreferences(ds.SettingsKV, prefs.WithConnectionOf(ds.SettingsKV[prefs.StorageKey], own))
	theme.CheckSaved(ds.KV)
	theme.CheckSaved(ds.SettingsKV)
	KeepContents(ds, here.Artifacts)
}

// withOwn returns values with those of the device as they are in here, in place of what values has.
func withOwn(values, here map[string]string) map[string]string {
	maps.DeleteFunc(values, func(name, _ string) bool { return OfDevice(name) })
	for name, value := range here {
		if !OfDevice(name) {
			continue
		}
		if values == nil {
			values = make(map[string]string)
		}
		values[name] = value
	}
	return values
}

// withPreferences returns values with these saved preferences, or without any when they are empty.
func withPreferences(values map[string]string, saved string) map[string]string {
	if values[prefs.StorageKey] == saved {
		if saved == "" {
			delete(values, prefs.StorageKey)
		}
		return values
	}
	if values == nil {
		values = make(map[string]string)
	}
	if values[prefs.StorageKey] = saved; saved == "" {
		delete(values, prefs.StorageKey)
	}
	return values
}

// ownParts are the places of a saved household in which something of the device can be.
type ownParts struct {
	Settings struct {
		OpenAIKey     string `json:"openAiKey"`
		OpenAIBaseURL string `json:"openAiBaseUrl"`
	} `json:"settings"`
	KV         map[string]string `json:"appState"`
	SettingsKV map[string]string `json:"settingsState"`
}

// any reports whether something of the device is in them.
func (p ownParts) any() bool {
	for _, values := range []map[string]string{p.KV, p.SettingsKV} {
		if prefs.HasConnection(values[prefs.StorageKey]) {
			return true
		}
		for name := range values {
			if OfDevice(name) {
				return true
			}
		}
	}
	return p.Settings.OpenAIKey != "" || p.Settings.OpenAIBaseURL != ""
}

// DatasetForFile returns a saved household as it may leave this device: without what LeaveOut takes out.
func DatasetForFile(data []byte) ([]byte, error) {
	var has struct{ ownParts }
	if json.Unmarshal(data, &has) == nil && !has.any() {
		return data, nil
	}
	ds, err := store.Import(data)
	if err != nil {
		return nil, err
	}
	leaveOut(&ds)
	return store.Export(ds)
}

// ValuesForFile returns a copy of the saved values of a workspace as they may leave this device, in the
// preferences and in the household, which has the name dataset. What cannot be read is left out, because
// nobody can say what is in it.
func ValuesForFile(values map[string]string, dataset string) map[string]string {
	out := make(map[string]string, len(values))
	for name, value := range values {
		if !OfDevice(name) {
			out[name] = value
		}
	}
	if saved, ok := out[prefs.StorageKey]; ok {
		if out[prefs.StorageKey] = prefs.WithoutConnection(saved); out[prefs.StorageKey] == "" {
			delete(out, prefs.StorageKey)
		}
	}
	if saved := out[dataset]; saved != "" {
		clean, err := DatasetForFile([]byte(saved))
		if out[dataset] = string(clean); err != nil {
			delete(out, dataset)
		}
	}
	return out
}

// ValuesFromFile returns a copy of the saved values of an imported workspace bundle without
// device-local keys, with connection fields stripped from prefs, and with any saved household
// cleaned via DatasetFromFile (failing if the household cannot be read).
func ValuesFromFile(values map[string]string, dataset string) (map[string]string, error) {
	return ValuesFromFileKeeping(values, dataset, "", nil)
}

// ValuesFromFileKeeping returns a copy of an imported workspace bundle without device-local keys
// from the file, preserving this device's server connection and choices from currentPrefs and its
// own device values from currentDataset.
func ValuesFromFileKeeping(values map[string]string, dataset, currentPrefs string, currentDataset []byte) (map[string]string, error) {
	out := make(map[string]string, len(values))
	for name, value := range values {
		if !OfDevice(name) {
			out[name] = value
		}
	}
	if kept := prefs.WithConnectionOf(out[prefs.StorageKey], currentPrefs); kept == "" {
		delete(out, prefs.StorageKey)
	} else {
		out[prefs.StorageKey] = kept
	}
	if saved := out[dataset]; strings.TrimSpace(saved) != "" {
		clean, err := DatasetFromFile([]byte(saved), currentDataset)
		if err != nil {
			return nil, err
		}
		out[dataset] = string(clean)
	}
	return out, nil
}

// BackupAppearance validates the appearance fields of a full backup and preserves this device's server
// connection in prefs. Every appearance key is present in the returned map (empty when absent or left
// out), so restoring clears any prior value. leftOut reports whether any unsafe value was removed or
// replaced.
func BackupAppearance(themeJSON, fontsJSON, bannerJSON, prefsJSON, currentPrefs string) (values map[string]string, leftOut bool) {
	look := map[string]string{
		theme.ThemeKey:  themeJSON,
		theme.FontsKey:  fontsJSON,
		theme.BannerKey: bannerJSON,
	}
	leftOut = theme.CheckSaved(look)
	return map[string]string{
		theme.ThemeKey:   look[theme.ThemeKey],
		theme.FontsKey:   look[theme.FontsKey],
		theme.BannerKey:  look[theme.BannerKey],
		prefs.StorageKey: prefs.WithConnectionOf(prefsJSON, currentPrefs),
	}, leftOut
}

// DatasetFromFile returns a household from a file as this device may save it, with what belongs to the
// device as it is in here, the household that it takes the place of. One that is empty or cannot be read
// has nothing of the device.
func DatasetFromFile(data, here []byte) ([]byte, error) {
	ds, err := store.Import(data)
	if err != nil {
		return nil, err
	}
	now, err := store.Import(here)
	if err != nil {
		now = store.Dataset{}
	}
	KeepOwn(&ds, now)
	return store.Export(ds)
}

// omitTransient removes transient ShouldNotPersist secrets (such as a legacy
// web-search key or session tokens) while keeping the device's own connection
// and AI service address needed to reopen the household locally.
func omitTransient(ds *store.Dataset) {
	maps.DeleteFunc(ds.KV, func(name, _ string) bool { return atrest.Classify(name) == atrest.ShouldNotPersist })
	maps.DeleteFunc(ds.SettingsKV, func(name, _ string) bool { return atrest.Classify(name) == atrest.ShouldNotPersist })
}
