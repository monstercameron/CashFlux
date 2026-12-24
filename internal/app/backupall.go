// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/restorepreview"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

// Appearance side-state keys — device-local localStorage values that live outside
// any workspace's dataset, so a full backup carries them too.
const (
	themeKey  = "cashflux:theme"
	fontsKey  = "cashflux:fonts"
	bannerKey = "cashflux:banner"
	prefsKey  = "cashflux:prefs"
)

// stripConnectionPrefs returns a copy of the values of a workspace without what belongs to this device.
// The preferences are one of perWorkspaceKeys, so they are in every workspace that is put aside and in
// every exported one.
func stripConnectionPrefs(bundle map[string]string) map[string]string {
	return appstate.ValuesForFile(bundle, datasetStoreKey)
}

// stripDatasetDeviceSecrets is the last step before a whole household is sent. Older ones may still
// carry values of this device. It reports whether there was something.
func stripDatasetDeviceSecrets(ds *store.Dataset) bool { return appstate.LeaveOut(ds) }

// gatherBackupDatasets returns every workspace's dataset JSON. The active
// workspace's dataset is taken live (activeDS) so the backup is current even if the
// autosave ticker hasn't flushed it to localStorage yet; an inactive one's comes
// from its saved blob. With no registry yet (a fresh install), it backs up just the
// active dataset.
func gatherBackupDatasets(r workspace.Registry, activeDS string) ([]string, error) {
	datasets := []string{}
	if len(r.Workspaces) == 0 {
		if activeDS == "" {
			return nil, errors.New("active workspace dataset is unavailable")
		}
		datasets = append(datasets, activeDS)
		return datasets, nil
	}
	app := appstate.Default
	for _, w := range r.Workspaces {
		ds := loadBlob(w.ID)[datasetStoreKey]
		if w.ID == r.ActiveID {
			ds = activeDS
		} else if ds != "" {
			if app == nil {
				return nil, errors.New("active dataset is unavailable")
			}
			complete, err := app.CompleteArtifactSnapshot([]byte(ds))
			if err != nil {
				return nil, fmt.Errorf("complete backup for workspace %s: %w", w.ID, err)
			}
			ds = string(complete)
		}
		if ds == "" {
			return nil, fmt.Errorf("workspace %s dataset is unavailable", w.ID)
		}
		datasets = append(datasets, ds)
	}
	return datasets, nil
}

// activeDataset serializes the live active-workspace dataset (OpenAI key redacted,
// artifact image bytes rehydrated from IndexedDB so the backup is fully
// self-contained), or "" when unavailable.
func activeDataset() (string, error) {
	app := appstate.Default
	if app == nil {
		return "", errors.New("active dataset is unavailable")
	}
	data, err := app.ExportJSONRedactedWithBlobs()
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// marshalFullBackup gathers the whole install — every workspace's dataset, the
// workspace registry, and the device-local appearance side-state — into one
// versioned backup envelope and serialises it.
//
// Extracted so the plain and the passphrase-encrypted backups (LF-2) build the
// SAME bytes. Two builders would eventually diverge, and the divergence would
// only be discovered by someone restoring a backup and finding a piece of their
// install missing — the worst possible time and the worst possible way.
func marshalFullBackup() ([]byte, error) {
	r := loadRegistry()
	active, err := activeDataset()
	if err != nil {
		return nil, err
	}
	datasets, err := gatherBackupDatasets(r, active)
	if err != nil {
		return nil, err
	}
	env := backup.Envelope{
		Datasets:          datasets,
		WorkspaceRegistry: lsGet(workspacesKey),
		Appearance: backup.Appearance{
			Theme:  lsGet(themeKey),
			Fonts:  lsGet(fontsKey),
			Banner: lsGet(bannerKey),
			// Stripped of the server URL, bearer token and CSRF token. A full
			// backup is the file most likely to end up in a sync folder, and it
			// carried a live access token in the clear.
			Prefs: strippedPrefsForBackup(),
		},
	}
	return backup.MarshalEnvelope(env)
}

// backupEverything gathers the whole install — every workspace's dataset, the
// workspace registry, and the device-local appearance side-state — into one
// versioned backup envelope and downloads it as a single JSON file (L9). Unlike a
// single-workspace export, this is a lossless snapshot of the entire app, for
// moving to a new device or keeping a safety copy.
func backupEverything() {
	go func() {
		data, err := marshalFullBackup()
		if err != nil {
			paletteNotify(uistate.T("backup.everythingErr"), true)
			return
		}
		downloadBytes("cashflux-backup.json", "application/json", data)
		recordBackupNow() // C299: stamp so "Last backed up" reflects full backups too
		paletteNotify(uistate.T("backup.everythingDone"), false)
	}()
}

// restoreFromBackup picks a full-backup JSON file, confirms the (destructive)
// replace, writes its contents back into localStorage, and reloads so boot
// re-hydrates the restored install (L9). It's the inverse of backupEverything.
func restoreFromBackup() {
	restoreFromBackupEncrypted()
}

// applyBackup saves everything in a backup at once and reloads the page with it. The connection to a
// server stays as it is on this device, in each workspace for itself: a backup has none.
func applyBackup(env backup.Envelope) {
	if datasetQuarantined {
		paletteNotify("This data is quarantined. Download or recover it before restoring a backup.", true)
		return
	}
	values, leftOut := appstate.BackupAppearance(env.Appearance.Theme, env.Appearance.Fonts, env.Appearance.Banner, env.Appearance.Prefs, lsGet(prefsKey))
	if leftOut {
		slog.Warn("restore: left out appearance that is not safe to use")
	}
	r := env.Registry()
	datasets, err := connectedDatasets(env, r)
	if err != nil {
		if errors.Is(err, store.ErrNewer) {
			paletteNotify(uistate.T("backup.restoreNewer"), true)
			return
		}
		paletteNotify(uistate.ReplaceFailure(err, uistate.T("backup.restoreErr")), true)
		return
	}
	if len(r.Workspaces) > 0 {
		values[workspacesKey] = env.WorkspaceRegistry
	} else {
		// The backup of a device without a list of workspaces takes the place of the open one.
		values[datasetStoreKey] = datasets[0]
	}
	for i, w := range r.Workspaces {
		if i >= len(datasets) {
			break
		}
		if w.ID == r.ActiveID {
			values[datasetStoreKey] = datasets[i]
			continue
		}
		b, _ := json.Marshal(map[string]string{datasetStoreKey: datasets[i]})
		values[wsBlobKey(w.ID)] = string(b)
	}
	replaced := []string{recordWorkspace()}
	if len(r.Workspaces) > 0 {
		for _, w := range loadRegistry().Workspaces {
			replaced = append(replaced, w.ID)
		}
		for _, w := range r.Workspaces {
			replaced = append(replaced, w.ID)
		}
	}
	replaceHousehold(uistate.T("replace.beforeRestore"), func(bool) {
		commitThenReload(values, workspaceReplaceAll, replaced...)
	})
}

// connectedDatasets returns the datasets of a backup, each with the connection that the workspace of the
// same id has on this device. One that is new here has none.
func connectedDatasets(env backup.Envelope, r workspace.Registry) ([]string, error) {
	// A household that cannot be read any more is a reason to restore one, so it is not in the way.
	var open []byte
	if app := appstate.Default; app != nil {
		open, _ = app.ExportJSONRedacted()
	}
	openID := loadRegistry().ActiveID
	out := make([]string, 0, len(env.Datasets))
	for i, saved := range env.Datasets {
		var here []byte
		switch {
		case i >= len(r.Workspaces) || r.Workspaces[i].ID == openID:
			here = open
		default:
			here = []byte(loadBlob(r.Workspaces[i].ID)[datasetStoreKey])
		}
		if err := uistate.MayReplace(here, []byte(saved)); err != nil {
			return nil, err
		}
		data, err := appstate.DatasetFromFile([]byte(saved), here)
		if err != nil {
			return nil, err
		}
		out = append(out, string(data))
	}
	return out, nil
}

// strippedPrefsForBackup reads this device's prefs with the connection fields
// removed, ready to travel in a backup file.
func strippedPrefsForBackup() string {
	return stripConnectionPrefs(map[string]string{prefsKey: lsGet(prefsKey)})[prefsKey]
}

// restoreConfirmMessage builds the confirmation, with a before-and-after when
// the two datasets can be compared.
//
// Falls back to the plain warning when the backup's dataset cannot be read. A
// comparison the app is not sure of would be worse than none: this is the
// message somebody decides on, and a wrong count here is a wrong decision.
func restoreConfirmMessage(env backup.Envelope) string {
	base := uistate.T("backup.restoreConfirm")
	if uistate.LoadPrefs().ServerURL == "" {
		base += " " + uistate.T("backup.restoreConnect")
	}
	if len(loadRegistry().Workspaces) > 1 && len(env.Registry().Workspaces) > 0 {
		base += " " + uistate.T("replace.others")
	}
	nowSide, ok1 := currentSide()
	backupSide, ok2 := envelopeSide(env)
	if !ok1 || !ok2 {
		return base
	}
	p := restorepreview.Build(nowSide, backupSide)
	if len(p.Lines) == 0 {
		return base
	}
	parts := make([]string, 0, len(p.Lines))
	for _, l := range p.Lines {
		parts = append(parts, uistate.T("restore.line", l.Now, l.After, l.Entity))
	}
	msg := base + " " + uistate.T("restore.compare", strings.Join(parts, ", ")) + "."
	if p.AnyLoss() {
		// The loss figure leads the warning, because it is the only number here
		// that describes something that cannot be got back.
		msg = base + " " + uistate.T("restore.loses", p.LostRecords) + " " +
			uistate.T("restore.compare", strings.Join(parts, ", ")) + "."
	}
	switch {
	case p.Stale:
		msg += " " + uistate.T("restore.stale", p.GapDays)
	case p.Newer:
		msg += " " + uistate.T("restore.newer", p.GapDays)
	}
	return msg
}

// currentSide counts the live dataset.
func currentSide() (restorepreview.Side, bool) {
	app := appstate.Default
	if app == nil {
		return restorepreview.Side{}, false
	}
	ds, err := app.Store().Snapshot()
	return restorepreview.SideOf(ds), err == nil
}

// envelopeSide counts the dataset in a backup that belongs to the open workspace.
//
// That one only: a restore replaces every workspace, but the comparison a
// person can actually check is against the data they are looking at. Counting
// all of them together would produce a total that matches nothing on screen.
func envelopeSide(env backup.Envelope) (restorepreview.Side, bool) {
	if len(env.Datasets) == 0 {
		return restorepreview.Side{}, false
	}
	var ds store.Dataset
	if err := json.Unmarshal([]byte(env.Household(loadRegistry().ActiveID)), &ds); err != nil {
		return restorepreview.Side{}, false
	}
	return restorepreview.SideOf(ds), true
}

// checkHouseholdFile says what is wrong with the file of a household, before a person is asked whether
// it may replace theirs.
func checkHouseholdFile(data []byte) error {
	_, err := store.Import(data)
	return err
}
