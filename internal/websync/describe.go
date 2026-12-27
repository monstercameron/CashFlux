// SPDX-License-Identifier: MIT

package websync

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// conflictOrigin tells whether a record missing from one side of a conflict was added on the other
// side or genuinely deleted since the common ancestor.
type conflictOrigin struct {
	deletedLocal map[syncengine.RecordKey]bool
	addedLocal   map[syncengine.RecordKey]bool
}

func newConflictOrigin(pending []store.RecordChange, localEntries, serverEntries []auditlog.Entry) conflictOrigin {
	o := conflictOrigin{
		deletedLocal: map[syncengine.RecordKey]bool{},
		addedLocal:   map[syncengine.RecordKey]bool{},
	}
	for _, c := range store.CoalesceChanges(pending) {
		k := syncengine.RecordKey{Table: c.Table, ID: c.ID}
		if c.After == nil && c.Before != nil {
			o.deletedLocal[k] = true
		} else if c.Before == nil && c.After != nil {
			o.addedLocal[k] = true
		}
	}
	serverIDs := make(map[string]bool, len(serverEntries))
	for _, e := range serverEntries {
		serverIDs[e.ID] = true
	}
	for _, e := range localEntries {
		if serverIDs[e.ID] || e.Whole {
			continue
		}
		for _, c := range e.Changes {
			k := syncengine.RecordKey{Table: c.Table, ID: c.ID}
			if c.Removed() {
				o.deletedLocal[k] = true
			} else if c.Added() {
				o.addedLocal[k] = true
			}
		}
	}
	return o
}

func (o conflictOrigin) deletedHere(table, id string) bool {
	return o.deletedLocal[syncengine.RecordKey{Table: table, ID: id}]
}

func (o conflictOrigin) addedHere(table, id string) bool {
	return o.addedLocal[syncengine.RecordKey{Table: table, ID: id}]
}

func describeDroppedEntries(entries []auditlog.Entry, datasets ...store.Dataset) []settings.DroppedChange {
	if len(entries) == 0 {
		return nil
	}
	sorted := slices.Clone(entries)
	auditlog.Sort(sorted)
	out := make([]settings.DroppedChange, 0, len(sorted))
	for _, e := range sorted {
		dc := describeDroppedEntry(e, datasets...)
		if dc.Kind == "" && dc.Name == "" {
			continue
		}
		out = append(out, dc)
	}
	return out
}

func describeDroppedEntry(e auditlog.Entry, datasets ...store.Dataset) settings.DroppedChange {
	name := primaryEntryName(e, datasets...)
	nonKV := 0
	var kvKey string
	allKV := len(e.Changes) > 0
	for _, c := range e.Changes {
		if c.Table == "appkv" || c.Table == "settingskv" {
			if kvKey == "" {
				kvKey = c.ID
			}
			continue
		}
		allKV = false
		nonKV++
	}
	switch {
	case e.Command == "recurring.pay":
		return settings.DroppedChange{Kind: "paid", Name: cmp.Or(findRecurringName(e, datasets...), name)}
	case e.Command == "budgets.cover" || e.Command == "budgets.move":
		return settings.DroppedChange{Kind: "moved", Name: name}
	case strings.Contains(strings.ToLower(e.Command), "bulk") || nonKV > 3:
		return settings.DroppedChange{Kind: "bulk", Name: name, Count: max(nonKV, len(e.Changes))}
	case allKV && kvKey != "":
		return settings.DroppedChange{Kind: classifySavedKey(kvKey).record}
	default:
		kind := cmp.Or(e.Action, "updated")
		return settings.DroppedChange{Kind: kind, Name: name}
	}
}

func primaryEntryName(e auditlog.Entry, datasets ...store.Dataset) string {
	for _, c := range e.Changes {
		if c.Table == "recurring" {
			if n := lookupRecordName(c.Table, c.ID, datasets...); n != "" {
				return n
			}
		}
		if c.Name != "" {
			return c.Name
		}
		if n := lookupRecordName(c.Table, c.ID, datasets...); n != "" {
			return n
		}
	}
	if e.Summary != "" {
		return e.Summary
	}
	if e.EntityType != "" && e.EntityID != "" {
		if n := lookupRecordName(e.EntityType, e.EntityID, datasets...); n != "" {
			return n
		}
	}
	return e.EntityType
}

func findRecurringName(e auditlog.Entry, datasets ...store.Dataset) string {
	for _, c := range e.Changes {
		if c.Table == "recurring" {
			if n := lookupRecordName("recurring", c.ID, datasets...); n != "" {
				return n
			}
			if c.Name != "" {
				return c.Name
			}
		}
	}
	return ""
}

func lookupRecordName(table, id string, datasets ...store.Dataset) string {
	for _, ds := range datasets {
		if n := lookupRecordNameIn(table, id, ds); n != "" {
			return n
		}
	}
	return ""
}

func lookupRecordNameIn(table, id string, ds store.Dataset) string {
	switch table {
	case "recurring", "recurring item":
		for _, r := range ds.Recurring {
			if r.ID == id {
				return r.Label
			}
		}
	case "transactions", "transaction":
		for _, tx := range ds.Transactions {
			if tx.ID == id {
				return cmp.Or(tx.Payee, tx.Desc)
			}
		}
	case "budgets", "budget":
		for _, b := range ds.Budgets {
			if b.ID == id {
				if b.Name != "" {
					return b.Name
				}
				for _, cat := range ds.Categories {
					if cat.ID == b.CategoryID {
						return cat.Name
					}
				}
			}
		}
	case "accounts", "account":
		for _, a := range ds.Accounts {
			if a.ID == id {
				return a.Name
			}
		}
	case "goals", "goal":
		for _, g := range ds.Goals {
			if g.ID == id {
				return g.Name
			}
		}
	case "tasks", "task":
		for _, t := range ds.Tasks {
			if t.ID == id {
				return t.Title
			}
		}
	}
	return ""
}

// droppedBySnapshot identifies which commands from beforeRaw were dropped when afterRaw took
// effect on a device, falling back to replaced household-value kinds when no audit entry exists.
func droppedBySnapshot(beforeRaw, afterRaw []byte) []settings.DroppedChange {
	beforeDS, err := store.Import(beforeRaw)
	if err != nil {
		return nil
	}
	afterDS, err := store.Import(afterRaw)
	if err != nil {
		return nil
	}
	afterIDs := make(map[string]bool, len(afterDS.AuditEntries))
	for _, e := range afterDS.AuditEntries {
		afterIDs[e.ID] = true
	}
	var missing []auditlog.Entry
	for _, e := range beforeDS.AuditEntries {
		if afterIDs[e.ID] || e.Whole || len(e.Changes) == 0 || e.Command == "history.trim" || e.Command == "sync.join" {
			continue
		}
		missing = append(missing, e)
	}
	if len(missing) > 0 {
		return describeDroppedEntries(missing, beforeDS)
	}
	return replacedValueKindDrops(beforeDS, afterDS)
}

func replacedValueKindDrops(beforeDS, afterDS store.Dataset) []settings.DroppedChange {
	seen := map[string]bool{}
	var out []settings.DroppedChange
	checkMap := func(bm, am map[string]string) {
		for k, bv := range bm {
			if appstate.OfDevice(k) {
				continue
			}
			av := am[k]
			if k == prefs.StorageKey {
				bv = prefs.WithConnectionOf(bv, "{}")
				av = prefs.WithConnectionOf(av, "{}")
			}
			if bv == "" || bv == "{}" || bv == av {
				continue
			}
			vk := classifySavedKey(k)
			if !seen[vk.record] {
				seen[vk.record] = true
				out = append(out, settings.DroppedChange{Kind: vk.record})
			}
		}
	}
	checkMap(beforeDS.KV, afterDS.KV)
	checkMap(beforeDS.SettingsKV, afterDS.SettingsKV)
	slices.SortFunc(out, func(a, b settings.DroppedChange) int { return cmp.Compare(a.Kind, b.Kind) })
	return out
}

func combineDropsPreview(stored syncengine.StoredConflict, localDS, serverDS store.Dataset, now time.Time) []settings.DroppedChange {
	preview := syncengine.PreviewCombineDatasetsAt(localDS, serverDS, stored.PendingChanges, stored.CollidingKeys, syncengine.PreferLocal, now)
	if len(preview.Dropped) > 0 {
		return describeDroppedEntries(preview.Dropped, serverDS, localDS)
	}
	// Fallback when colliding household values changed without audit entries.
	if len(stored.CollidingKeys) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []settings.DroppedChange
	for _, k := range stored.CollidingKeys {
		if k.Table != "appkv" && k.Table != "settingskv" {
			continue
		}
		if appstate.OfDevice(k.ID) {
			continue
		}
		var lv, rv string
		if k.Table == "appkv" {
			lv, rv = localDS.KV[k.ID], serverDS.KV[k.ID]
		} else {
			lv, rv = localDS.SettingsKV[k.ID], serverDS.SettingsKV[k.ID]
		}
		if lv == rv {
			continue
		}
		vk := classifySavedKey(k.ID)
		if !seen[vk.record] {
			seen[vk.record] = true
			out = append(out, settings.DroppedChange{Kind: vk.record})
		}
	}
	slices.SortFunc(out, func(a, b settings.DroppedChange) int { return cmp.Compare(a.Kind, b.Kind) })
	return out
}

func settledSummaryCombine(summary syncengine.MergeSummary, localJSON, serverJSON []byte) *settings.SyncSettled {
	var dropped []settings.DroppedChange
	if len(summary.Dropped) > 0 {
		var localDS, serverDS store.Dataset
		if needsDatasetLookup(summary.Dropped) {
			serverDS, _ = store.Import(serverJSON)
			localDS, _ = store.Import(localJSON)
		}
		dropped = describeDroppedEntries(summary.Dropped, serverDS, localDS)
	}
	return &settings.SyncSettled{
		How:     settings.ResolveCombine,
		Kept:    max(summary.KeptCommands, summary.LocalApplied),
		Dropped: dropped,
	}
}

func needsDatasetLookup(entries []auditlog.Entry) bool {
	for _, e := range entries {
		if e.Command == "recurring.pay" || e.Summary == "" {
			return true
		}
	}
	return false
}

func settledSummaryWholeSide(how settings.Resolution, keptJSON, droppedJSON []byte) *settings.SyncSettled {
	keptDS, _ := store.Import(keptJSON)
	droppedDS, _ := store.Import(droppedJSON)
	keptIDs := make(map[string]bool, len(keptDS.AuditEntries))
	for _, e := range keptDS.AuditEntries {
		keptIDs[e.ID] = true
	}
	droppedIDs := make(map[string]bool, len(droppedDS.AuditEntries))
	for _, e := range droppedDS.AuditEntries {
		droppedIDs[e.ID] = true
	}
	keptCount := 0
	for _, e := range keptDS.AuditEntries {
		if !droppedIDs[e.ID] && !e.Whole && len(e.Changes) > 0 {
			keptCount++
		}
	}
	var lost []auditlog.Entry
	for _, e := range droppedDS.AuditEntries {
		if !keptIDs[e.ID] && !e.Whole && len(e.Changes) > 0 {
			lost = append(lost, e)
		}
	}
	return &settings.SyncSettled{
		How:     how,
		Kept:    keptCount,
		Dropped: describeDroppedEntries(lost, droppedDS),
	}
}
