// SPDX-License-Identifier: MIT

package syncengine

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/store"
)

const (
	// historyRetentionMonths matches historyMonths in internal/kernel/history.go, where TrimHistory
	// deletes every audit entry older than twelve calendar months.
	historyRetentionMonths = 12
	// historyClockSkewDays tolerates up to one day of timezone or wall-clock drift between devices
	// so an entry deleted by TrimHistory on another device is never mistaken for a dropped change.
	historyClockSkewDays = 1
)

// ageFilter identifies audit entries missing from another dataset solely because Kernel.TrimHistory
// deleted entries older than twelve calendar months.
type ageFilter struct {
	oldestOther time.Time
	cutoff      time.Time
}

func newAgeFilter(allLocal, other []auditlog.Entry, refTime time.Time) ageFilter {
	newest := refTime
	var oldestOther time.Time
	for _, e := range other {
		if e.At.IsZero() {
			continue
		}
		if e.At.After(newest) {
			newest = e.At
		}
		if oldestOther.IsZero() || e.At.Before(oldestOther) {
			oldestOther = e.At
		}
	}
	for _, e := range allLocal {
		if !e.At.IsZero() && e.At.After(newest) {
			newest = e.At
		}
	}
	var cutoff time.Time
	if !newest.IsZero() {
		cutoff = newest.AddDate(0, -historyRetentionMonths, historyClockSkewDays)
	}
	return ageFilter{oldestOther: oldestOther, cutoff: cutoff}
}

// cleared reports whether e could have been removed from other by TrimHistory:
//  1. TrimHistory never deletes entries with a zero timestamp.
//  2. TrimHistory removes every entry older than its cutoff together, so if other still holds an
//     entry at or before e.At, e was not cleared by age.
//  3. e.At must lie before the 12-month retention cutoff (with 1-day clock-skew margin).
func (f ageFilter) cleared(e auditlog.Entry) bool {
	if e.At.IsZero() || f.cutoff.IsZero() {
		return false
	}
	if !f.oldestOther.IsZero() && !e.At.Before(f.oldestOther) {
		return false
	}
	return e.At.Before(f.cutoff)
}

// notSince says that the other device cleared nothing since the first of these commands, because they
// wait to be sent and a device clears no history while something waits. So it can only have cleared what
// was twelve months old by then, however late it is now.
func (f *ageFilter) notSince(waiting []auditlog.Entry) {
	for _, e := range waiting {
		if e.At.IsZero() {
			continue
		}
		if then := e.At.AddDate(0, -historyRetentionMonths, historyClockSkewDays); then.Before(f.cutoff) {
			f.cutoff = then
		}
	}
}

// ClearedByAge reports whether an audit entry present on one device and absent from otherEntries
// was removed by Kernel.TrimHistory rather than dropped by a conflict choice.
func ClearedByAge(e auditlog.Entry, otherEntries []auditlog.Entry, refTime time.Time) bool {
	return newAgeFilter([]auditlog.Entry{e}, otherEntries, refTime).cleared(e)
}

// droppedElsewhere returns audit entries still present on local that are neither pending here nor
// present on the server (by ID or as an identical command) and were not cleared by age. Such
// entries belong to commands that another device's conflict choice dropped while this device was
// offline; coupling them keeps those commands whole (either brought back whole or dropped whole).
//
// coupledTrans is what excludeAlreadyOnLocal knew about the server's lists. The whole history can
// know less: when a bill was paid, undone and paid again under clocks that disagree, the mark goes to
// the entry with the later date. Both comparisons must agree on what is the same command, or a
// payment that the server has would count as dropped.
func droppedElsewhere(
	allLocal, localPendingEntries, serverAll, serverCoupled []auditlog.Entry,
	hasPending bool,
	localDS, serverDS store.Dataset,
	coupledTrans map[string]map[RecordKey][2]string,
	refTime time.Time,
) []auditlog.Entry {
	if !hasPending {
		return nil
	}
	have := make(map[string]bool, len(localPendingEntries)+len(serverAll))
	for _, e := range localPendingEntries {
		have[e.ID] = true
	}
	for _, e := range serverAll {
		have[e.ID] = true
	}
	af := newAgeFilter(allLocal, serverAll, refTime)

	var candidates []auditlog.Entry
	wantCmds := map[string]bool{}
	needListTrans := false
	for _, e := range allLocal {
		if have[e.ID] || e.Whole || len(e.Changes) == 0 || nonCoupledCommand(e.Command) || af.cleared(e) {
			continue
		}
		candidates = append(candidates, e)
		wantCmds[e.Command] = true
		if !needListTrans && entryTouchesSavedList(e) {
			needListTrans = true
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	localIDs := make(map[string]bool, len(allLocal))
	for _, e := range allLocal {
		localIDs[e.ID] = true
	}
	// Entries still in serverCoupled are active diverged server commands that may themselves lose;
	// they must not keep an old local entry out of stale coupling.
	serverCoupledIDs := make(map[string]bool, len(serverCoupled))
	for _, e := range serverCoupled {
		serverCoupledIDs[e.ID] = true
	}
	var serverCandidates []auditlog.Entry
	for _, s := range serverAll {
		if !localIDs[s.ID] && !serverCoupledIDs[s.ID] && !s.Whole && len(s.Changes) > 0 && wantCmds[s.Command] {
			serverCandidates = append(serverCandidates, s)
		}
	}
	var localTrans, serverTrans map[string]map[RecordKey][2]string
	if needListTrans && len(serverCandidates) > 0 {
		localTrans = reconstructSideListTransitions(allLocal, localDS)
		serverTrans = reconstructSideListTransitions(serverAll, serverDS)
		for _, e := range serverCandidates {
			if known, ok := coupledTrans[e.ID]; ok && serverTrans[e.ID] == nil {
				serverTrans[e.ID] = known
			}
		}
	}
	out, _ := filterUnmatchedEntries(candidates, allLocal, serverCandidates, serverAll, localTrans, serverTrans, true)
	// An undo that waits here needs the command that it undid, also when the server has the same command
	// undone: that pair can be the match of another pair of this device. One that was put back counts again,
	// and then the same command on the server stands for it.
	undone, _ := netUndoneMap(allLocal)
	taken := make(map[string]bool, len(out))
	for _, e := range out {
		taken[e.ID] = true
	}
	for _, e := range candidates {
		if !taken[e.ID] && undone[e.ID] && slices.ContainsFunc(localPendingEntries, func(w auditlog.Entry) bool { return slices.Contains(w.Undoes, e.ID) }) {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b auditlog.Entry) int {
		if a.Later(b) {
			return 1
		}
		if b.Later(a) {
			return -1
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

// DroppedAuditEntries returns audit entries present in beforeDS that are missing from afterDS
// because another device's choice dropped them — excluding entries cleared by TrimHistory
// (ClearedByAge) and commands that still exist in afterDS under another device's entry ID.
// It also returns the set of afterDS entry IDs that matched an identical entry in beforeDS so
// callers do not treat an identical recorded entry as explaining away an overwritten view field.
func DroppedAuditEntries(beforeDS, afterDS store.Dataset, refTime time.Time) (dropped []auditlog.Entry, identicalAfterIDs map[string]bool) {
	written := beforeDS.AuditEntries
	beforeDS.AuditEntries, _ = withoutWorkedOut(written, nil)
	afterDS.AuditEntries, _ = withoutWorkedOut(afterDS.AuditEntries, nil)
	afterIDs := make(map[string]bool, len(afterDS.AuditEntries))
	for _, e := range afterDS.AuditEntries {
		afterIDs[e.ID] = true
	}
	af := newAgeFilter(beforeDS.AuditEntries, afterDS.AuditEntries, refTime)

	var candidates []auditlog.Entry
	wantCmds := map[string]bool{}
	needListTrans := false
	for _, e := range beforeDS.AuditEntries {
		if afterIDs[e.ID] || e.Whole || len(e.Changes) == 0 || e.Command == "history.trim" || IsUpkeep(e.Command) || af.cleared(e) {
			continue
		}
		candidates = append(candidates, e)
		wantCmds[e.Command] = true
		if !needListTrans && entryTouchesSavedList(e) {
			needListTrans = true
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	beforeIDs := make(map[string]bool, len(beforeDS.AuditEntries))
	for _, e := range beforeDS.AuditEntries {
		beforeIDs[e.ID] = true
	}
	var afterCandidates []auditlog.Entry
	for _, a := range afterDS.AuditEntries {
		if !beforeIDs[a.ID] && !a.Whole && len(a.Changes) > 0 && wantCmds[a.Command] {
			afterCandidates = append(afterCandidates, a)
		}
	}
	var beforeTrans, afterTrans map[string]map[RecordKey][2]string
	if needListTrans && len(afterCandidates) > 0 {
		beforeTrans = reconstructSideListTransitions(beforeDS.AuditEntries, beforeDS)
		afterTrans = reconstructSideListTransitions(afterDS.AuditEntries, afterDS)
	}
	dropped, identicalAfterIDs = filterUnmatchedEntries(candidates, beforeDS.AuditEntries, afterCandidates, afterDS.AuditEntries, beforeTrans, afterTrans, false)
	return asWritten(withoutPutBack(dropped), written), identicalAfterIDs
}

// withoutPutBack leaves out an undo and the change that put everything back, when the command they are
// about is not lost. Nothing of what they did is missing, so a person is told of neither.
func withoutPutBack(dropped []auditlog.Entry) []auditlog.Entry {
	lost := make(map[string]auditlog.Entry, len(dropped))
	for _, e := range dropped {
		lost[e.ID] = e
	}
	left := map[string]bool{}
	for _, back := range dropped {
		if len(back.Undoes) != 1 {
			continue
		}
		undo, ok := lost[back.Undoes[0]]
		if !ok || len(undo.Undoes) == 0 || slices.ContainsFunc(undo.Undoes, func(id string) bool { _, gone := lost[id]; return gone }) {
			continue
		}
		left[undo.ID], left[back.ID] = true, true
	}
	if len(left) == 0 {
		return dropped
	}
	return slices.DeleteFunc(dropped, func(e auditlog.Entry) bool { return left[e.ID] })
}

// undoneAndDoneAgain gives the losing commands that were undone, each with its undo, when the same device
// did the same once more and that stays. Nothing of value is missing, so a person is told of neither.
func undoneAndDoneAgain(entries []auditlog.Entry, choice map[RecordKey]MergePreference, losing MergePreference, trans map[string]map[RecordKey][2]string, stays commandIndex) map[string]bool {
	lost := make(map[string]auditlog.Entry)
	for _, e := range entries {
		if choice[RecordKey{Table: auditLogTable, ID: e.ID}] == losing {
			lost[e.ID] = e
		}
	}
	out := map[string]bool{}
	for _, undo := range lost {
		if len(undo.Undoes) != 1 {
			continue
		}
		if e, ok := lost[undo.Undoes[0]]; ok && len(e.Undoes) == 0 && stays.hasMatch(e, trans[e.ID]) {
			out[e.ID], out[undo.ID] = true, true
		}
	}
	return out
}

// undoneEntryMap returns the set of entry IDs targeted by any undo in entries, and maps each
// single-target undone ID to the index of its live undo entry.
func undoneEntryMap(entries []auditlog.Entry) (undone map[string]bool, undoOf map[string]int) {
	for _, e := range entries {
		for _, target := range e.Undoes {
			if undone == nil {
				undone = make(map[string]bool)
			}
			undone[target] = true
		}
	}
	if len(undone) == 0 {
		return nil, nil
	}
	undoOf = make(map[string]int, len(undone))
	for i, e := range entries {
		if len(e.Undoes) == 1 && !undone[e.ID] {
			undoOf[e.Undoes[0]] = i
		}
	}
	return undone, undoOf
}

// netUndoneMap computes which entries are currently undone after accounting for redo chains:
// an undo entry that was itself undone leaves its target live again.
func netUndoneMap(entries []auditlog.Entry) (netUndone map[string]bool, liveUndoOf map[string]int) {
	if len(entries) == 0 {
		return nil, nil
	}
	ordered := make([]int, len(entries))
	for i := range entries {
		ordered[i] = i
	}
	slices.SortStableFunc(ordered, func(i, j int) int {
		if entries[i].Later(entries[j]) {
			return -1
		}
		if entries[j].Later(entries[i]) {
			return 1
		}
		return cmp.Compare(entries[j].ID, entries[i].ID)
	})
	for _, idx := range ordered {
		e := entries[idx]
		if netUndone[e.ID] || len(e.Undoes) == 0 {
			continue
		}
		if netUndone == nil {
			netUndone = make(map[string]bool)
		}
		for _, target := range e.Undoes {
			netUndone[target] = true
		}
		if len(e.Undoes) == 1 {
			if liveUndoOf == nil {
				liveUndoOf = make(map[string]int)
			}
			liveUndoOf[e.Undoes[0]] = idx
		}
	}
	return netUndone, liveUndoOf
}

// filterUnmatchedEntries returns candidates from srcAll that do not have an equivalent command in
// dstAll. A live entry only matches a live entry in dstAll (so a live command replaced by a
// command+undo is reported as dropped, while a command that was undone and redone counts as live).
// When strictUndone is true (stale-entry detection), an undone source entry also requires an
// undone counterpart in dstAll so a pending local Undo never loses its target entry.
func filterUnmatchedEntries(
	candidates, srcAll, dstCandidates, dstAll []auditlog.Entry,
	srcTrans, dstTrans map[string]map[RecordKey][2]string,
	strictUndone bool,
) (unmatched []auditlog.Entry, matchedDstIDs map[string]bool) {
	undoneSrc, _ := netUndoneMap(srcAll)
	undoneDst, undoOfDst := netUndoneMap(dstAll)
	liveDst := dstCandidates
	var undoneDstOnly []auditlog.Entry
	if len(undoneDst) > 0 {
		liveDst = make([]auditlog.Entry, 0, len(dstCandidates))
		for _, d := range dstCandidates {
			if undoneDst[d.ID] {
				undoneDstOnly = append(undoneDstOnly, d)
			} else {
				liveDst = append(liveDst, d)
			}
		}
	}
	index := newReportIndex
	if strictUndone {
		index = newCommandIndex
	}
	liveIdx := index(liveDst, dstTrans)
	undoneIdx := liveIdx
	if strictUndone {
		undoneIdx = index(undoneDstOnly, dstTrans)
	} else if len(undoneSrc) > 0 && len(undoneDst) > 0 {
		undoneIdx = index(dstCandidates, dstTrans)
	}
	matchedTargets := map[string]string{}
	recordMatch := func(dstID string) {
		if matchedDstIDs == nil {
			matchedDstIDs = map[string]bool{}
		}
		matchedDstIDs[dstID] = true
	}
	for _, e := range candidates {
		if len(e.Undoes) > 0 {
			continue
		}
		idx := liveIdx
		if undoneSrc[e.ID] {
			idx = undoneIdx
		}
		if dstID, ok := idx.findMatchID(e, srcTrans[e.ID]); ok {
			matchedTargets[e.ID] = dstID
			recordMatch(dstID)
		}
	}
	unmatched = make([]auditlog.Entry, 0, len(candidates))
	for _, e := range candidates {
		if len(e.Undoes) == 0 {
			if _, ok := matchedTargets[e.ID]; !ok {
				unmatched = append(unmatched, e)
			}
			continue
		}
		if dstID, ok := liveIdx.findMatchID(e, srcTrans[e.ID]); ok {
			recordMatch(dstID)
			continue
		}
		if len(e.Undoes) == 1 {
			target := e.Undoes[0]
			if mapped, ok := matchedTargets[target]; ok {
				target = mapped
			}
			if uIdx, ok := undoOfDst[target]; ok {
				dstUndo := dstAll[uIdx]
				if sameUndoChanges(e, dstUndo, srcTrans[e.ID], dstTrans[dstUndo.ID], !strictUndone) {
					recordMatch(dstUndo.ID)
					continue
				}
			}
		}
		unmatched = append(unmatched, e)
	}
	return unmatched, matchedDstIDs
}

// staleListTransitions finds what each stale command did to the saved lists. The newer commands of
// this device are walked back first, so that only what the stale ones added is left.
func staleListTransitions(stale, newer []auditlog.Entry, localDS store.Dataset) map[string]map[RecordKey][2]string {
	if !slices.ContainsFunc(stale, entryTouchesSavedList) {
		return nil
	}
	return reconstructSideListTransitions(slices.Concat(stale, newer), localDS)
}

// unrestorable returns the stale commands that changed a saved list in a way that is not known any
// more, because their values were cleared. Bringing one back would bring back only its records.
func unrestorable(stale []auditlog.Entry, trans map[string]map[RecordKey][2]string) map[string]bool {
	var out map[string]bool
	for _, e := range stale {
		if !missesListTransition(e, trans[e.ID]) {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		out[e.ID] = true
	}
	return out
}

// returningWithAccounts returns the payments that a stale command touched and that come back with an
// account that is still used. The command returns with them, or a payment would be there that Activity
// does not have and that was named as lost. A payment that such a command added stays away when the
// command cannot return, so it is taken out of forced.
func returningWithAccounts(forced map[RecordKey]MergePreference, stale []auditlog.Entry, lostForGood map[string]bool) map[RecordKey]bool {
	out := map[RecordKey]bool{}
	for _, e := range stale {
		for _, c := range e.Changes {
			k := RecordKey{Table: c.Table, ID: c.ID}
			switch {
			case k.Table != transactionTable || forced[k] != PreferLocal:
			case !lostForGood[e.ID]:
				out[k] = true
			case c.Added():
				delete(forced, k)
			}
		}
	}
	return out
}

// asListedHere is next, the list that a command makes of current, without the items that it adds and mine
// does not have, and without the loss of items that mine has.
func asListedHere(spec savedListSpec, current, next, mine string) string {
	cur, okC := parseJSONObject(current)
	out, okN := parseJSONObject(next)
	own, okM := parseJSONObject(mine)
	if spec.kind == listKindTemplates || !okC || !okN || !okM {
		return next
	}
	out = maps.Clone(out)
	for item := range out {
		_, was := cur[item]
		if _, here := own[item]; !was && !here {
			delete(out, item)
		}
	}
	for item, value := range cur {
		_, stays := out[item]
		if _, here := own[item]; !stays && here {
			out[item] = value
		}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return current // values that were read as JSON can be written as JSON
	}
	return string(raw)
}

// reapplyWinningLists puts what the winning commands of this device did to saved lists into the lists of the
// server: the commands that another device's choice took away and that come back, and those that wait. What
// waits does not always say it: the server had the same paid marks from the same command of another device
// when this device began to wait, and another choice has taken that command away since. An item is added or
// taken off only when the list of this device says so too: a command can be undone, be put back, or be about
// a bill that both devices have paid since.
func reapplyWinningLists(
	commands []auditlog.Entry,
	trans map[string]map[RecordKey][2]string,
	choice map[RecordKey]MergePreference,
	adjLocal store.Dataset,
	adjServer *store.Dataset,
	adjustedLists *map[RecordKey]bool,
) {
	var winning []auditlog.Entry
	for _, e := range commands {
		if choice[RecordKey{Table: auditLogTable, ID: e.ID}] == PreferLocal && entryTouchesSavedList(e) {
			winning = append(winning, e)
		}
	}
	slices.SortStableFunc(winning, func(a, b auditlog.Entry) int {
		if a.Later(b) {
			return 1
		}
		if b.Later(a) {
			return -1
		}
		return cmp.Compare(a.ID, b.ID)
	})
	clonedLists := false
	for _, e := range winning {
		for rk, delta := range trans[e.ID] {
			spec, okSpec := findSavedListSpec(rk.Table, rk.ID)
			if !okSpec {
				continue
			}
			cur := datasetValue(*adjServer, rk.Table, rk.ID)
			next, ok := reapplySavedListDelta(spec, cur, delta[0], delta[1])
			if ok {
				next = asListedHere(spec, cur, next, datasetValue(adjLocal, rk.Table, rk.ID))
			}
			if !ok || next == cur {
				continue
			}
			if !clonedLists {
				adjServer.KV, adjServer.SettingsKV = maps.Clone(adjServer.KV), maps.Clone(adjServer.SettingsKV)
				clonedLists = true
			}
			setDatasetValue(adjServer, rk.Table, rk.ID, next)
			if *adjustedLists == nil {
				*adjustedLists = map[RecordKey]bool{}
			}
			(*adjustedLists)[rk] = true
		}
	}
}

// oldButThere returns the live commands of all that are no new work, because the other device cleared
// them by age. Their work is still there. When another device did the same again and that loses, nothing
// is lost.
func oldButThere(all, isNew, other []auditlog.Entry) []auditlog.Entry {
	have := make(map[string]bool, len(isNew)+len(other))
	for _, e := range slices.Concat(isNew, other) {
		have[e.ID] = true
	}
	undone, _ := netUndoneMap(all)
	var out []auditlog.Entry
	for _, e := range all {
		if !have[e.ID] && !undone[e.ID] && len(e.Undoes) == 0 && !e.Whole {
			out = append(out, e)
		}
	}
	return out
}

func liveWinningIndexes(
	choice map[RecordKey]MergePreference,
	localCoupled, serverCoupled, stale, oldLocal, oldServer []auditlog.Entry,
	identicalPairs []identicalPair,
	localTrans, serverTrans map[string]map[RecordKey][2]string,
) (undoneLocal, undoneServer map[string]bool, localWinIdx, serverWinIdx commandIndex) {
	allLocalDiverged := localCoupled
	if len(stale) > 0 {
		allLocalDiverged = append(slices.Clone(localCoupled), stale...)
	}
	undoneLocal, _ = netUndoneMap(allLocalDiverged)
	undoneServer, _ = netUndoneMap(serverCoupled)
	liveLocalWinners, liveServerWinners := oldLocal, oldServer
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
	return undoneLocal, undoneServer, newReportIndex(liveLocalWinners, localTrans), newReportIndex(liveServerWinners, serverTrans)
}
