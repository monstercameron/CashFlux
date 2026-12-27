// SPDX-License-Identifier: MIT

package syncengine

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Two devices change records, but some records only make sense together. The sides of a transfer have
// the same amount, a transaction needs its account, and commands such as budget moves, saved plans,
// allocations, loan payments with interest, and batch undos change several records in one commit to
// keep a sum or invariant intact. A merge that takes part of such a commit from one device and part
// from the other invents or drops money, so connected diverged commits are taken as a whole from one
// device. Purely descriptive budget edits (such as renaming a budget) are preserved alongside money
// moves when the other device did not change the same descriptive field.

const (
	accountTable     = "accounts"
	transactionTable = "transactions"
	budgetTable      = "budgets"
	auditLogTable    = "audit_log"
)

// budgetDescriptiveFields are budget fields that carry labels or notes only and cannot affect any
// money limit, boost, total, period boundary, or accounting invariant.
var budgetDescriptiveFields = map[string]bool{
	"name":               true,
	"notes":              true,
	"periodNotes":        true,
	"varName":            true,
	"targetSnoozedUntil": true,
}

// nonCoupledCommand reports commands whose records are independent convenience additions rather than
// an atomic sum or referential unit (for example, adding the starter category set on two devices).
func nonCoupledCommand(cmd string) bool {
	return cmd == "setup.addCategories" || cmd == "sync.join"
}

var knownRecordTables = sync.OnceValue(func() map[string]bool {
	names := store.RecordTables()
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
})

// wholePlan holds the whole-unit decisions computed from both datasets and diverged commands.
type wholePlan struct {
	choice        map[RecordKey]MergePreference
	budgetPatch   map[string]map[string]bool // budget ID -> descriptive fields to copy from the other side
	patchSource   map[string]MergePreference // which side provides budgetPatch[id]
	adjLocal      store.Dataset              // localDS with losing commands' saved-list changes rolled back
	adjServer     store.Dataset              // serverDS with losing commands' saved-list changes rolled back
	adjustedLists map[RecordKey]bool         // saved lists touched by at least one losing command
	kept          int                        // diverged commands kept by this plan
	dropped       []auditlog.Entry           // diverged commands dropped by this plan, newest first
}

// CombinePreview summarizes which commands Combine both will keep and drop before a person chooses.
type CombinePreview struct {
	Kept    int
	Dropped []auditlog.Entry
}

// PreviewCombine computes what MergeDatasets will keep and drop for the given conflict without
// modifying any store.
func PreviewCombine(localJSON, serverJSON []byte, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference) (CombinePreview, error) {
	localDS, err := store.Import(localJSON)
	if err != nil {
		return CombinePreview{}, fmt.Errorf("syncengine: import local dataset for preview: %w", err)
	}
	serverDS, err := store.Import(serverJSON)
	if err != nil {
		return CombinePreview{}, fmt.Errorf("syncengine: import server dataset for preview: %w", err)
	}
	return PreviewCombineDatasets(localDS, serverDS, localPending, colliding, prefer), nil
}

// PreviewCombineDatasets computes what MergeDatasets will keep and drop from already-decoded
// local and server datasets without re-decoding their JSON snapshots.
func PreviewCombineDatasets(localDS, serverDS store.Dataset, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference) CombinePreview {
	return PreviewCombineDatasetsAt(localDS, serverDS, localPending, colliding, prefer, time.Time{})
}

// PreviewCombineDatasetsAt computes what MergeDatasets will keep and drop using refTime as the
// reference clock when checking whether missing audit entries were cleared by age.
func PreviewCombineDatasetsAt(localDS, serverDS store.Dataset, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference, refTime time.Time) CombinePreview {
	if prefer != PreferLocal && prefer != PreferServer {
		prefer = PreferLocal
	}
	plan := buildWholePlan(localDS, serverDS, localPending, colliding, prefer, refTime)
	return CombinePreview{Kept: plan.kept, Dropped: plan.dropped}
}

func buildWholePlan(localDS, serverDS store.Dataset, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference, refTime time.Time) wholePlan {
	localSide, serverSide := sideOf(localDS), sideOf(serverDS)
	localEntries, serverEntries := pendingAuditPartition(localDS.AuditEntries, serverDS.AuditEntries, localPending)
	localInfo := analyzeDiverged(localEntries, serverDS.AuditEntries)
	serverInfo := analyzeDiverged(serverEntries, localDS.AuditEntries)
	localTrans := reconstructSideListTransitions(localInfo.coupled, localDS)
	serverTrans := reconstructSideListTransitions(serverInfo.coupled, serverDS)

	serverIDs := make(map[string]bool, len(serverDS.AuditEntries))
	for _, e := range serverDS.AuditEntries {
		serverIDs[e.ID] = true
	}
	if len(localPending) > 0 && len(serverInfo.coupled) > 0 {
		allLocalTrans := priorLocalListTransitions(localDS, serverTrans)
		filteredServer := excludeAlreadyOnLocal(serverInfo.coupled, localDS.AuditEntries, localEntries, serverIDs, allLocalTrans, serverTrans)
		if len(filteredServer) != len(serverInfo.coupled) {
			rebuildCoupledEntries(&serverInfo, filteredServer)
		}
	}

	identicalPairs, localIdenticalOnlyKeys, serverIdenticalOnlyKeys := filterIdenticalCommands(&localInfo, &serverInfo, localTrans, serverTrans)
	forced := forcedAccountAndTransfers(localSide, serverSide, localPending, localIdenticalOnlyKeys, prefer)

	// Commands another device's choice dropped while this device was offline still live in local's
	// records; couple them so they either return whole or go whole.
	stale := droppedElsewhere(localDS.AuditEntries, localEntries, serverDS.AuditEntries, serverInfo.coupled, len(localPending) > 0, localDS, serverDS, refTime)
	uf := buildConflictGraph(localSide, serverSide, localInfo.coupled, serverInfo.coupled, stale)
	choice := resolveComponentChoices(uf, forced, localInfo, serverInfo, serverSide, localPending, colliding, localIdenticalOnlyKeys, serverIdenticalOnlyKeys, prefer)
	keepUsedAccounts(choice, forced, localSide, serverSide, localDS, serverDS, localPending, prefer)
	dropForcedAccountDeletions(choice, forced, localInfo, serverInfo)
	resolveIdenticalPairs(choice, identicalPairs, localIdenticalOnlyKeys, serverIdenticalOnlyKeys, localDS, serverDS, prefer)
	resolveSavedListItemConflicts(choice, localDS, serverDS, localPending, localInfo, serverInfo, localTrans, serverTrans, prefer)

	adjLocal, adjServer, adjustedLists := rollbackLosingCommandLists(localDS, serverDS, localInfo.coupled, serverInfo.coupled, choice, localTrans, serverTrans)
	reapplyWinningStaleLists(stale, localDS, choice, &adjServer, &adjustedLists)
	plan := wholePlan{
		choice:        choice,
		budgetPatch:   map[string]map[string]bool{},
		patchSource:   map[string]MergePreference{},
		adjLocal:      adjLocal,
		adjServer:     adjServer,
		adjustedLists: adjustedLists,
	}
	applyDescriptivePlan(&plan, localSide, serverSide, localInfo, serverInfo, prefer)
	summarizeWholePlan(&plan, localDS, localInfo, serverInfo, stale, identicalPairs, localTrans, serverTrans)
	return plan
}

func priorLocalListTransitions(localDS store.Dataset, serverTrans map[string]map[RecordKey][2]string) map[string]map[RecordKey][2]string {
	if len(serverTrans) == 0 {
		return nil
	}
	var listEntries []auditlog.Entry
	for _, e := range localDS.AuditEntries {
		if entryTouchesSavedList(e) {
			listEntries = append(listEntries, e)
		}
	}
	return reconstructSideListTransitions(listEntries, localDS)
}

func buildConflictGraph(localSide, serverSide side, entryGroups ...[]auditlog.Entry) *disjointSet {
	uf := newDisjointSet()
	known := knownRecordTables()
	for _, entries := range entryGroups {
		for _, e := range entries {
			root := RecordKey{Table: auditLogTable, ID: e.ID}
			uf.add(root)
			for _, c := range e.Changes {
				if known[c.Table] && !isSavedListKey(c.Table, c.ID) {
					uf.union(root, RecordKey{Table: c.Table, ID: c.ID})
				}
			}
		}
	}
	for _, s := range []side{localSide, serverSide} {
		for _, ids := range s.groups {
			if len(ids) < 2 {
				continue
			}
			first := RecordKey{Table: transactionTable, ID: ids[0]}
			for _, other := range ids[1:] {
				uf.union(first, RecordKey{Table: transactionTable, ID: other})
			}
		}
	}
	return uf
}

func resolveComponentChoices(
	uf *disjointSet,
	forced map[RecordKey]MergePreference,
	localInfo, serverInfo divergedInfo,
	serverSide side,
	localPending []store.RecordChange,
	colliding []RecordKey,
	localIdenticalOnlyKeys, serverIdenticalOnlyKeys map[RecordKey]bool,
	prefer MergePreference,
) map[RecordKey]MergePreference {
	pendingByKey := make(map[RecordKey]store.RecordChange, len(localPending))
	for _, c := range flatten(localPending) {
		pendingByKey[RecordKey{Table: c.Table, ID: c.ID}] = c
	}
	collidingSet := make(map[RecordKey]bool, len(colliding))
	for _, k := range colliding {
		collidingSet[k] = true
	}
	components := map[RecordKey][]RecordKey{}
	for k := range uf.parent {
		root := uf.find(k)
		components[root] = append(components[root], k)
	}
	choice := maps.Clone(forced)
	for _, root := range sortedKeys(components) {
		keys := components[root]
		localTouches, serverTouches := false, false
		for _, k := range keys {
			if localInfo.coupledKeys[k] {
				localTouches = true
			} else if c, ok := pendingByKey[k]; ok && !localIdenticalOnlyKeys[k] && !(k.Table == budgetTable && localInfo.budgetDescOnly[k.ID]) {
				localTouches = true
				if k.Table == transactionTable {
					if t, there := serverSide.transactions[k.ID]; there == (c.Before == nil) || there && !sameRecord(c.Before, t) {
						serverTouches = true
					}
				}
			}
			if serverInfo.coupledKeys[k] {
				serverTouches = true
			} else if collidingSet[k] && !serverIdenticalOnlyKeys[k] && !(k.Table == budgetTable && serverInfo.budgetDescOnly[k.ID]) {
				serverTouches = true
			}
		}
		var winner MergePreference
		switch {
		case localTouches && serverTouches:
			winner = prefer
		case localTouches:
			winner = PreferLocal
		case serverTouches:
			winner = PreferServer
		default:
			continue
		}
		for _, k := range keys {
			if _, isForced := forced[k]; !isForced {
				choice[k] = winner
			}
		}
	}
	return choice
}

func resolveIdenticalPairs(
	choice map[RecordKey]MergePreference,
	identicalPairs []identicalPair,
	localIdenticalOnlyKeys, serverIdenticalOnlyKeys map[RecordKey]bool,
	localDS, serverDS store.Dataset,
	prefer MergePreference,
) {
	// Keep the earlier of two identical commands so later follow-up edits on either device stay
	// chronologically after it and remain undoable. When both devices also undid the command, keep
	// the undo from the same side so its Undoes target stays valid.
	for _, pair := range identicalPairs {
		le, se := pair.local, pair.server
		keepSide := prefer
		switch {
		case le.At.Before(se.At):
			keepSide = PreferLocal
		case se.At.Before(le.At):
			keepSide = PreferServer
		case le.ID < se.ID:
			keepSide = PreferLocal
		case se.ID < le.ID:
			keepSide = PreferServer
		}
		choice[RecordKey{Table: auditLogTable, ID: le.ID}] = keepSide
		choice[RecordKey{Table: auditLogTable, ID: se.ID}] = keepSide
		if pair.undo != nil {
			choice[RecordKey{Table: auditLogTable, ID: pair.undo[0].ID}] = keepSide
			choice[RecordKey{Table: auditLogTable, ID: pair.undo[1].ID}] = keepSide
		}
	}
	for k := range localIdenticalOnlyKeys {
		if _, decided := choice[k]; !decided && serverIdenticalOnlyKeys[k] {
			if (k.Table == valueTable || k.Table == settingValueTable) && datasetValue(localDS, k.Table, k.ID) != datasetValue(serverDS, k.Table, k.ID) {
				choice[k] = prefer
			} else {
				choice[k] = PreferServer
			}
		}
	}
}

func rollbackLosingCommandLists(
	localDS, serverDS store.Dataset,
	localCoupled, serverCoupled []auditlog.Entry,
	choice map[RecordKey]MergePreference,
	localTrans, serverTrans map[string]map[RecordKey][2]string,
) (store.Dataset, store.Dataset, map[RecordKey]bool) {
	var losingLocal, losingServer []auditlog.Entry
	for _, e := range localCoupled {
		if choice[RecordKey{Table: auditLogTable, ID: e.ID}] == PreferServer {
			losingLocal = append(losingLocal, e)
		}
	}
	for _, e := range serverCoupled {
		if choice[RecordKey{Table: auditLogTable, ID: e.ID}] == PreferLocal {
			losingServer = append(losingServer, e)
		}
	}
	return adjustListsForLosingCommands(localDS, serverDS, losingLocal, losingServer, localTrans, serverTrans)
}

func summarizeWholePlan(
	plan *wholePlan,
	localDS store.Dataset,
	localInfo, serverInfo divergedInfo,
	stale []auditlog.Entry,
	identicalPairs []identicalPair,
	localTrans, serverTrans map[string]map[RecordKey][2]string,
) {
	kept := 0
	for _, p := range identicalPairs {
		kept++
		if p.undo != nil {
			kept++
		}
	}
	undoneLocal, undoneServer, localWinIdx, serverWinIdx := liveWinningIndexes(
		plan.choice, localInfo.coupled, serverInfo.coupled, stale, identicalPairs, localTrans, serverTrans,
	)

	var dropped []auditlog.Entry
	classify := func(entries []auditlog.Entry, losing MergePreference, undone map[string]bool, ownTrans map[string]map[RecordKey][2]string, otherWinIdx commandIndex) {
		for _, e := range entries {
			if plan.choice[RecordKey{Table: auditLogTable, ID: e.ID}] == losing {
				if undone[e.ID] && otherWinIdx.hasMatch(e, ownTrans[e.ID]) {
					continue
				}
				dropped = append(dropped, e)
			} else {
				kept++
			}
		}
	}
	classify(localInfo.coupled, PreferServer, undoneLocal, localTrans, serverWinIdx)
	classify(localInfo.descriptive, PreferServer, nil, nil, commandIndex{})
	classify(serverInfo.coupled, PreferLocal, undoneServer, serverTrans, localWinIdx)
	classify(serverInfo.descriptive, PreferLocal, nil, nil, commandIndex{})
	// Stale entries on local (already dropped on the server by another device's choice) are lost
	// unless keepWhole explicitly brings them back with PreferLocal or an identical live server
	// command replaces an already-undone stale entry.
	var staleTrans map[string]map[RecordKey][2]string
	for _, e := range stale {
		if plan.choice[RecordKey{Table: auditLogTable, ID: e.ID}] != PreferLocal {
			if undoneLocal[e.ID] {
				if staleTrans == nil && entryTouchesSavedList(e) {
					staleTrans = reconstructSideListTransitions(stale, localDS)
				}
				if serverWinIdx.hasMatch(e, staleTrans[e.ID]) {
					continue
				}
			}
			dropped = append(dropped, e)
		}
	}
	auditlog.Sort(dropped)
	plan.kept = kept
	plan.dropped = dropped
}

func liveWinningIndexes(
	choice map[RecordKey]MergePreference,
	localCoupled, serverCoupled, stale []auditlog.Entry,
	identicalPairs []identicalPair,
	localTrans, serverTrans map[string]map[RecordKey][2]string,
) (undoneLocal, undoneServer map[string]bool, localWinIdx, serverWinIdx commandIndex) {
	allLocalDiverged := localCoupled
	if len(stale) > 0 {
		allLocalDiverged = append(slices.Clone(localCoupled), stale...)
	}
	undoneLocal, _ = undoneEntryMap(allLocalDiverged)
	undoneServer, _ = undoneEntryMap(serverCoupled)
	var liveLocalWinners, liveServerWinners []auditlog.Entry
	for _, p := range identicalPairs {
		if p.undo == nil {
			liveLocalWinners = append(liveLocalWinners, p.local)
			liveServerWinners = append(liveServerWinners, p.server)
		}
	}
	for _, e := range localCoupled {
		if choice[RecordKey{Table: auditLogTable, ID: e.ID}] != PreferServer && !undoneLocal[e.ID] {
			liveLocalWinners = append(liveLocalWinners, e)
		}
	}
	for _, e := range stale {
		if choice[RecordKey{Table: auditLogTable, ID: e.ID}] == PreferLocal && !undoneLocal[e.ID] {
			liveLocalWinners = append(liveLocalWinners, e)
		}
	}
	for _, e := range serverCoupled {
		if choice[RecordKey{Table: auditLogTable, ID: e.ID}] != PreferLocal && !undoneServer[e.ID] {
			liveServerWinners = append(liveServerWinners, e)
		}
	}
	return undoneLocal, undoneServer, newCommandIndex(liveLocalWinners, localTrans), newCommandIndex(liveServerWinners, serverTrans)
}

// applyDescriptivePlan preserves purely descriptive budget edits (such as renames or notes) when
// they do not collide with the winning side's edits to the same fields, and drops audit entries of
// losing descriptive edits.
func applyDescriptivePlan(plan *wholePlan, localSide, serverSide side, localInfo, serverInfo divergedInfo, prefer MergePreference) {
	descBudgetIDs := map[string]bool{}
	for k := range localInfo.descKeys {
		if k.Table == budgetTable {
			descBudgetIDs[k.ID] = true
		}
	}
	for k := range serverInfo.descKeys {
		if k.Table == budgetTable {
			descBudgetIDs[k.ID] = true
		}
	}
	for _, id := range slices.Sorted(maps.Keys(descBudgetIDs)) {
		key := RecordKey{Table: budgetTable, ID: id}
		winner, decided := plan.choice[key]
		if !decided {
			winner = prefer
			plan.choice[key] = winner
		}
		_, inLocal := localSide.budgets[id]
		_, inServer := serverSide.budgets[id]
		if !inLocal || !inServer {
			continue
		}
		other := PreferServer
		otherFields, winnerFields := serverInfo.budgetFields[id], localInfo.budgetFields[id]
		if winner == PreferServer {
			other = PreferLocal
			otherFields, winnerFields = localInfo.budgetFields[id], serverInfo.budgetFields[id]
		}
		for field := range otherFields {
			if !budgetDescriptiveFields[field] || winnerFields[field] {
				continue
			}
			if plan.budgetPatch[id] == nil {
				plan.budgetPatch[id] = map[string]bool{}
			}
			plan.budgetPatch[id][field] = true
			plan.patchSource[id] = other
		}
	}
	resolveDescriptiveAudit(plan, localInfo.descriptive, PreferLocal, serverInfo.budgetFields, serverSide.budgets, prefer)
	resolveDescriptiveAudit(plan, serverInfo.descriptive, PreferServer, localInfo.budgetFields, localSide.budgets, prefer)
}

func resolveDescriptiveAudit(
	plan *wholePlan,
	entries []auditlog.Entry,
	sidePref MergePreference,
	otherFieldsByBudget map[string]map[string]bool,
	otherBudgets map[string]domain.Budget,
	prefer MergePreference,
) {
	for _, e := range entries {
		key := RecordKey{Table: auditLogTable, ID: e.ID}
		kept := false
		for _, c := range e.Changes {
			bKey := RecordKey{Table: budgetTable, ID: c.ID}
			winner, decided := plan.choice[bKey]
			if !decided {
				winner = prefer
			}
			if winner == sidePref {
				kept = true
				break
			}
			if _, exists := otherBudgets[c.ID]; !exists {
				continue
			}
			for _, f := range c.Fields {
				if !otherFieldsByBudget[c.ID][f.Key] {
					kept = true
					break
				}
			}
		}
		if kept {
			plan.choice[key] = sidePref
		} else if sidePref == PreferLocal {
			plan.choice[key] = PreferServer
		} else {
			plan.choice[key] = PreferLocal
		}
	}
}

// keepWhole returns the changes to replay on the server's records so that transfers, accounts, and
// multi-record commands stay whole, along with the wholePlan (including list adjustments for losing
// commands). pending are the local changes the merge would replay.
func keepWhole(localDS, serverDS store.Dataset, localPending, toReplay []store.RecordChange, colliding []RecordKey, prefer MergePreference, refTime time.Time) ([]store.RecordChange, wholePlan, error) {
	plan := buildWholePlan(localDS, serverDS, localPending, colliding, prefer, refTime)
	localReader := &recordReader{ds: localDS}
	defer localReader.close()
	serverReader := &recordReader{ds: serverDS}
	defer serverReader.close()

	out := slices.DeleteFunc(slices.Clone(toReplay), func(c store.RecordChange) bool {
		_, decided := plan.choice[RecordKey{Table: c.Table, ID: c.ID}]
		return decided
	})

	for _, k := range sortedKeys(plan.choice) {
		winner := plan.choice[k]
		patch := plan.budgetPatch[k.ID]
		if k.Table != budgetTable {
			patch = nil
		}
		if winner == PreferServer && len(patch) == 0 {
			continue
		}
		src := localReader
		if winner == PreferServer {
			src = serverReader
		}
		raw, err := src.get(k)
		if err != nil {
			return nil, plan, err
		}
		if len(patch) > 0 && raw != nil {
			raw, err = patchBudgetJSON(raw, localDS, serverDS, k.ID, plan.patchSource[k.ID], patch)
			if err != nil {
				return nil, plan, err
			}
		}
		out = append(out, store.RecordChange{Table: k.Table, ID: k.ID, After: raw})
	}
	return out, plan, nil
}

// keepWholeSnapshot returns the exact record overrides to apply onto a snapshot-vs-snapshot merged
// SQLiteStore so that coupled diverged commands and descriptive budget edits follow the same rules as
// incremental conflict merges.
func keepWholeSnapshot(localDS, serverDS store.Dataset, prefer MergePreference, refTime time.Time) ([]store.RecordChange, wholePlan, error) {
	plan := buildWholePlan(localDS, serverDS, nil, nil, prefer, refTime)
	if len(plan.choice) == 0 {
		return nil, plan, nil
	}
	localReader := &recordReader{ds: localDS}
	defer localReader.close()
	serverReader := &recordReader{ds: serverDS}
	defer serverReader.close()

	out := make([]store.RecordChange, 0, len(plan.choice))
	for _, k := range sortedKeys(plan.choice) {
		winner := plan.choice[k]
		src := localReader
		if winner == PreferServer {
			src = serverReader
		}
		raw, err := src.get(k)
		if err != nil {
			return nil, plan, err
		}
		if k.Table == budgetTable && len(plan.budgetPatch[k.ID]) > 0 && raw != nil {
			raw, err = patchBudgetJSON(raw, localDS, serverDS, k.ID, plan.patchSource[k.ID], plan.budgetPatch[k.ID])
			if err != nil {
				return nil, plan, err
			}
		}
		out = append(out, store.RecordChange{Table: k.Table, ID: k.ID, After: raw})
	}
	return out, plan, nil
}
