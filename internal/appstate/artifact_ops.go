// SPDX-License-Identifier: MIT

package appstate

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// SetBlobStore wires in an IndexedDB-backed binary blob store so that artifact
// file bytes are kept out of the main localStorage JSON blob. Called once by
// the wasm entry point after successfully opening IndexedDB. A nil argument
// clears the blob store (falls back to embedding bytes in the dataset).
func (a *App) SetBlobStore(s artifactstore.Store) { a.blobs = s }

// BlobStoreUsage returns the last cached blob-store usage in bytes. The value
// is updated by RefreshBlobUsage, which must be called from outside the render
// path (e.g. after PutArtifact, DeleteArtifact, or on a background ticker).
// Returns 0 when no blob store is wired in or usage has not yet been queried.
// Safe to call from render functions — never blocks.
func (a *App) BlobStoreUsage() int64 {
	return a.blobUsageCache
}

// RefreshBlobUsage queries the blob store for its current usage and updates the
// cached value returned by BlobStoreUsage. This must be called from outside the
// render path (the IDB Usage call is async and would deadlock in the wasm render
// goroutine). Callers: initBlobStore (initial probe), PutArtifact, DeleteArtifact.
func (a *App) RefreshBlobUsage() {
	if a.blobs == nil {
		return
	}
	n, err := a.blobs.Usage()
	if err != nil {
		a.log.Warn("blob store usage query failed", "err", err)
		return
	}
	a.blobUsageCache = n
}

// StoreBlobForArtifact moves the binary bytes of an artifact that keeps its file into
// the blob store, stripping them from the artifact record so the main dataset
// JSON stays small. If the blob store is unavailable, the bytes remain on the
// artifact (the inline fallback path). Returns the modified artifact (bytes
// cleared if the put succeeded) so the caller can decide what to persist.
func (a *App) StoreBlobForArtifact(art domain.Artifact) (domain.Artifact, error) {
	if a.blobs == nil || !artifacts.KeepsFile(art) || len(art.Bytes) == 0 {
		return art, nil
	}
	if err := a.blobs.Put(art.ID, art.MIME, art.Bytes); err != nil {
		return art, fmt.Errorf("appstate: store blob for artifact %s: %w", art.ID, err)
	}
	art.Bytes = nil
	return art, nil
}

// KeepFile puts the contents of a file into this device's file store. It reports false when there
// is no such store, so the contents have to stay in the record. It waits for the browser, so it
// must not run inside an event callback.
func (a *App) KeepFile(id, mime string, data []byte) (bool, error) {
	if a.blobs == nil || len(data) == 0 {
		return false, nil
	}
	if err := a.blobs.Put(id, mime, data); err != nil {
		return false, fmt.Errorf("appstate: store file %s: %w", id, err)
	}
	return true, nil
}

// DropFile takes the contents of a file out of the file store. A failure only wastes space, so it
// is logged. Like KeepFile it must not run inside an event callback.
func (a *App) DropFile(id string) {
	if a.blobs == nil {
		return
	}
	if err := a.blobs.Delete(id); err != nil {
		a.log.Warn("delete a stored file", "id", id, "err", err)
	}
}

// GetBlobForArtifact fetches binary bytes from the blob store for the given
// artifact ID. Returns (nil, nil) when the blob store is not wired in or the
// ID is not found. An error is returned only for actual storage failures.
func (a *App) GetBlobForArtifact(id string) ([]byte, error) {
	if a.blobs == nil {
		return nil, nil
	}
	_, data, ok, err := a.blobs.Get(id)
	if err != nil {
		return nil, fmt.Errorf("appstate: get blob for artifact %s: %w", id, err)
	}
	if !ok {
		return nil, nil
	}
	return data, nil
}

// fileLabel is what a person calls a file, for messages about one that is missing.
func fileLabel(art domain.Artifact) string {
	return cmp.Or(strings.TrimSpace(art.Name), art.File, art.ID)
}

// rehydrateArtifactBytes fills in Bytes for each artifact whose file is kept outside its record and has none
// stored in the dataset by fetching them from the blob store. This is safe to
// call only from non-render paths (export/import)
// because the wasm IDB implementation blocks on a channel — calling it from a
// render function would deadlock the single-threaded wasm runtime.
func (a *App) rehydrateArtifactBytes(arts []domain.Artifact) error {
	for i := range arts {
		if len(arts[i].Bytes) > 0 {
			if artifacts.KeepsFile(arts[i]) && arts[i].Size > 0 && len(arts[i].Bytes) != arts[i].Size {
				return fmt.Errorf("appstate: file %q has %d inline bytes, expected %d", fileLabel(arts[i]), len(arts[i].Bytes), arts[i].Size)
			}
			continue // already present
		}
		if !artifacts.KeepsFile(arts[i]) {
			continue // everything there is of it is in the record
		}
		if a.blobs == nil {
			if arts[i].Size > 0 || arts[i].BlobRef != nil {
				return fmt.Errorf("appstate: file %q has no local blob store", fileLabel(arts[i]))
			}
			continue
		}
		_, data, ok, err := a.blobs.Get(arts[i].ID)
		if err != nil {
			return fmt.Errorf("appstate: read file %q for export: %w", fileLabel(arts[i]), err)
		}
		if ok && len(data) > 0 {
			if arts[i].Size > 0 && len(data) != arts[i].Size {
				return fmt.Errorf("appstate: file %q has %d local bytes, expected %d", fileLabel(arts[i]), len(data), arts[i].Size)
			}
			arts[i].Bytes = data
		} else if arts[i].Size > 0 || arts[i].BlobRef != nil {
			return fmt.Errorf("appstate: file %q is missing local bytes", fileLabel(arts[i]))
		}
	}
	return nil
}

func (a *App) rehydrateArtifactBytesWithResolver(arts []domain.Artifact, resolve func(domain.Artifact) ([]byte, error)) error {
	for i := range arts {
		if localErr := a.rehydrateArtifactBytes(arts[i : i+1]); localErr != nil {
			if resolve == nil {
				return localErr
			}
			data, err := resolve(arts[i])
			if err != nil {
				return fmt.Errorf("%w; could not recover the file: %v", localErr, err)
			}
			if len(data) == 0 || (arts[i].Size > 0 && len(data) != arts[i].Size) {
				return fmt.Errorf("%w; recovered file has an unexpected size", localErr)
			}
			arts[i].Bytes = append([]byte(nil), data...)
		}
	}
	return nil
}

// stashArtifactBytes is rehydrateArtifactBytes' inverse, run on the way IN:
// embedded artifact image bytes are moved to the blob store and cleared from
// the record, so the dataset SQLite holds — and the autosave writes back to
// localStorage — stays lightweight.
//
// Shared by every import path rather than written per path. The two importers
// (JSON and SQLite) have to treat artifacts identically or a file exported from
// one and imported through the other would gain or lose its images, and that is
// the kind of divergence only discovered by someone whose receipts vanished.
func (a *App) stashArtifactBytes(arts []domain.Artifact) {
	if a.blobs == nil {
		return
	}
	for i := range arts {
		art := &arts[i]
		if !artifacts.KeepsFile(*art) || len(art.Bytes) == 0 {
			continue
		}
		if err := a.blobs.Put(art.ID, art.MIME, art.Bytes); err != nil {
			a.log.Warn("blob store put during import failed", "id", art.ID, "err", err)
			continue
		}
		art.Bytes = nil // strip from the SQLite record
	}
}

// ExportJSONWithBlobs serializes the whole dataset, gathering artifact image
// bytes from the blob store so the backup is fully self-contained (an import
// on a fresh device works without access to the original IndexedDB). This is
// the export path for both manual backups and the autosave (redacted) snapshot.
// Call from a goroutine or event handler, never from a render function.
func (a *App) ExportJSONWithBlobs() ([]byte, error) {
	ds, err := a.store.Snapshot()
	if err != nil {
		return nil, err
	}
	leaveOut(&ds)
	if err := a.rehydrateArtifactBytes(ds.Artifacts); err != nil {
		return nil, err
	}
	return store.Export(ds)
}

// ExportJSONRedactedWithBlobs is the redacted blob-bearing dataset export.
func (a *App) ExportJSONRedactedWithBlobs() ([]byte, error) {
	ds, err := a.store.Snapshot()
	if err != nil {
		return nil, err
	}
	leaveOut(&ds)
	if err := a.rehydrateArtifactBytes(ds.Artifacts); err != nil {
		return nil, err
	}
	return store.Export(ds)
}

// CompleteArtifactSnapshot adds local blob-backed bytes to an already committed
// portable snapshot. It reads artifact metadata from that snapshot, not live
// SQLite rows, so a later financial edit cannot enter an earlier sync push.
// Missing or unreadable bytes fail the push instead of publishing a fileless
// server copy. Legacy device credentials are removed before a queued snapshot
// can become a sync payload or an inactive-workspace backup dataset.
func (a *App) CompleteArtifactSnapshot(data []byte) ([]byte, error) {
	return a.CompleteArtifactSnapshotWithResolver(data, nil)
}

// CompleteArtifactSnapshotWithResolver can fill an unavailable local file from
// a verified external copy without changing the live artifact store.
func (a *App) CompleteArtifactSnapshotWithResolver(data []byte, resolve func(domain.Artifact) ([]byte, error)) ([]byte, error) {
	var probe struct {
		Artifacts []domain.Artifact `json:"artifacts"`
		ownParts
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("appstate: inspect committed artifacts: %w", err)
	}
	needBlobs := false
	for _, art := range probe.Artifacts {
		if artifacts.KeepsFile(art) && ((len(art.Bytes) == 0 && (art.Size > 0 || art.BlobRef != nil)) || (art.Size > 0 && len(art.Bytes) > 0 && len(art.Bytes) != art.Size)) {
			needBlobs = true
			break
		}
	}
	if !needBlobs && !probe.any() {
		return data, nil
	}
	ds, err := store.Import(data)
	if err != nil {
		return nil, fmt.Errorf("appstate: import committed artifact snapshot: %w", err)
	}
	leaveOut(&ds)
	if err := a.rehydrateArtifactBytesWithResolver(ds.Artifacts, resolve); err != nil {
		return nil, err
	}
	return store.Export(ds)
}

// ImportJSONWithBlobs replaces all data with the given dataset JSON. When a
// blob store is wired in, artifact image bytes embedded in the import are moved
// to IndexedDB and cleared from the in-memory record, so the next autosave does
// not write them back into localStorage. The key of the AI service and the connection to a server stay
// as they are on this device, whatever the import has.
func (a *App) ImportJSONWithBlobs(data []byte) error {
	ds, err := store.Import(data)
	if err != nil {
		return err
	}
	return a.replaceWith(ds)
}

// ImportJSONWithBlobsAt is ImportJSONWithBlobs gated on the store's change cursor still equalling
// base inside the same SQLite transaction. It returns store.ErrStaleCommit if any local write
// intervened, and otherwise returns the exact in-transaction change cursor after the load.
func (a *App) ImportJSONWithBlobsAt(data []byte, base uint64) (uint64, error) {
	ds, err := store.Import(data)
	if err != nil {
		return 0, err
	}
	here, err := a.store.Snapshot()
	if err != nil {
		return 0, err
	}
	KeepOwn(&ds, here)
	// This is what sync brings, so contents of the files that are new here are on another device.
	if places := artifacts.ReadPlaces(ds.KV[artifacts.PlacesKey]); places.Came(here.Artifacts, ds.Artifacts) {
		if ds.KV == nil {
			ds.KV = map[string]string{}
		}
		ds.KV[artifacts.PlacesKey] = places.Text()
	}
	return a.takePlaceAt(ds, base)
}

func (a *App) replaceWith(ds store.Dataset) error {
	if err := a.keepOwn(&ds); err != nil {
		return err
	}
	return a.takePlace(ds)
}

// ImportFile is ImportJSONWithBlobs for a file or a copy that a person has chosen, and needs the right
// to replace the household. What comes from the server needs none, so that it also reaches people who
// only look.
func (a *App) ImportFile(data []byte) error {
	ds, err := store.Import(data)
	if err != nil {
		return err
	}
	if err := a.mayReplace(ds); err != nil {
		return err
	}
	return a.replaceWith(ds)
}

// OpenJSON replaces all data with a household that this device has saved itself, such as another
// workspace, with the connection to a server that was saved with it. A file, or what came from another
// device, is for ImportJSONWithBlobs.
func (a *App) OpenJSON(data []byte) error {
	ds, err := store.Import(data)
	if err != nil {
		return err
	}
	ds.Settings.OpenAIKey = a.Settings().OpenAIKey
	return a.takePlace(ds)
}

// OpenJSONAt is OpenJSON for a caller that has read the household at the change cursor base. It returns
// store.ErrStaleCommit, and opens nothing, when anything was written since, and otherwise the cursor
// right after the load.
func (a *App) OpenJSONAt(data []byte, base uint64) (uint64, error) {
	ds, err := store.Import(data)
	if err != nil {
		return 0, err
	}
	ds.Settings.OpenAIKey = a.Settings().OpenAIKey
	return a.takePlaceAt(ds, base)
}

// takePlaceAt is takePlace gated on the store's change cursor still equalling base.
func (a *App) takePlaceAt(ds store.Dataset, base uint64) (uint64, error) {
	a.stashArtifactBytes(ds.Artifacts)
	after, err := a.store.LoadAt(ds, base)
	if err != nil {
		return 0, err
	}
	a.log.Info("imported dataset with blob migration", "accounts", len(ds.Accounts), "transactions", len(ds.Transactions), "artifacts", len(ds.Artifacts))
	return after, nil
}

func (a *App) takePlace(ds store.Dataset) error {
	// Move image bytes to the blob store before loading, so SQLite stores only
	// the lightweight record.
	a.stashArtifactBytes(ds.Artifacts)
	if err := a.store.Load(ds); err != nil {
		return err
	}
	a.log.Info("imported dataset with blob migration", "accounts", len(ds.Accounts), "transactions", len(ds.Transactions), "artifacts", len(ds.Artifacts))
	return nil
}

// DatasetBytesWithBlobs reports the combined storage footprint: the serialized
// dataset JSON (what goes to localStorage) plus the blob store usage (IndexedDB
// artifact bytes). The UI uses this for a storage meter. Returns 0 on errors
// (logged). When a blob store is wired in, the JSON will not contain artifact
// bytes (they moved to IndexedDB), so both values are summed.
func (a *App) DatasetBytesWithBlobs() int {
	ds, err := a.store.Snapshot()
	if err != nil {
		a.logErr("datasetBytesWithBlobs", err)
		return 0
	}
	ds.Settings.OpenAIKey = ""
	// Do NOT rehydrate artifact bytes here — we want the size of what actually
	// lands in localStorage (blob bytes live in IndexedDB, not localStorage).
	b, err := store.Export(ds)
	if err != nil {
		a.logErr("datasetBytesWithBlobs", err)
		return 0
	}
	total := len(b)
	total += int(a.BlobStoreUsage())
	return total
}

// ExportSQLite returns the household as a standalone SQLite database file.
//
// Every other export this app offers is CashFlux's own JSON. This one is a
// database anyone's tools can open — the sqlite3 CLI, a GUI browser, pandas —
// which is the point: it is the export for when the destination is not this
// app. It is also a complete backup; ImportSQLite reads it straight back.
//
// The bytes are built from a SCRATCH store loaded with a snapshot, never by
// serializing the live one. Two reasons, and the second is the one that
// decided it: a self-contained file needs artifact image bytes pulled back out
// of IndexedDB, and writing those into the live database would undo the whole
// point of keeping them out of it — the next autosave would then push every
// receipt back into localStorage.
//
// Device credentials are omitted, as in the JSON export. A SQLite file can be
// opened by other tools and may be copied or shared outside CashFlux.
func (a *App) ExportSQLite() ([]byte, error) {
	return a.ExportSQLiteWithResolver(nil)
}

// ExportSQLiteWithResolver makes a complete export, asking resolve for an
// unavailable attachment when a verified external copy may exist. The resolver
// must return the bytes for the same artifact; no live records are changed.
func (a *App) ExportSQLiteWithResolver(resolve func(domain.Artifact) ([]byte, error)) ([]byte, error) {
	ds, err := a.store.Snapshot()
	if err != nil {
		return nil, err
	}
	leaveOut(&ds)
	if err := a.rehydrateArtifactBytesWithResolver(ds.Artifacts, resolve); err != nil {
		return nil, err
	}
	delete(ds.KV, RecoveryMissingFilesKey)
	return serializeSQLiteDataset(ds)
}

// RecoveryMissingFilesKey identifies an incomplete recovery export on import.
const RecoveryMissingFilesKey = "cashflux:recovery:missing-files"

// RecoveryMissingFile records a file whose contents could not be included.
type RecoveryMissingFile struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// UnavailableArtifacts reports every stored attachment whose local file bytes
// cannot currently be read (for example after partial sync or cleared storage),
// without mutating the store. Callers use this to warn users before a backup is
// needed.
func (a *App) UnavailableArtifacts() []RecoveryMissingFile {
	ds, err := a.store.Snapshot()
	if err != nil {
		return nil
	}
	var missing []RecoveryMissingFile
	for i := range ds.Artifacts {
		if err := a.rehydrateArtifactBytes(ds.Artifacts[i : i+1]); err != nil {
			missing = append(missing, RecoveryMissingFile{
				ID:     ds.Artifacts[i].ID,
				Name:   ds.Artifacts[i].Name,
				Reason: err.Error(),
			})
		}
	}
	return missing
}

// RestoreArtifactBytes replaces the missing file bytes for an existing artifact
// record in place, preserving its ID and links without requiring deletion first.
func (a *App) RestoreArtifactBytes(artifactID string, raw []byte) error {
	if len(raw) == 0 {
		return fmt.Errorf("appstate: restored file is empty")
	}
	var art domain.Artifact
	found := false
	for _, candidate := range a.Artifacts() {
		if candidate.ID == artifactID {
			art = candidate
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("appstate: artifact %q not found", artifactID)
	}
	art.Bytes = append([]byte(nil), raw...)
	art.Size = len(raw)
	stored, err := a.StoreBlobForArtifact(art)
	if err != nil {
		return err
	}
	if err := a.PutArtifact(stored); err != nil {
		return err
	}
	a.RefreshBlobUsage()
	return nil
}

// ExportSQLiteRecovery saves the current workspace even if attachments are
// unavailable. Missing-file metadata remains in the database and a manifest is
// embedded in app state; callers must make the incomplete status clear.
func (a *App) ExportSQLiteRecovery() ([]byte, []RecoveryMissingFile, error) {
	ds, err := a.store.Snapshot()
	if err != nil {
		return nil, nil, err
	}
	leaveOut(&ds)
	var missing []RecoveryMissingFile
	for i := range ds.Artifacts {
		if err := a.rehydrateArtifactBytes(ds.Artifacts[i : i+1]); err != nil {
			missing = append(missing, RecoveryMissingFile{ID: ds.Artifacts[i].ID, Name: ds.Artifacts[i].Name, Reason: err.Error()})
			ds.Artifacts[i].Bytes = nil
		}
	}
	if len(missing) > 0 {
		manifest, err := json.Marshal(missing)
		if err != nil {
			return nil, nil, fmt.Errorf("encode recovery manifest: %w", err)
		}
		if ds.KV == nil {
			ds.KV = make(map[string]string)
		}
		ds.KV[RecoveryMissingFilesKey] = string(manifest)
	} else {
		delete(ds.KV, RecoveryMissingFilesKey)
	}
	data, err := serializeSQLiteDataset(ds)
	return data, missing, err
}

func serializeSQLiteDataset(ds store.Dataset) ([]byte, error) {
	scratch, err := store.NewMemory()
	if err != nil {
		return nil, fmt.Errorf("appstate: open export database: %w", err)
	}
	defer func() { _ = scratch.Close() }()
	if err := scratch.Load(ds); err != nil {
		return nil, fmt.Errorf("appstate: fill export database: %w", err)
	}
	return scratch.SerializeSQLite()
}

// ImportSQLite replaces all data with the contents of a SQLite database file.
//
// The file is validated and read in full before anything here is touched (see
// store.ImportSQLiteFile), so a wrong or damaged file leaves the household
// exactly as it was. Artifact bytes travel in the file and are moved into the
// blob store on the way in, the same as a JSON import.
func (a *App) ImportSQLite(data []byte) error {
	ds, err := store.ImportSQLiteFile(data)
	if err != nil {
		return err
	}
	if err := a.mayReplace(ds); err != nil {
		return err
	}
	if err := a.keepOwn(&ds); err != nil {
		return err
	}
	a.stashArtifactBytes(ds.Artifacts)
	if err := a.store.Load(ds); err != nil {
		return err
	}
	a.log.Info("imported sqlite database",
		"accounts", len(ds.Accounts), "transactions", len(ds.Transactions), "artifacts", len(ds.Artifacts))
	return nil
}
