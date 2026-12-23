// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"maps"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

// LeaveOut takes out of ds what belongs to this device, before it becomes a file or a copy: the key of
// the AI service and the connection to a server. It reports whether there was something.
func LeaveOut(ds *store.Dataset) bool {
	parts := ownParts{KV: ds.KV, SettingsKV: ds.SettingsKV}
	parts.Settings.OpenAIKey = ds.Settings.OpenAIKey
	had := parts.any()
	leaveOut(ds)
	return had
}

func leaveOut(ds *store.Dataset) {
	ds.Settings.OpenAIKey = ""
	ds.KV = withPreferences(ds.KV, prefs.WithoutConnection(ds.KV[prefs.StorageKey]))
	ds.SettingsKV = withPreferences(ds.SettingsKV, prefs.WithoutConnection(ds.SettingsKV[prefs.StorageKey]))
}

// keepOwn puts what belongs to this device into ds, which came from somewhere else, in place of what ds
// has of it. So an import neither connects the device to a server nor signs it out.
func (a *App) keepOwn(ds *store.Dataset) error {
	here, err := a.store.Snapshot()
	if err != nil {
		return err
	}
	keepOwnOf(ds, here)
	return nil
}

func keepOwnOf(ds *store.Dataset, here store.Dataset) {
	ds.Settings.OpenAIKey = here.Settings.OpenAIKey
	// Older versions had the preferences among the other values. They only count when there are no newer.
	own := here.SettingsKV[prefs.StorageKey]
	if own == "" {
		own = here.KV[prefs.StorageKey]
	}
	ds.KV = withPreferences(ds.KV, prefs.WithoutConnection(ds.KV[prefs.StorageKey]))
	ds.SettingsKV = withPreferences(ds.SettingsKV, prefs.WithConnectionOf(ds.SettingsKV[prefs.StorageKey], own))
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
		OpenAIKey string `json:"openAiKey"`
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
	}
	return p.Settings.OpenAIKey != ""
}

// DatasetForFile returns a saved household as it may leave this device: without the key of the AI
// service and without the connection to a server.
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
	out := maps.Clone(values)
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
	keepOwnOf(&ds, now)
	return store.Export(ds)
}
