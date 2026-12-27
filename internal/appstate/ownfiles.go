// SPDX-License-Identifier: MIT

package appstate

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// The contents of files belong to the device and are not synced: they are beside the records. After a
// restore they are in the records until device.MoveFiles has moved them. So a record goes to other
// devices without them, and one from another device leaves those here alone (formal/artifacts/MoveOut.tla).

// ExportJSONForOthers is ExportJSON for sync, so without the contents of files.
func (a *App) ExportJSONForOthers() ([]byte, error) {
	ds, err := a.store.Snapshot()
	if err != nil {
		return nil, err
	}
	leaveOut(&ds)
	ds.Artifacts = slices.Clone(ds.Artifacts)
	for i, file := range ds.Artifacts {
		ds.Artifacts[i] = artifacts.Light(file)
	}
	return store.Export(ds)
}

// withoutContents returns the saved record of a file without the contents it carries. It reports false
// when it cannot be read. None stays none.
func withoutContents(saved json.RawMessage) (json.RawMessage, bool) {
	if !bytes.Contains(saved, []byte(`"bytes"`)) {
		return saved, true
	}
	var file domain.Artifact
	if json.Unmarshal(saved, &file) != nil {
		return nil, false
	}
	if !artifacts.Carries(file) {
		return saved, true
	}
	out, err := json.Marshal(artifacts.Light(file))
	return out, err == nil
}

// carriedBy returns those of the files whose contents are in their records.
func carriedBy(files []domain.Artifact) map[string]domain.Artifact {
	out := make(map[string]domain.Artifact)
	for _, file := range files {
		if artifacts.Carries(file) {
			out[file.ID] = file
		}
	}
	return out
}

// lacks reports whether file is the same one as own and is without the contents that own carries.
func lacks(file, own domain.Artifact) bool {
	return artifacts.KeepsFile(file) && len(file.Bytes) == 0 && artifacts.Carries(own) &&
		(file.Digest == own.Digest || file.Digest == "" || own.Digest == "")
}

// withContentsOf returns the saved record of a file from another device with the contents that this one
// has in its own record of it. A record that has some of its own, or cannot be read, stays as it is.
func withContentsOf(saved json.RawMessage, own domain.Artifact) json.RawMessage {
	var file domain.Artifact
	if saved == nil || !artifacts.Carries(own) || json.Unmarshal(saved, &file) != nil || !lacks(file, own) {
		return saved
	}
	file.Bytes = own.Bytes
	out, err := json.Marshal(file)
	if err != nil {
		return saved
	}
	return out
}

// KeepContents gives the files of ds that come without contents those that the records of here carry.
func KeepContents(ds *store.Dataset, here []domain.Artifact) {
	own := carriedBy(here)
	if len(own) == 0 {
		return
	}
	ds.Artifacts = slices.Clone(ds.Artifacts)
	for i, file := range ds.Artifacts {
		if lacks(file, own[file.ID]) {
			ds.Artifacts[i].Bytes = own[file.ID].Bytes
		}
	}
}

// cameWith returns the change of the device's own notes that goes with changes from another device, when
// these bring files that are new here.
func cameWith(changes []store.RecordChange, here store.Dataset) []store.RecordChange {
	var files []domain.Artifact
	for _, c := range changes {
		var file domain.Artifact
		if c.Table == filesTable && c.After != nil && json.Unmarshal(c.After, &file) == nil {
			files = append(files, file)
		}
	}
	saved, had := here.KV[artifacts.PlacesKey]
	places := artifacts.ReadPlaces(saved)
	if !places.Came(here.Artifacts, files) {
		return nil
	}
	note := store.RecordChange{Table: valuesTable, ID: artifacts.PlacesKey, After: quote(places.Text())}
	if had {
		note.Before = quote(saved)
	}
	return []store.RecordChange{note}
}

func quote(text string) json.RawMessage {
	out, _ := json.Marshal(text) // a text always can
	return out
}
