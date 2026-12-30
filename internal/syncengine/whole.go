// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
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
	return cmd == "setup.addCategories" || IsUpkeep(cmd)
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
	takenBack     []map[RecordKey][2]string  // steps that the lists before the waiting changes go back by, in order
	work          keptWork                   // what stays although it names an account whose removal goes
	kept          int                        // diverged commands kept by this plan
	dropped       []auditlog.Entry           // diverged commands dropped by this plan, newest first
	blocked       bool                       // true when colliding commands on both sides cannot be taken back cleanly
}

// CombinePreview summarizes which commands Combine both will keep and drop before a person chooses.
type CombinePreview struct {
	Kept    int
	Dropped []auditlog.Entry
	Blocked bool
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
	blocked := plan.blocked || baseCurrencyConversionBlocked(localDS, serverDS, localPending, colliding, prefer)
	return CombinePreview{Kept: plan.kept, Dropped: plan.dropped, Blocked: blocked}
}

func buildWholePlan(localDS, serverDS store.Dataset, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference, refTime time.Time) wholePlan {
	localSide, serverSide := sideOf(localDS), sideOf(serverDS)
	localWhole, serverWhole := localDS.AuditEntries, serverDS.AuditEntries
	var localWorkedOut, serverWorkedOut map[string]map[RecordKey]workedOut
	booked := bookedInDatasets(localDS, serverDS)
	localDS.AuditEntries, localWorkedOut = withoutWorkedOut(localWhole, booked.mine)
	serverDS.AuditEntries, serverWorkedOut = withoutWorkedOut(serverWhole, booked.theirs)
	localEntries, serverEntries := pendingAuditPartition(localDS.AuditEntries, serverDS.AuditEntries, localPending, refTime)
	localInfo := analyzeDiverged(localEntries, serverDS.AuditEntries)
	serverInfo := analyzeDiverged(serverEntries, localDS.AuditEntries)
	localInfo.workedOut, serverInfo.workedOut = workedOutIn(localWorkedOut, localEntries), workedOutIn(serverWorkedOut, serverEntries)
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
	forced := forcedAccounts(localSide, serverSide, localPending)
	gone := removalsOfKept(forced, localInfo, serverInfo)
	releaseTakenAway(forced, localInfo, serverInfo, gone)
	mineLeft, mineAlone := localInfo.without(gone.local)
	theirsLeft, theirsAlone := serverInfo.without(gone.server)

	// Commands another device's choice dropped while this device was offline still live in local's
	// records; couple them so they either return whole or go whole.
	stale := droppedElsewhere(localDS.AuditEntries, localEntries, serverDS.AuditEntries, serverInfo.coupled, len(localPending) > 0, localDS, serverDS, serverTrans, refTime)
	staleTrans := staleListTransitions(stale, localInfo.coupled, localDS)
	staleRepairs := repairsDroppedElsewhere(localDS.AuditEntries, localEntries, serverDS.AuditEntries, len(localPending) > 0, refTime)
	uf := buildConflictGraph(localSide, serverSide, mineLeft.coupled, theirsLeft.coupled, stale, localInfo.repairs, serverInfo.repairs, staleRepairs)
	if len(localPending) == 0 {
		tieOldBudgetMoney(uf, localSide, serverSide, localInfo.coupled, serverInfo.coupled)
	}
	lostForGood := unrestorable(stale, staleTrans)
	returning := returningWithAccounts(forced, stale, lostForGood)
	choice, blocked := resolveComponentChoices(uf, forced, returning, mineLeft, theirsLeft, localTrans, serverTrans, stale, lostForGood, serverSide, localPending, colliding, mineAlone, theirsAlone, localIdenticalOnlyKeys, serverIdenticalOnlyKeys, prefer)
	returned := returnBookings(choice, lostForGood, localDS.AuditEntries, localEntries, serverDS.AuditEntries, localWorkedOut, serverWorkedOut)
	if len(localPending) == 0 {
		keepOldTransfers(choice, uf, localSide, serverSide, prefer)
	}
	chooseWorkedOut(choice, localInfo.workedOut, serverInfo.workedOut, workedOutIn(localWorkedOut, stale, returned))
	keepUsedAccounts(choice, forced, localSide, serverSide, localDS, serverDS, localPending, prefer)
	work := dropForcedAccountDeletions(choice, forced, localInfo, serverInfo)
	resolveIdenticalPairs(choice, identicalPairs, localIdenticalOnlyKeys, serverIdenticalOnlyKeys, localDS, serverDS, prefer)
	resolveSavedListItemConflicts(choice, localDS, serverDS, localPending, localInfo, serverInfo, localTrans, serverTrans, prefer)

	keepRepairsWithRecords(choice, localInfo.repairs, serverInfo.repairs, staleRepairs)

	adjLocal, adjServer, adjustedLists, takenBack := rollbackLosingCommandLists(localDS, serverDS, localInfo.coupled, serverInfo.coupled, choice, localTrans, serverTrans)
	mine, mineTrans := stale, staleTrans
	if len(localPending) > 0 {
		mine, mineTrans = slices.Concat(stale, localInfo.coupled), map[string]map[RecordKey][2]string{}
		maps.Copy(mineTrans, localTrans)
		maps.Copy(mineTrans, staleTrans)
	}
	reapplyWinningLists(mine, mineTrans, choice, adjLocal, &adjServer, &adjustedLists)
	// What both did is over first, then comes what the losing commands of this device leave, then they go.
	takenBack = slices.Concat(takenOffByBoth(identicalPairs, localTrans), leftByLosers(stale, localInfo.coupled, mineTrans, choice), takenBack)
	takeOffRemoved(&adjLocal, adjServer, serverInfo.coupled, serverTrans, choice, PreferServer, &adjustedLists)
	takeOffRemoved(&adjServer, adjLocal, localInfo.coupled, localTrans, choice, PreferLocal, &adjustedLists)
	plan := wholePlan{
		choice:        choice,
		budgetPatch:   map[string]map[string]bool{},
		patchSource:   map[string]MergePreference{},
		adjLocal:      adjLocal,
		adjServer:     adjServer,
		adjustedLists: adjustedLists,
		takenBack:     takenBack,
		work:          work,
		blocked:       blocked,
	}
	applyDescriptivePlan(&plan, localSide, serverSide, localInfo, serverInfo, stale, prefer)
	oldServer := oldButThere(serverDS.AuditEntries, serverEntries, localDS.AuditEntries)
	var oldLocal []auditlog.Entry
	if len(localPending) == 0 { // with a list of what waits, an old command that only this device has was taken away elsewhere
		oldLocal = oldButThere(localDS.AuditEntries, localEntries, serverDS.AuditEntries)
	}
	summarizeWholePlan(&plan, localInfo, serverInfo, stale, oldLocal, oldServer, identicalPairs, localTrans, serverTrans, staleTrans)
	plan.adjLocal.AuditEntries, plan.adjServer.AuditEntries = localWhole, serverWhole
	plan.dropped = withoutBookedElsewhere(asWritten(plan.dropped, localWhole, serverWhole), choice, localWhole, localInfo.coupled, serverWhole)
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

// buildConflictGraph ties together what must come from one side: a command with the records that it changed,
// an undo with the command that it undoes, and the entries of a split or a transfer.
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
	tieUndosToCommands(uf, entryGroups)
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

// tieUndosToCommands keeps an undo with the command that it undoes. They need not share a record: the entry
// that the app made for a paid bill is worked out again after a merge, so it is not in the payment here,
// but it is in the undo. An undo that stayed alone would be about a command that no history has.
func tieUndosToCommands(uf *disjointSet, entryGroups [][]auditlog.Entry) {
	for _, entries := range entryGroups {
		for _, e := range entries {
			for _, id := range e.Undoes {
				target := RecordKey{Table: auditLogTable, ID: id}
				if _, there := uf.parent[target]; there {
					uf.union(RecordKey{Table: auditLogTable, ID: e.ID}, target)
				}
			}
		}
	}
}

// tieOldBudgetMoney keeps the budgets together whose money differs without a command that says why. A
// move of money that is no longer in the history of either device cannot be told from its two halves, so
// all of these budgets come from one side. Otherwise one half would stay, and money would appear.
func tieOldBudgetMoney(uf *disjointSet, local, server side, localCommands, serverCommands []auditlog.Entry) {
	var first RecordKey
	for _, id := range slices.Sorted(maps.Keys(local.budgets)) {
		theirs, there := server.budgets[id]
		if !there {
			continue
		}
		mine, okM := moneyBefore(local.budgets[id], localCommands)
		before, okT := moneyBefore(theirs, serverCommands)
		if !okM || !okT || maps.Equal(mine, before) {
			continue
		}
		key := RecordKey{Table: budgetTable, ID: id}
		uf.add(key)
		if first.ID == "" {
			first = key
		}
		uf.union(first, key)
	}
}

// moneyBefore is the money of a budget by period without what these commands did, with its limit under
// an empty period. It is false when the history has no values of one of them any more.
func moneyBefore(b domain.Budget, commands []auditlog.Entry) (map[string]int64, bool) {
	out := map[string]int64{"": b.Limit.Amount}
	for period, minor := range b.PeriodBoosts {
		out[period] += minor
	}
	for _, e := range commands {
		for _, c := range e.Changes {
			if c.Table != budgetTable || c.ID != b.ID {
				continue
			}
			if e.Dropped || e.Whole || len(c.Fields) == 0 {
				return nil, false
			}
			for _, f := range c.Fields {
				for sign, raw := range map[int64]json.RawMessage{1: f.Before, -1: f.After} {
					switch f.Key {
					case "limit":
						var limit money.Money
						if len(raw) > 0 && json.Unmarshal(raw, &limit) != nil {
							return nil, false
						}
						out[""] += sign * limit.Amount
					case "periodBoosts":
						var boosts map[string]int64
						if len(raw) > 0 && json.Unmarshal(raw, &boosts) != nil {
							return nil, false
						}
						for period, minor := range boosts {
							out[period] += sign * minor
						}
					}
				}
			}
		}
	}
	maps.DeleteFunc(out, func(_ string, minor int64) bool { return minor == 0 })
	return out, true
}

func resolveComponentChoices(
	uf *disjointSet,
	forced map[RecordKey]MergePreference,
	returning map[RecordKey]bool,
	localInfo, serverInfo divergedInfo,
	localTrans, serverTrans map[string]map[RecordKey][2]string,
	stale []auditlog.Entry,
	lostForGood map[string]bool,
	serverSide side,
	localPending []store.RecordChange,
	colliding []RecordKey,
	mineAlone, theirsAlone map[RecordKey]bool,
	localIdenticalOnlyKeys, serverIdenticalOnlyKeys map[RecordKey]bool,
	prefer MergePreference,
) (map[RecordKey]MergePreference, bool) {
	pendingByKey := make(map[RecordKey]store.RecordChange, len(localPending))
	for _, c := range filterNonHousekeeping(flatten(localPending)) {
		if k := (RecordKey{Table: c.Table, ID: c.ID}); !mineAlone[k] {
			pendingByKey[k] = c
		}
	}
	collidingSet := make(map[RecordKey]bool, len(colliding))
	for _, k := range colliding {
		collidingSet[k] = !theirsAlone[k]
	}
	localByID := make(map[string]auditlog.Entry, len(localInfo.coupled))
	for _, e := range localInfo.coupled {
		localByID[e.ID] = e
	}
	serverByID := make(map[string]auditlog.Entry, len(serverInfo.coupled))
	for _, e := range serverInfo.coupled {
		serverByID[e.ID] = e
	}
	components := map[RecordKey][]RecordKey{}
	for k := range uf.parent {
		root := uf.find(k)
		components[root] = append(components[root], k)
	}
	localRepairs, serverRepairs := repairedKeys(localInfo), repairedKeys(serverInfo)
	isStale := make(map[string]bool, len(stale))
	for _, e := range stale {
		isStale[e.ID] = true
	}
	choice := maps.Clone(forced)
	blocked := false
	for _, root := range sortedKeys(components) {
		keys := components[root]
		localTouches, serverTouches := false, false
		localRepaired, serverRepaired := false, false
		for _, k := range keys {
			localRepaired = localRepaired || localRepairs[k]
			serverRepaired = serverRepaired || serverRepairs[k]
			if localInfo.coupledKeys[k] || returning[k] {
				localTouches = true
			}
			if c, ok := pendingByKey[k]; ok && !localRepairs[k] && !localIdenticalOnlyKeys[k] && !(k.Table == budgetTable && localInfo.budgetDescOnly[k.ID]) {
				localTouches = true
				if !serverRepairs[k] && !theirsAlone[k] && !(k.Table == budgetTable && serverInfo.budgetDescOnly[k.ID]) && serverChangedSince(serverSide, k, c.Before) {
					serverTouches = true
				}
			}
			if serverInfo.coupledKeys[k] {
				serverTouches = true
			} else if collidingSet[k] && !serverRepairs[k] && !serverIdenticalOnlyKeys[k] && !(k.Table == budgetTable && serverInfo.budgetDescOnly[k.ID]) {
				serverTouches = true
			}
		}
		// A command that another device's choice took away returns with this device's records. It stays
		// away when its part of a saved list, such as the paid marks of its bills, is not known any more.
		staysAway := slices.ContainsFunc(keys, func(k RecordKey) bool { return k.Table == auditLogTable && lostForGood[k.ID] })
		var winner MergePreference
		switch {
		case localTouches && (serverTouches || staysAway):
			// What a command did that another choice took away is gone from the server. That explains the
			// difference, so it is not a change whose command was cleared from the history there.
			explained := slices.ContainsFunc(keys, func(k RecordKey) bool { return k.Table == auditLogTable && isStale[k.ID] })
			localLocked, serverLocked := componentLocks(keys, localByID, serverByID, localTrans, serverTrans, len(localInfo.coupled) > 0 && !explained, serverTouches && len(serverInfo.coupled) > 0)
			serverLocked = serverLocked || staysAway
			switch {
			case localLocked && serverLocked:
				blocked = true
				winner = prefer
			case localLocked:
				winner = PreferLocal
			case serverLocked:
				winner = PreferServer
			default:
				winner = prefer
			}
		case localTouches:
			winner = PreferLocal
		case serverTouches:
			winner = PreferServer
		// What sync put right gives way to what somebody did, because it is put right again after the merge.
		case localRepaired && serverRepaired:
			winner = prefer
		case localRepaired:
			winner = PreferLocal
		case serverRepaired:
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
	return choice, blocked
}

func resolveIdenticalPairs(
	choice map[RecordKey]MergePreference,
	identicalPairs []identicalPair,
	localIdenticalOnlyKeys, serverIdenticalOnlyKeys map[RecordKey]bool,
	localDS, serverDS store.Dataset,
	prefer MergePreference,
) {
	// Keep the copy that still has values first, then the earlier of two identical commands so
	// later follow-up edits on either device stay chronologically after it and remain undoable.
	for _, pair := range identicalPairs {
		le, se := pair.local, pair.server
		keepSide := prefer
		switch {
		case !le.Dropped && !le.Whole && (se.Dropped || se.Whole):
			keepSide = PreferLocal
		case !se.Dropped && !se.Whole && (le.Dropped || le.Whole):
			keepSide = PreferServer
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
) (store.Dataset, store.Dataset, map[RecordKey]bool, []map[RecordKey][2]string) {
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
	localInfo, serverInfo divergedInfo,
	stale, oldLocal, oldServer []auditlog.Entry,
	identicalPairs []identicalPair,
	localTrans, serverTrans, staleTrans map[string]map[RecordKey][2]string,
) {
	kept := 0
	for _, p := range identicalPairs {
		kept++
		if p.undo != nil {
			kept++
		}
	}
	_, _, localWinIdx, serverWinIdx := liveWinningIndexes(
		plan.choice, localInfo.coupled, serverInfo.coupled, stale, oldLocal, oldServer, identicalPairs, localTrans, serverTrans,
	)

	var dropped []auditlog.Entry
	classify := func(entries []auditlog.Entry, losing MergePreference, ownTrans map[string]map[RecordKey][2]string, ownWinIdx, otherWinIdx commandIndex) {
		again := undoneAndDoneAgain(entries, plan.choice, losing, ownTrans, ownWinIdx)
		for _, e := range entries {
			if plan.choice[RecordKey{Table: auditLogTable, ID: e.ID}] == losing {
				if again[e.ID] || otherWinIdx.hasMatch(e, ownTrans[e.ID]) {
					continue
				}
				dropped = append(dropped, e)
			} else {
				kept++
			}
		}
	}
	classify(localInfo.coupled, PreferServer, localTrans, localWinIdx, serverWinIdx)
	classify(localInfo.descriptive, PreferServer, nil, commandIndex{}, commandIndex{})
	classify(serverInfo.coupled, PreferLocal, serverTrans, serverWinIdx, localWinIdx)
	classify(serverInfo.descriptive, PreferLocal, nil, commandIndex{}, commandIndex{})
	// Stale entries on local (already dropped on the server by another device's choice) are lost
	// unless keepWhole explicitly brings them back with PreferLocal or an identical live server
	// command keeps their work in the merged dataset.
	for _, e := range stale {
		if plan.choice[RecordKey{Table: auditLogTable, ID: e.ID}] != PreferLocal {
			if serverWinIdx.hasMatch(e, staleTrans[e.ID]) {
				continue
			}
			dropped = append(dropped, e)
		}
	}
	dropped = withoutPutBack(dropped)
	auditlog.Sort(dropped)
	plan.kept = kept
	plan.dropped = dropped
}

// applyDescriptivePlan preserves purely descriptive budget edits (such as renames or notes) when
// they do not collide with the winning side's edits to the same fields, and drops audit entries of
// losing descriptive edits. A budget that this device still has as a command left it that another device's
// choice took away comes from the server, or that command would come back for this budget alone.
func applyDescriptivePlan(plan *wholePlan, localSide, serverSide side, localInfo, serverInfo divergedInfo, stale []auditlog.Entry, prefer MergePreference) {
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
	outdated := map[string]bool{}
	for _, e := range stale {
		for _, c := range e.Changes {
			if c.Table == budgetTable {
				outdated[c.ID] = true
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(descBudgetIDs)) {
		key := RecordKey{Table: budgetTable, ID: id}
		winner, decided := plan.choice[key]
		if !decided {
			winner = prefer
			if outdated[id] {
				winner = PreferServer
			}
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
	if plan.blocked {
		return nil, plan, ErrCombineUnavailable
	}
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
	return putBack(out, plan.work.back), plan, nil
}

// keepWholeSnapshot returns the exact record overrides to apply onto a snapshot-vs-snapshot merged
// SQLiteStore so that coupled diverged commands and descriptive budget edits follow the same rules as
// incremental conflict merges.
func keepWholeSnapshot(localDS, serverDS store.Dataset, prefer MergePreference, refTime time.Time) ([]store.RecordChange, wholePlan, error) {
	plan := buildWholePlan(localDS, serverDS, nil, nil, prefer, refTime)
	if plan.blocked {
		return nil, plan, ErrCombineUnavailable
	}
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
	return putBack(out, plan.work.back), plan, nil
}
