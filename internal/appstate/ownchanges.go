// SPDX-License-Identifier: MIT

package appstate

import (
	"bytes"
	"cmp"
	"encoding/json"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Sync sends whole households and single changes. A household goes through LeaveOut and keepOwn, a
// change through ChangesForOthers and ChangesForHere.

// The tables of the values that have a name, and the one of the settings.
const (
	valuesTable        = "appkv"
	settingValuesTable = "settingskv"
	settingsTable      = "settings"
	filesTable         = "artifacts"
	auditLogTable      = "audit_log"
)

// isHistoryHousekeeping reports whether c is an audit_log deletion or value-pruning update from
// Kernel.TrimHistory. Clearing old history values is local housekeeping and is never synced.
func isHistoryHousekeeping(c store.RecordChange) bool {
	if c.Table != auditLogTable || c.Before == nil {
		return false
	}
	if c.After == nil {
		return true
	}
	var e auditlog.Entry
	if json.Unmarshal(c.After, &e) != nil {
		return false
	}
	return e.Dropped || e.Whole || e.Command == "history.trim"
}

// ChangesForOthers returns changes as other devices may have them: without what belongs to this device.
// A change that was only about that is not in them, and neither is one that cannot be read, because
// nobody can say what is in it.
func ChangesForOthers(changes []store.RecordChange) []store.RecordChange {
	out := make([]store.RecordChange, 0, len(changes))
	for _, c := range changes {
		var clean func(json.RawMessage) (json.RawMessage, bool)
		switch {
		case isHistoryHousekeeping(c):
			continue
		case isValue(c) && OfDevice(c.ID):
			continue
		case isValue(c) && c.ID == prefs.StorageKey:
			clean = func(saved json.RawMessage) (json.RawMessage, bool) {
				return mapPreferences(saved, prefs.WithoutConnection)
			}
		case c.Table == settingsTable:
			clean = func(saved json.RawMessage) (json.RawMessage, bool) { return withAIOf(saved, store.Settings{}) }
		case c.Table == filesTable:
			clean = withoutContents
		default:
			out = append(out, c)
			continue
		}
		after, ok := clean(c.After)
		if !ok {
			continue
		}
		// What stood there before is only for comparing. When it cannot be read it is left out.
		before, ok := clean(c.Before)
		if ok && bytes.Equal(before, after) {
			continue
		}
		c.Before, c.After = before, after
		out = append(out, c)
	}
	return out
}

// ChangesForHere returns the changes of another device as this one may save them: with what belongs to
// this device as it is now, in place of what they have of it. Files that are new here are noted in the same
// step, because their contents are on another device.
func (a *App) ChangesForHere(changes []store.RecordChange) ([]store.RecordChange, error) {
	here, err := a.store.Snapshot()
	if err != nil {
		return nil, err
	}
	own := map[string]string{
		valuesTable:        here.KV[prefs.StorageKey],
		settingValuesTable: cmp.Or(here.SettingsKV[prefs.StorageKey], here.KV[prefs.StorageKey]),
	}
	files := carriedBy(here.Artifacts)
	out := make([]store.RecordChange, 0, len(changes))
	for _, c := range changes {
		ok := true
		switch {
		case isHistoryHousekeeping(c):
			continue
		case isValue(c) && OfDevice(c.ID):
			continue
		case isValue(c) && c.ID == prefs.StorageKey:
			// When the other device has removed its preferences, the connection of this one stays.
			none := json.RawMessage(`"{}"`)
			removed := c.After == nil
			if removed {
				c.After = none
			}
			c.After, ok = mapPreferences(c.After, func(saved string) string {
				return prefs.WithConnectionOf(saved, own[c.Table])
			})
			if removed && bytes.Equal(c.After, none) {
				c.After = nil
			}
		case c.Table == settingsTable:
			c.After, ok = withAIOf(c.After, here.Settings)
		case c.Table == filesTable:
			c.After = withContentsOf(c.After, files[c.ID])
		}
		if ok {
			out = append(out, c)
		}
	}
	return append(out, cameWith(out, here)...), nil
}

// SaveChangesOfOthers saves the changes of another device, without touching what belongs to this one.
// units are what the other device counts its amounts in.
func (a *App) SaveChangesOfOthers(changes []store.RecordChange, units currency.Units) error {
	changes, err := a.ChangesForHere(changes)
	if err != nil {
		return err
	}
	return a.store.ReplayFrom(changes, units)
}

// SaveChangesOfOthersAt is SaveChangesOfOthers gated on the store's change cursor still equalling
// base inside the same SQLite transaction. It returns store.ErrStaleCommit if any local write
// intervened, and otherwise returns the exact in-transaction change cursor after the replay.
func (a *App) SaveChangesOfOthersAt(changes []store.RecordChange, units currency.Units, base uint64) (uint64, error) {
	changes, err := a.ChangesForHere(changes)
	if err != nil {
		return 0, err
	}
	return a.store.ReplayFromAt(changes, units, base)
}

func isValue(c store.RecordChange) bool {
	return c.Table == valuesTable || c.Table == settingValuesTable
}

// mapPreferences returns the saved preferences of a change after turn. It reports false when they
// cannot be read. None stay none.
func mapPreferences(saved json.RawMessage, turn func(string) string) (json.RawMessage, bool) {
	if saved == nil {
		return nil, true
	}
	var value string
	if json.Unmarshal(saved, &value) != nil || prefs.WithoutConnection(value) == "" {
		return nil, false
	}
	out, err := json.Marshal(turn(value))
	return out, err == nil
}

// withAIOf returns the saved settings of a change with the AI service of own and its key. It reports
// false when they cannot be read. None stay none.
func withAIOf(saved json.RawMessage, own store.Settings) (json.RawMessage, bool) {
	if saved == nil {
		return nil, true
	}
	var settings store.Settings
	if json.Unmarshal(saved, &settings) != nil {
		return nil, false
	}
	settings.OpenAIKey, settings.OpenAIBaseURL = own.OpenAIKey, own.OpenAIBaseURL
	out, err := json.Marshal(settings)
	return out, err == nil
}
