// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/store"
)

// divergedInfo summarizes the diverged kernel commands of one device since the common ancestor.
type divergedInfo struct {
	coupled        []auditlog.Entry
	descriptive    []auditlog.Entry
	coupledKeys    map[RecordKey]bool
	descKeys       map[RecordKey]bool
	budgetFields   map[string]map[string]bool // budget ID -> field keys touched by any diverged entry
	budgetDescOnly map[string]bool            // budget ID touched ONLY by purely descriptive diverged entries
	repairs        []auditlog.Entry           // what sync itself put right on this device
	// workedOut has the records that the app worked out in a command, by its entry. They are in none of the others.
	workedOut map[string]map[RecordKey]workedOut
}

func analyzeDiverged(own, other []auditlog.Entry) divergedInfo {
	otherIDs := make(map[string]bool, len(other))
	for _, e := range other {
		otherIDs[e.ID] = true
	}
	info := divergedInfo{
		coupledKeys:    map[RecordKey]bool{},
		descKeys:       map[RecordKey]bool{},
		budgetFields:   map[string]map[string]bool{},
		budgetDescOnly: map[string]bool{},
	}
	known := knownRecordTables()
	for _, e := range own {
		if otherIDs[e.ID] || e.Whole || len(e.Changes) == 0 {
			continue
		}
		if e.Command == repairCommand {
			info.repairs = append(info.repairs, e)
		}
		if nonCoupledCommand(e.Command) {
			continue
		}
		for _, c := range e.Changes {
			if c.Table == budgetTable {
				recordBudgetFields(info.budgetFields, c)
			}
		}
		if isDescriptiveBudgetEntry(e) {
			info.descriptive = append(info.descriptive, e)
			for _, c := range e.Changes {
				info.descKeys[RecordKey{Table: c.Table, ID: c.ID}] = true
			}
			continue
		}
		info.coupled = append(info.coupled, e)
		info.coupledKeys[RecordKey{Table: auditLogTable, ID: e.ID}] = true
		for _, c := range e.Changes {
			if known[c.Table] && !isSavedListKey(c.Table, c.ID) {
				info.coupledKeys[RecordKey{Table: c.Table, ID: c.ID}] = true
			}
		}
	}
	for k := range info.descKeys {
		if k.Table == budgetTable && !info.coupledKeys[k] {
			info.budgetDescOnly[k.ID] = true
		}
	}
	return info
}

func recordBudgetFields(byID map[string]map[string]bool, c auditlog.RecordChange) {
	fields := byID[c.ID]
	if fields == nil {
		fields = map[string]bool{}
		byID[c.ID] = fields
	}
	if c.Added() || c.Removed() || len(c.Fields) == 0 || len(c.Hidden) > 0 {
		for k := range budgetDescriptiveFields {
			fields[k] = true
		}
		return
	}
	for _, f := range c.Fields {
		fields[f.Key] = true
	}
}

func isDescriptiveBudgetEntry(e auditlog.Entry) bool {
	if len(e.Changes) == 0 {
		return false
	}
	for _, c := range e.Changes {
		if c.Table != budgetTable || c.Added() || c.Removed() || len(c.Fields) == 0 || len(c.Hidden) > 0 {
			return false
		}
		for _, f := range c.Fields {
			if !budgetDescriptiveFields[f.Key] {
				return false
			}
		}
	}
	return true
}

// pendingAuditPartition narrows local and server audit histories when localPending is known:
// only audit entries added by localPending count as new on this device, and entries deleted by
// localPending or cleared locally by age (TrimHistory) do not count as new work on the other side.
func pendingAuditPartition(localEntries, serverEntries []auditlog.Entry, localPending []store.RecordChange, refTime time.Time) (localNew, serverNew []auditlog.Entry) {
	serverAge := newAgeFilter(serverEntries, localEntries, refTime)
	if len(localPending) == 0 {
		localAge := newAgeFilter(localEntries, serverEntries, refTime)
		localNew = make([]auditlog.Entry, 0, len(localEntries))
		for _, e := range localEntries {
			if !localAge.cleared(e) {
				localNew = append(localNew, e)
			}
		}
		serverNew = make([]auditlog.Entry, 0, len(serverEntries))
		for _, e := range serverEntries {
			if !serverAge.cleared(e) {
				serverNew = append(serverNew, e)
			}
		}
		return localNew, serverNew
	}
	added := make(map[string]bool)
	cleared := make(map[string]bool)
	for _, c := range flatten(localPending) {
		if c.Table != auditLogTable || isHistoryHousekeeping(c) {
			continue
		}
		if c.Before == nil && c.After != nil {
			added[c.ID] = true
		} else if c.After == nil {
			cleared[c.ID] = true
		}
	}
	localNew = make([]auditlog.Entry, 0, len(added))
	for _, e := range localEntries {
		if added[e.ID] {
			localNew = append(localNew, e)
		}
	}
	serverAge.notSince(localNew)
	serverNew = make([]auditlog.Entry, 0, len(serverEntries))
	for _, e := range serverEntries {
		if !cleared[e.ID] && !serverAge.cleared(e) {
			serverNew = append(serverNew, e)
		}
	}
	return localNew, serverNew
}

func entryTouchesSavedList(e auditlog.Entry) bool {
	for _, c := range e.Changes {
		if isSavedListKey(c.Table, c.ID) {
			return true
		}
	}
	return false
}

// commandIndex indexes audit entries by a canonical digest of their command and changes so
// matching identical commands across two devices runs in O(n) instead of O(n^2).
type commandIndex struct {
	buckets map[[32]byte][]auditlog.Entry
	trans   map[string]map[RecordKey][2]string
	report  bool
}

func newCommandIndex(entries []auditlog.Entry, trans map[string]map[RecordKey][2]string) commandIndex {
	return indexCommands(entries, trans, false)
}

// newReportIndex is an index for telling a person what is lost. A command whose values were cleared, or
// that wrote the first marks ever, does not always say which dates it marked as paid. But when another
// one of the same kind left every record exactly the same, its work is still there and is not named as
// lost. Merging never relies on this.
func newReportIndex(entries []auditlog.Entry, trans map[string]map[RecordKey][2]string) commandIndex {
	return indexCommands(entries, trans, true)
}

func indexCommands(entries []auditlog.Entry, trans map[string]map[RecordKey][2]string, report bool) commandIndex {
	idx := commandIndex{
		buckets: make(map[[32]byte][]auditlog.Entry, len(entries)),
		trans:   trans,
		report:  report,
	}
	for _, e := range entries {
		sig := entrySignature(e, trans[e.ID], report)
		idx.buckets[sig] = append(idx.buckets[sig], e)
	}
	return idx
}

func (idx commandIndex) hasMatch(e auditlog.Entry, eTrans map[RecordKey][2]string) bool {
	_, ok := idx.findMatchID(e, eTrans)
	return ok
}

func (idx commandIndex) findMatchID(e auditlog.Entry, eTrans map[RecordKey][2]string) (string, bool) {
	if len(idx.buckets) == 0 {
		return "", false
	}
	sig := entrySignature(e, eTrans, idx.report)
	for _, cand := range idx.buckets[sig] {
		if sameCommandChanges(cand, e, idx.trans[cand.ID], eTrans, idx.report) {
			return cand.ID, true
		}
	}
	return "", false
}

// entrySignature returns a deterministic SHA-256 digest of an entry's command, action, undone
// targets, and sorted record changes (normalizing timestamp-valued saved lists to their key delta).
// For a report it leaves out what such a list became, see newReportIndex.
func entrySignature(e auditlog.Entry, trans map[RecordKey][2]string, report bool) [32]byte {
	h := sha256.New()
	writeStr := func(s string) {
		var n [8]byte
		binary.LittleEndian.PutUint64(n[:], uint64(len(s)))
		h.Write(n[:])
		h.Write([]byte(s))
	}
	writeStr(e.Command)
	writeStr(e.Action)
	if e.Whole {
		h.Write([]byte{1})
	} else {
		h.Write([]byte{0})
	}
	var undoesLen [8]byte
	binary.LittleEndian.PutUint64(undoesLen[:], uint64(len(e.Undoes)))
	h.Write(undoesLen[:])
	for _, u := range e.Undoes {
		writeStr(u)
	}
	sorted := sortedAuditChanges(e.Changes)
	var chLen [8]byte
	binary.LittleEndian.PutUint64(chLen[:], uint64(len(sorted)))
	h.Write(chLen[:])
	for _, c := range sorted {
		writeStr(c.Table)
		writeStr(c.ID)
		for _, hid := range c.Hidden {
			writeStr(hid)
		}
		h.Write([]byte{0xff})
		if isTimestampSavedList(c.Table, c.ID) {
			if !report {
				writeTimestampListSig(c, trans, writeStr)
			}
			continue
		}
		// Before/After are SHA-256 digests of the full record JSON, so omitting Fields lets a
		// pruned entry (Dropped=true) match its unpruned counterpart on another device.
		writeStr(c.Before)
		writeStr(c.After)
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func writeTimestampListSig(c auditlog.RecordChange, trans map[RecordKey][2]string, writeStr func(string)) {
	rk := RecordKey{Table: c.Table, ID: c.ID}
	before, after := c.Before, c.After
	if delta, ok := trans[rk]; ok {
		before, after = delta[0], delta[1]
	}
	if added, removed, ok := listKeyDelta(before, after); ok {
		writeStr("D")
		for _, k := range added {
			writeStr("+" + k)
		}
		for _, k := range removed {
			writeStr("-" + k)
		}
		return
	}
	writeStr("R")
	writeStr(c.Before)
	writeStr(c.After)
}

func sortedAuditChanges(in auditlog.Changes) auditlog.Changes {
	if len(in) < 2 {
		return in
	}
	already := true
	for i := 1; i < len(in); i++ {
		if cmp.Or(cmp.Compare(in[i-1].Table, in[i].Table), cmp.Compare(in[i-1].ID, in[i].ID)) > 0 {
			already = false
			break
		}
	}
	if already {
		return in
	}
	out := slices.Clone(in)
	slices.SortFunc(out, func(x, y auditlog.RecordChange) int {
		return cmp.Or(cmp.Compare(x.Table, y.Table), cmp.Compare(x.ID, y.ID))
	})
	return out
}

// excludeAlreadyOnLocal drops server audit entries that are not new diverged work because an
// identical command already existed on local prior to localPending under a different entry ID
// (for example when another device kept its own ID for an identical concurrent Pay or PostDue).
//
// An entry that BOTH devices still hold under the same ID (present in onServerIDs) is shared
// history and must never stand for a distinct repeated command made later.
func excludeAlreadyOnLocal(
	serverEntries, allLocalEntries, localPendingEntries []auditlog.Entry,
	onServerIDs map[string]bool,
	localTrans, serverTrans map[string]map[RecordKey][2]string,
) []auditlog.Entry {
	wantCmds := make(map[string]bool, len(serverEntries))
	for _, se := range serverEntries {
		if !se.Whole && len(se.Changes) > 0 {
			wantCmds[se.Command] = true
		}
	}
	if len(wantCmds) == 0 {
		return serverEntries
	}
	pendingIDs := make(map[string]bool, len(localPendingEntries))
	for _, e := range localPendingEntries {
		pendingIDs[e.ID] = true
	}
	undoneLocal, _ := netUndoneMap(allLocalEntries)
	undoneServer, _ := netUndoneMap(serverEntries)
	priorLocalIDs := make(map[string]bool, len(allLocalEntries))
	var candidates []auditlog.Entry
	for _, e := range allLocalEntries {
		if onServerIDs[e.ID] {
			priorLocalIDs[e.ID] = true
			continue
		}
		if pendingIDs[e.ID] || e.Whole || len(e.Changes) == 0 || undoneLocal[e.ID] {
			continue
		}
		priorLocalIDs[e.ID] = true
		if wantCmds[e.Command] {
			candidates = append(candidates, e)
		}
	}
	if len(candidates) == 0 {
		return serverEntries
	}
	idx := newCommandIndex(candidates, localTrans)
	out := make([]auditlog.Entry, 0, len(serverEntries))
	for _, se := range serverEntries {
		if priorLocalIDs[se.ID] || se.Whole || len(se.Changes) == 0 || undoneServer[se.ID] {
			out = append(out, se)
			continue
		}
		if !idx.hasMatch(se, serverTrans[se.ID]) {
			out = append(out, se)
		}
	}
	return out
}

// isTimestampSavedList reports saved-list keys whose values carry per-device wall-clock timestamps
// (so two devices performing the exact same command at slightly different seconds still have
// identical added/removed keys).
func isTimestampSavedList(table, id string) bool {
	if table != valueTable {
		return false
	}
	return id == bills.PaidKey || id == taskSuggestDismissKey || id == ruleSuggestDismissKey
}

// sameCommandChanges reports whether two diverged audit entries represent the exact same command
// making the exact same changes (ignoring audit entry IDs, timestamps, and timestamp-valued list
// entries).
func sameCommandChanges(a, b auditlog.Entry, aTrans, bTrans map[RecordKey][2]string, report bool) bool {
	if !slices.Equal(a.Undoes, b.Undoes) {
		return false
	}
	return sameCommandBody(a, b, aTrans, bTrans, report)
}

func sameUndoChanges(a, b auditlog.Entry, aTrans, bTrans map[RecordKey][2]string, report bool) bool {
	if len(a.Undoes) != 1 || len(b.Undoes) != 1 {
		return false
	}
	return sameCommandBody(a, b, aTrans, bTrans, report)
}

// changesRecords reports whether e changed anything besides lists of time stamps.
func changesRecords(e auditlog.Entry) bool {
	return slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return !isTimestampSavedList(c.Table, c.ID) })
}

func sameCommandBody(a, b auditlog.Entry, aTrans, bTrans map[RecordKey][2]string, report bool) bool {
	if a.Command != b.Command || a.Action != b.Action || a.Whole != b.Whole || len(a.Changes) != len(b.Changes) {
		return false
	}
	ca, cb := sortedAuditChanges(a.Changes), sortedAuditChanges(b.Changes)
	for i := range ca {
		xa, xb := ca[i], cb[i]
		if xa.Table != xb.Table || xa.ID != xb.ID || !slices.Equal(xa.Hidden, xb.Hidden) {
			return false
		}
		if isTimestampSavedList(xa.Table, xa.ID) {
			rk := RecordKey{Table: xa.Table, ID: xa.ID}
			da, okA := aTrans[rk]
			db, okB := bTrans[rk]
			if okA && okB {
				if !sameListKeyDelta(da[0], da[1], db[0], db[1]) {
					return false
				}
				continue
			}
			if report && (!okA || !okB) && changesRecords(a) {
				continue
			}
			if !sameListKeyDelta(xa.Before, xa.After, xb.Before, xb.After) {
				return false
			}
			continue
		}
		if xa.Before != xb.Before || xa.After != xb.After {
			return false
		}
		if !a.Dropped && !b.Dropped && !sameFieldValues(xa.Fields, xb.Fields) {
			return false
		}
	}
	return true
}

// identicalPair records two devices' identical diverged command entries, plus their matching undo
// entries when both devices executed and then undid the same command.
type identicalPair struct {
	local  auditlog.Entry
	server auditlog.Entry
	undo   *[2]auditlog.Entry
}

func sameFieldValues(a, b []auditlog.FieldValues) bool {
	return slices.EqualFunc(a, b, func(x, y auditlog.FieldValues) bool {
		return x.Key == y.Key &&
			bytes.Equal(compactJSON(x.Before), compactJSON(y.Before)) &&
			bytes.Equal(compactJSON(x.After), compactJSON(y.After))
	})
}

// compactJSON removes insignificant whitespace from raw JSON field values so audit entries loaded
// from pretty-printed exports compare equal to entries loaded from compact snapshots.
func compactJSON(raw json.RawMessage) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '"' || bytes.IndexAny(trimmed, " \t\r\n") < 0 {
		return trimmed
	}
	var buf bytes.Buffer
	buf.Grow(len(trimmed))
	if err := json.Compact(&buf, trimmed); err != nil {
		return trimmed
	}
	return buf.Bytes()
}

func listKeyDelta(before, after string) (added, removed []string, ok bool) {
	bm, okB := parseJSONObject(before)
	am, okA := parseJSONObject(after)
	if !okB || !okA {
		return nil, nil, false
	}
	for k := range am {
		if _, existed := bm[k]; !existed {
			added = append(added, k)
		}
	}
	for k := range bm {
		if _, exists := am[k]; !exists {
			removed = append(removed, k)
		}
	}
	slices.Sort(added)
	slices.Sort(removed)
	return added, removed, true
}

func sameListKeyDelta(aBefore, aAfter, bBefore, bAfter string) bool {
	aAdd, aRem, okA := listKeyDelta(aBefore, aAfter)
	bAdd, bRem, okB := listKeyDelta(bBefore, bAfter)
	if !okA || !okB {
		return aBefore == bBefore && aAfter == bAfter
	}
	return slices.Equal(aAdd, bAdd) && slices.Equal(aRem, bRem)
}

// filterIdenticalCommands removes pairs of diverged commands that both devices executed identically
// so they do not act as collisions or hub nodes tying unrelated follow-up edits together. An entry
// undone on only one device is never paired with a live entry on the other (doing so would orphan
// the undo); when both devices executed and undid the same command, the whole command+undo pair
// is matched together.
func filterIdenticalCommands(localInfo, serverInfo *divergedInfo, localTrans, serverTrans map[string]map[RecordKey][2]string) (pairs []identicalPair, localOnlyKeys, serverOnlyKeys map[RecordKey]bool) {
	if len(localInfo.coupled) == 0 || len(serverInfo.coupled) == 0 {
		return nil, nil, nil
	}
	undoneLocal, undoOfLocal := undoneEntryMap(localInfo.coupled)
	undoneServer, undoOfServer := undoneEntryMap(serverInfo.coupled)
	serverBuckets := make(map[[32]byte][]int, len(serverInfo.coupled))
	for j, se := range serverInfo.coupled {
		sig := entrySignature(se, serverTrans[se.ID], false)
		serverBuckets[sig] = append(serverBuckets[sig], j)
	}
	matchedServer := make([]bool, len(serverInfo.coupled))
	matchedLocal := make([]bool, len(localInfo.coupled))
	for i, le := range localInfo.coupled {
		if matchedLocal[i] {
			continue
		}
		leUndone := undoneLocal[le.ID]
		sig := entrySignature(le, localTrans[le.ID], false)
		for _, j := range serverBuckets[sig] {
			if matchedServer[j] || leUndone != undoneServer[serverInfo.coupled[j].ID] {
				continue
			}
			se := serverInfo.coupled[j]
			if !sameCommandChanges(le, se, localTrans[le.ID], serverTrans[se.ID], false) {
				continue
			}
			if !leUndone {
				matchedLocal[i], matchedServer[j] = true, true
				pairs = append(pairs, identicalPair{local: le, server: se})
				break
			}
			luIdx, okL := undoOfLocal[le.ID]
			suIdx, okS := undoOfServer[se.ID]
			if !okL || !okS || matchedLocal[luIdx] || matchedServer[suIdx] {
				continue
			}
			lu, su := localInfo.coupled[luIdx], serverInfo.coupled[suIdx]
			if !sameUndoChanges(lu, su, localTrans[lu.ID], serverTrans[su.ID], false) {
				continue
			}
			matchedLocal[i], matchedServer[j] = true, true
			matchedLocal[luIdx], matchedServer[suIdx] = true, true
			pairs = append(pairs, identicalPair{local: le, server: se, undo: &[2]auditlog.Entry{lu, su}})
			break
		}
	}
	if len(pairs) == 0 {
		return nil, nil, nil
	}
	localOnlyKeys = rebuildUncoupledInfo(localInfo, matchedLocal)
	serverOnlyKeys = rebuildUncoupledInfo(serverInfo, matchedServer)
	return pairs, localOnlyKeys, serverOnlyKeys
}

func rebuildUncoupledInfo(info *divergedInfo, matched []bool) map[RecordKey]bool {
	known := knownRecordTables()
	kept := make([]auditlog.Entry, 0, len(info.coupled))
	keys := make(map[RecordKey]bool, len(info.coupledKeys))
	identKeys := make(map[RecordKey]bool)
	for i, e := range info.coupled {
		if matched[i] {
			for _, c := range e.Changes {
				if known[c.Table] && !isSavedListKey(c.Table, c.ID) {
					identKeys[RecordKey{Table: c.Table, ID: c.ID}] = true
				}
			}
			continue
		}
		kept = append(kept, e)
		keys[RecordKey{Table: auditLogTable, ID: e.ID}] = true
		for _, c := range e.Changes {
			if known[c.Table] && !isSavedListKey(c.Table, c.ID) {
				keys[RecordKey{Table: c.Table, ID: c.ID}] = true
			}
		}
	}
	info.coupled = kept
	info.coupledKeys = keys
	for k := range identKeys {
		if keys[k] || info.descKeys[k] {
			delete(identKeys, k)
		}
	}
	return identKeys
}

// rebuildCoupledEntries replaces info.coupled and recomputes coupledKeys and budgetDescOnly
// without re-scanning the entire audit history.
func rebuildCoupledEntries(info *divergedInfo, coupled []auditlog.Entry) {
	known := knownRecordTables()
	keys := make(map[RecordKey]bool, len(coupled)*2)
	for _, e := range coupled {
		keys[RecordKey{Table: auditLogTable, ID: e.ID}] = true
		for _, c := range e.Changes {
			if known[c.Table] && !isSavedListKey(c.Table, c.ID) {
				keys[RecordKey{Table: c.Table, ID: c.ID}] = true
			}
		}
	}
	info.coupled = coupled
	info.coupledKeys = keys
	info.budgetDescOnly = map[string]bool{}
	for k := range info.descKeys {
		if k.Table == budgetTable && !keys[k] {
			info.budgetDescOnly[k.ID] = true
		}
	}
}
