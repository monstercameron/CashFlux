// SPDX-License-Identifier: MIT

// Pure helpers for keeping this device's values out of anything that leaves it, and those of
// others out of this device. No build tag and no syscall/js, so they unit-test natively. What
// belongs to a device is decided in one place, internal/appstate/ownvalues.go.
package app

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/store"
)

// stripConnectionPrefs returns a copy of the values of a workspace without what belongs to this device.
// The preferences are one of perWorkspaceKeys, so they are in every workspace that is put aside and in
// every exported one.
func stripConnectionPrefs(bundle map[string]string) map[string]string {
	return appstate.ValuesForFile(bundle, datasetStoreKey)
}

// stripConnectionPrefsJSON does the same for the saved preferences on their own, as the full backup has
// them. Preferences that cannot be read come back empty.
func stripConnectionPrefsJSON(raw string) string {
	return stripConnectionPrefs(map[string]string{prefsStoreKey: raw})[prefsStoreKey]
}

// stripDatasetDeviceSecrets is the last step before a whole household is sent. Older ones may still
// carry values of this device. It reports whether there was something.
func stripDatasetDeviceSecrets(ds *store.Dataset) bool { return appstate.LeaveOut(ds) }

// workspaceFromFile returns the values of a workspace from a file as this device may keep them. The file
// may come from anybody, so nothing in it decides what this device is connected to. The workspace is new
// here: it is connected to no server and asks the AI service at aiAddress, the one of this device.
func workspaceFromFile(bundle map[string]string, aiAddress string) (map[string]string, error) {
	out := stripConnectionPrefs(bundle)
	saved := bundle[datasetStoreKey]
	if strings.TrimSpace(saved) == "" {
		return out, nil
	}
	clean, err := appstate.DatasetFromFile([]byte(saved), nil, aiAddress)
	if err != nil {
		return nil, err
	}
	out[datasetStoreKey] = string(clean)
	return out, nil
}

// datasetsFromFile returns the households of a backup as this device may keep them. The function here
// returns the household that the one at an index takes the place of, whose connection and other values
// of the device stay, or nothing when it is new. A new one gets what workspaceFromFile gives.
func datasetsFromFile(saved []string, here func(index int) []byte, aiAddress string) ([]string, error) {
	out := make([]string, 0, len(saved))
	for i, one := range saved {
		clean, err := appstate.DatasetFromFile([]byte(one), here(i), aiAddress)
		if err != nil {
			return nil, err
		}
		out = append(out, string(clean))
	}
	return out, nil
}

// prefsStoreKey is the canonical localStorage key holding this device's prefs.
const prefsStoreKey = "cashflux:prefs"

// datasetStoreKey is the localStorage key holding the autosaved dataset, so the
// app's data survives a page reload (previously every reload reset to the sample
// dataset). The OpenAI key is redacted before saving — it stays session-only.
const datasetStoreKey = "cashflux:dataset"
