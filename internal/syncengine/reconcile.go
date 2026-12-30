// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/datasetguard"
	"github.com/monstercameron/CashFlux/internal/store"
)

// RecordChange aliases store.RecordChange so kernel model tests can drive ReconcileBatches and
// MergeDatasets directly without importing internal/store.
type RecordChange = store.RecordChange

// MergePreference decides which side wins when both devices modified the exact
// same record offline during an explicit conflict merge.
type MergePreference string

const (
	PreferLocal  MergePreference = "local"
	PreferServer MergePreference = "server"
)

// ReconcileResult is the pure outcome of comparing pending local changes
// against newly pulled remote batches.
type ReconcileResult struct {
	// HasConflict is true when remote and local changes cannot be merged
	// automatically (either overlapping record keys or a full snapshot crossing
	// unpushed local edits).
	HasConflict bool
	// CollidingKeys lists the sorted (table, id) pairs touched by both sides.
	CollidingKeys []RecordKey
	// ApplySnapshotJSON is non-empty when remote changes include a full
	// snapshot replacement that can be fast-forwarded cleanly.
	ApplySnapshotJSON json.RawMessage
	// Choice says what went by the choices that made the whole copies of others, when each of them says so.
	Choice *Choice
	// ApplyRecords contains the ordered remote record transitions to replay
	// live in place (after ApplySnapshotJSON, if any).
	ApplyRecords []store.RecordChange
	// RewritePending updates or removes local pending records after an automatic
	// merge (such as combining alerts from both devices without a conflict).
	// A nil value removes the key from pending outbox entries; a non-nil change
	// replaces or appends it so the merged state propagates to the server.
	RewritePending map[RecordKey]*store.RecordChange
	// Units are what ApplyRecords count their amounts in.
	Units currency.Units
}

// isHistoryHousekeeping reports whether c is an audit_log deletion or value-pruning update from
// Kernel.TrimHistory. Housekeeping belongs to each device and never syncs, collides, or counts.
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

func filterNonHousekeeping(changes []store.RecordChange) []store.RecordChange {
	if len(changes) == 0 {
		return nil
	}
	out := make([]store.RecordChange, 0, len(changes))
	for _, c := range changes {
		if !isHistoryHousekeeping(c) {
			out = append(out, c)
		}
	}
	return out
}

// ReconcileBatches compares unpushed local changes against decrypted remote
// batches (already filtered to exclude this device's own acked change IDs).
// Non-overlapping record edits auto-merge cleanly; overlapping record edits or
// snapshot crossings produce a deterministic conflict.
func ReconcileBatches(localPending []store.RecordChange, localHasSnapshot bool, remote []ChangeBatch) ReconcileResult {
	if len(remote) == 0 {
		return ReconcileResult{}
	}
	localPending = filterNonHousekeeping(localPending)
	localDirty := len(localPending) > 0 || localHasSnapshot
	localKeys := make(map[RecordKey]struct{}, len(localPending))
	for _, c := range localPending {
		localKeys[RecordKey{Table: c.Table, ID: c.ID}] = struct{}{}
	}

	var res ReconcileResult
	collidingSet := make(map[RecordKey]struct{})
	lastSnapIdx := -1
	for i, batch := range remote {
		if batch.Kind == BatchKindSnapshot {
			lastSnapIdx = i
			if localDirty {
				res.HasConflict = true
			}
		}
	}

	if res.HasConflict {
		// Record any overlapping record keys for conflict diagnostics too.
		for _, batch := range remote {
			for _, c := range filterNonHousekeeping(batch.Changes) {
				k := RecordKey{Table: c.Table, ID: c.ID}
				if _, ok := localKeys[k]; ok {
					collidingSet[k] = struct{}{}
				}
			}
		}
		res.CollidingKeys = sortedRecordKeys(collidingSet)
		return res
	}

	// If local has a pending full snapshot and any remote change arrived,
	// branch into a conflict so neither side's edits are silently lost.
	if localHasSnapshot {
		res.HasConflict = true
		return res
	}

	// Fast-forward from the latest remote snapshot if one exists (local is clean).
	startIdx := 0
	if lastSnapIdx >= 0 {
		res.ApplySnapshotJSON, res.Choice = remote[lastSnapIdx].SnapshotJSON, choiceIn(remote)
		startIdx = lastSnapIdx + 1
	}

	var toApply []store.RecordChange
	for i := startIdx; i < len(remote); i++ {
		batch := remote[i]
		for _, c := range filterNonHousekeeping(store.CoalesceChanges(batch.Changes)) {
			k := RecordKey{Table: c.Table, ID: c.ID}
			if _, ok := localKeys[k]; ok {
				collidingSet[k] = struct{}{}
			}
			toApply = append(toApply, c)
		}
	}

	for _, k := range lostAccounts(localPending, toApply) {
		collidingSet[k] = struct{}{}
	}

	if baseCurrencyConflict(localPending, toApply) {
		collidingSet[RecordKey{Table: "settings", ID: "app"}] = struct{}{}
		res.HasConflict = true
		res.CollidingKeys = sortedRecordKeys(collidingSet)
		return res
	}

	var gaveWay map[RecordKey]*store.RecordChange
	toApply, gaveWay = settleWorkedOut(localPending, toApply, collidingSet)
	res.RewritePending = gaveWay

	if len(collidingSet) > 0 {
		apply, rewrite, remaining, handled, err := reconcileIdenticalAndAutoMergeable(localPending, toApply, collidingSet)
		if handled && err == nil && len(remaining) == 0 {
			var uErr error
			if res.Units, uErr = unitsOf(remote[startIdx:]); uErr != nil {
				res.HasConflict = true
				return res
			}
			res.ApplyRecords = apply
			maps.Copy(gaveWay, rewrite)
			return res
		}
		if handled && err == nil && len(remaining) > 0 {
			res.HasConflict = true
			res.CollidingKeys = remaining
			return res
		}
		res.HasConflict = true
		res.CollidingKeys = sortedRecordKeys(collidingSet)
		return res
	}
	var err error
	if res.Units, err = unitsOf(remote[startIdx:]); err != nil {
		res.HasConflict = true // others count a currency in two ways, and a person has to choose
		return res
	}
	res.ApplyRecords = toApply
	return res
}

// logEntry is a change of the log, and whether this device sent it.
type logEntry struct {
	batch ChangeBatch
	own   bool
}

// crossed looks for changes that this device sent without knowing of a change that others had sent
// before. The log alone would let the later one win without a word, so a person decides, as if the
// change of the others had come before this device sent its own. Changes of others that come after
// those of this device are only applied.
func crossed(log []logEntry) (keys []RecordKey, conflict bool) {
	var others []store.RecordChange
	theirs, found := map[RecordKey]struct{}{}, map[RecordKey]struct{}{}
	snapshot, any := false, false
	for _, entry := range log {
		changes := filterNonHousekeeping(store.CoalesceChanges(entry.batch.Changes))
		if !entry.own {
			if entry.batch.Kind == BatchKindSnapshot {
				any, snapshot = true, true
			} else if len(changes) > 0 {
				any = true
			}
			for _, c := range changes {
				theirs[RecordKey{Table: c.Table, ID: c.ID}] = struct{}{}
			}
			others = append(others, changes...)
			continue
		}
		conflict = conflict || snapshot || any && entry.batch.Kind == BatchKindSnapshot
		for _, c := range changes {
			key := RecordKey{Table: c.Table, ID: c.ID}
			if _, both := theirs[key]; both {
				found[key] = struct{}{}
			}
		}
		for _, key := range lostAccounts(changes, others) {
			found[key] = struct{}{}
		}
		if baseCurrencyConflict(changes, others) {
			found[RecordKey{Table: "settings", ID: "app"}] = struct{}{}
		}
	}
	return sortedRecordKeys(found), conflict || len(found) > 0
}

func sortedRecordKeys(set map[RecordKey]struct{}) []RecordKey {
	if len(set) == 0 {
		return nil
	}
	out := make([]RecordKey, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Table != out[j].Table {
			return out[i].Table < out[j].Table
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// CheckDestructiveGuard runs the client-side destructive-write guard on
// decrypted plaintext snapshots. Running this on the client closes the gap
// where server-side inspection cannot read SEC6 ciphertext envelopes.
func CheckDestructiveGuard(prevJSON, nextJSON []byte, force bool) error {
	if force || len(bytes.TrimSpace(prevJSON)) == 0 || len(bytes.TrimSpace(nextJSON)) == 0 {
		return nil
	}
	prevCounts, okPrev := datasetguard.Inspect(prevJSON)
	nextCounts, okNext := datasetguard.Inspect(nextJSON)
	if !okPrev || !okNext {
		return nil
	}
	verdict := datasetguard.Check(prevCounts, nextCounts, datasetguard.DefaultPolicy)
	if verdict.Destructive {
		return fmt.Errorf("syncengine: %s", verdict.Reason)
	}
	return nil
}

// MergeSummary describes the outcome of a user-confirmed conflict merge.
type MergeSummary struct {
	LocalApplied  int
	ServerKept    int
	Collisions    int
	Preference    MergePreference
	MergedRecords int
	KeptCommands  int
	Dropped       []auditlog.Entry
	PaidTwice     []PaidTwice
}

func loadJSONIntoStore(db *store.SQLiteStore, raw []byte) error {
	ds, err := store.Import(raw)
	if err != nil {
		return err
	}
	return db.Load(ds)
}

func exportJSONFromStore(db *store.SQLiteStore) ([]byte, error) {
	ds, err := db.Snapshot()
	if err != nil {
		return nil, err
	}
	return store.Export(ds)
}

// MergeDatasets constructs a referentially intact merged dataset from localJSON
// and serverJSON using an in-memory SQLite store.
//
// When localPending record transitions are available, the merge loads serverJSON
// and replays all non-conflicting local transitions on top, resolving colliding
// keys according to prefer. Transfers and accounts are never taken in parts (see keepWhole), and lists
// of things that people decided one by one keep what both sides added (see keepLists). When localPending is empty (e.g., two full snapshots
// diverged across a truncated log), it merges entity collections cleanly by ID.
func MergeDatasets(localJSON, serverJSON []byte, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference) ([]byte, MergeSummary, error) {
	merged, summary, _, err := mergeDatasetsWithChangesAt(localJSON, serverJSON, localPending, colliding, prefer, time.Time{})
	return merged, summary, err
}

func mergeDatasetsWithChanges(localJSON, serverJSON []byte, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference) ([]byte, MergeSummary, []store.RecordChange, error) {
	return mergeDatasetsWithChangesAt(localJSON, serverJSON, localPending, colliding, prefer, time.Time{})
}

func mergeDatasetsWithChangesAt(localJSON, serverJSON []byte, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference, refTime time.Time) ([]byte, MergeSummary, []store.RecordChange, error) {
	if prefer != PreferLocal && prefer != PreferServer {
		prefer = PreferLocal
	}
	summary := MergeSummary{Preference: prefer, Collisions: len(colliding)}

	if len(localPending) > 0 {
		collidingSet := make(map[RecordKey]struct{}, len(colliding))
		for _, k := range colliding {
			collidingSet[k] = struct{}{}
		}
		serverDS, err := store.Import(serverJSON)
		if err != nil {
			return nil, summary, nil, fmt.Errorf("syncengine: import server dataset for merge: %w", err)
		}
		db, err := store.NewMemory()
		if err != nil {
			return nil, summary, nil, fmt.Errorf("syncengine: open merge store: %w", err)
		}
		defer db.Close()
		if err := db.Load(serverDS); err != nil {
			return nil, summary, nil, fmt.Errorf("syncengine: load server dataset for merge: %w", err)
		}
		beforeCur, err := db.ChangeCursor()
		if err != nil {
			return nil, summary, nil, fmt.Errorf("syncengine: read merge cursor: %w", err)
		}
		var toReplay []store.RecordChange
		for _, c := range flatten(localPending) {
			k := RecordKey{Table: c.Table, ID: c.ID}
			if _, isCollision := collidingSet[k]; isCollision {
				if prefer == PreferServer {
					summary.ServerKept++
					continue
				}
			}
			toReplay = append(toReplay, c)
			summary.LocalApplied++
		}
		localDS, err := store.Import(localJSON)
		if err != nil {
			return nil, summary, nil, fmt.Errorf("syncengine: import local dataset for merge: %w", err)
		}
		units, err := store.JoinUnits(serverDS, localDS)
		if err != nil {
			return nil, summary, nil, fmt.Errorf("syncengine: merge the copies: %w", err)
		}
		var plan wholePlan
		toReplay, plan, err = keepWhole(localDS, serverDS, localPending, toReplay, colliding, prefer, refTime)
		if err != nil {
			return nil, summary, nil, err
		}
		if err := db.ReplayFrom(toReplay, units); err != nil {
			return nil, summary, nil, fmt.Errorf("syncengine: replay local changes onto server: %w", err)
		}
		mergedDS, err := db.Snapshot()
		if err != nil {
			return nil, summary, nil, fmt.Errorf("syncengine: read merged dataset: %w", err)
		}
		prePostprocess := mergedDS
		prePostprocess.KV = copyStringMap(mergedDS.KV)
		prePostprocess.SettingsKV = copyStringMap(mergedDS.SettingsKV)

		plan.work.note(&mergedDS)
		mergedDS.Settings.TwoDecimals = units
		baseSettings := settingsBefore(localPending)
		addRates(&mergedDS.Settings, serverDS.Settings, baseSettings)
		if baseSettings != nil {
			addRates(&mergedDS.Settings, localDS.Settings, baseSettings)
		}
		if err := keepLists(&mergedDS, localPending, plan.adjLocal, plan.adjServer, plan.adjustedLists, plan.takenBack, prefer); err != nil {
			return nil, summary, nil, err
		}
		if err := keepAlerts(&mergedDS, localPending, localDS.KV, serverDS.KV); err != nil {
			return nil, summary, nil, err
		}
		talks, err := keepTalks(&mergedDS, localPending, localDS, serverDS, prefer)
		if err != nil {
			return nil, summary, nil, err
		}
		extraRepairs, twice, err := repairPostMerge(&mergedDS, localDS, serverDS, localPending, refTime)
		if err != nil {
			return nil, summary, nil, err
		}
		extraRepairs = append(extraRepairs, talks...)
		resolvedChanges, err := collectResolvedChanges(db, beforeCur, prePostprocess, mergedDS, units, extraRepairs...)
		if err != nil {
			return nil, summary, nil, err
		}
		merged, err := store.Export(mergedDS)
		if err != nil {
			return nil, summary, nil, fmt.Errorf("syncengine: export merged dataset: %w", err)
		}
		summary.MergedRecords = len(toReplay)
		summary.KeptCommands = plan.kept
		summary.Dropped, summary.PaidTwice = plan.dropped, twice
		return merged, summary, resolvedChanges, nil
	}

	// Snapshot-vs-snapshot fallback: merge typed Dataset collections by ID and
	// validate round-trip through SQLiteStore.
	localDS, err := store.Import(localJSON)
	if err != nil {
		return nil, summary, nil, fmt.Errorf("syncengine: import local dataset: %w", err)
	}
	serverDS, err := store.Import(serverJSON)
	if err != nil {
		return nil, summary, nil, fmt.Errorf("syncengine: import server dataset: %w", err)
	}
	units, err := store.JoinUnits(serverDS, localDS)
	if err != nil {
		return nil, summary, nil, fmt.Errorf("syncengine: merge the copies: %w", err)
	}
	base, overlay := serverDS, localDS
	if prefer == PreferServer {
		base, overlay = localDS, serverDS
	}
	mergedDS := mergeTypedDatasetsFull(base, overlay)
	mergedDS.Settings.TwoDecimals = units
	addRates(&mergedDS.Settings, base.Settings, nil)
	if err := keepLists(&mergedDS, nil, localDS, serverDS, nil, nil, prefer); err != nil {
		return nil, summary, nil, err
	}
	if err := keepAlerts(&mergedDS, nil, localDS.KV, serverDS.KV); err != nil {
		return nil, summary, nil, err
	}
	if _, err := keepTalks(&mergedDS, nil, localDS, serverDS, prefer); err != nil {
		return nil, summary, nil, err
	}
	raw, err := store.Export(mergedDS)
	if err != nil {
		return nil, summary, nil, fmt.Errorf("syncengine: export merged snapshot: %w", err)
	}
	// Validate via SQLite round-trip so foreign/schema invariants hold, and apply
	// whole-batch overrides so diverged multi-record commands stay atomic here too.
	db, err := store.NewMemory()
	if err != nil {
		return nil, summary, nil, fmt.Errorf("syncengine: open validation store: %w", err)
	}
	defer db.Close()
	if err := loadJSONIntoStore(db, raw); err != nil {
		return nil, summary, nil, fmt.Errorf("syncengine: validate merged snapshot: %w", err)
	}
	overrides, snapPlan, err := keepWholeSnapshot(localDS, serverDS, prefer, refTime)
	if err != nil {
		return nil, summary, nil, err
	}
	summary.KeptCommands = snapPlan.kept
	summary.Dropped = snapPlan.dropped
	if len(overrides) > 0 || len(snapPlan.adjustedLists) > 0 {
		if len(overrides) > 0 {
			if err := db.ReplayFrom(overrides, units); err != nil {
				return nil, summary, nil, fmt.Errorf("syncengine: keep whole snapshot records: %w", err)
			}
		}
		mergedDS, err = db.Snapshot()
		if err != nil {
			return nil, summary, nil, fmt.Errorf("syncengine: read merged snapshot: %w", err)
		}
		snapPlan.work.note(&mergedDS)
		mergedDS.Settings.TwoDecimals = units
		addRates(&mergedDS.Settings, base.Settings, nil)
		if err := keepLists(&mergedDS, nil, snapPlan.adjLocal, snapPlan.adjServer, snapPlan.adjustedLists, nil, prefer); err != nil {
			return nil, summary, nil, err
		}
		if err := keepAlerts(&mergedDS, nil, localDS.KV, serverDS.KV); err != nil {
			return nil, summary, nil, err
		}
		if _, summary.PaidTwice, err = repairPostMerge(&mergedDS, localDS, serverDS, nil, refTime); err != nil {
			return nil, summary, nil, err
		}
		out, err := store.Export(mergedDS)
		if err != nil {
			return nil, summary, nil, fmt.Errorf("syncengine: export validated merge: %w", err)
		}
		return out, summary, nil, nil
	}
	mergedDS, err = db.Snapshot()
	if err != nil {
		return nil, summary, nil, fmt.Errorf("syncengine: read validated snapshot: %w", err)
	}
	if _, summary.PaidTwice, err = repairPostMerge(&mergedDS, localDS, serverDS, nil, refTime); err != nil {
		return nil, summary, nil, err
	}
	out, err := store.Export(mergedDS)
	if err != nil {
		return nil, summary, nil, fmt.Errorf("syncengine: export validated merge: %w", err)
	}
	return out, summary, nil, nil
}

func settingsBefore(localPending []store.RecordChange) *store.Settings {
	for _, c := range store.CoalesceChanges(localPending) {
		if c.Table != "settings" || c.ID != "app" || len(c.Before) == 0 {
			continue
		}
		var s store.Settings
		if json.Unmarshal(c.Before, &s) == nil {
			return &s
		}
	}
	return nil
}

func copyStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func collectResolvedChanges(
	db *store.SQLiteStore,
	beforeCur uint64,
	prePostprocess, mergedDS store.Dataset,
	units currency.Units,
	extraChanges ...store.RecordChange,
) ([]store.RecordChange, error) {
	postChanges, err := postprocessRecordChanges(prePostprocess, mergedDS)
	if err != nil {
		return nil, fmt.Errorf("syncengine: collect post-merge changes: %w", err)
	}
	postChanges = append(postChanges, extraChanges...)
	if len(postChanges) > 0 {
		if err := db.ReplayFrom(postChanges, units); err != nil {
			return nil, fmt.Errorf("syncengine: replay post-merge changes: %w", err)
		}
	}
	_, resolvedChanges, err := db.ChangesSince(beforeCur)
	if errors.Is(err, store.ErrCaptureExpired) {
		// Never return partial resolved changes; leave nil so a follow-up merge treats the
		// snapshot as unexplained rather than missing deletions.
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("syncengine: read merged changes: %w", err)
	}
	return store.CoalesceChanges(resolvedChanges), nil
}

func postprocessRecordChanges(before, after store.Dataset) ([]store.RecordChange, error) {
	var out []store.RecordChange
	diffMap := func(table string, bm, am map[string]string) error {
		seen := make(map[string]struct{}, len(bm)+len(am))
		for k := range bm {
			seen[k] = struct{}{}
		}
		for k := range am {
			seen[k] = struct{}{}
		}
		for k := range seen {
			bv, inB := bm[k]
			av, inA := am[k]
			if inB == inA && bv == av {
				continue
			}
			var bRaw, aRaw json.RawMessage
			var err error
			if inB {
				if bRaw, err = json.Marshal(bv); err != nil {
					return err
				}
			}
			if inA {
				if aRaw, err = json.Marshal(av); err != nil {
					return err
				}
			}
			out = append(out, store.RecordChange{Table: table, ID: k, Before: bRaw, After: aRaw})
		}
		return nil
	}
	if err := diffMap(valueTable, before.KV, after.KV); err != nil {
		return nil, err
	}
	if err := diffMap(settingValueTable, before.SettingsKV, after.SettingsKV); err != nil {
		return nil, err
	}
	bSet, err := json.Marshal(before.Settings)
	if err != nil {
		return nil, fmt.Errorf("marshal settings before postprocess: %w", err)
	}
	aSet, err := json.Marshal(after.Settings)
	if err != nil {
		return nil, fmt.Errorf("marshal settings after postprocess: %w", err)
	}
	if !bytes.Equal(bSet, aSet) {
		out = append(out, store.RecordChange{Table: "settings", ID: "app", Before: bSet, After: aSet})
	}
	beforeAudits := make(map[string]bool, len(before.AuditEntries))
	for _, e := range before.AuditEntries {
		beforeAudits[e.ID] = true
	}
	for _, e := range after.AuditEntries {
		if beforeAudits[e.ID] {
			continue
		}
		raw, err := json.Marshal(e)
		if err != nil {
			return nil, fmt.Errorf("marshal joined audit entry %s: %w", e.ID, err)
		}
		out = append(out, store.RecordChange{Table: auditLogTable, ID: e.ID, After: raw})
	}
	return out, nil
}
