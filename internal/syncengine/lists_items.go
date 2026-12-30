// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/store"
)

// resolveSavedListItemConflicts marks audit entries on the losing side whose saved-list edit
// collided on the same item (such as the same saved transaction view or transaction template edited
// differently on both devices). Marking those audit entries with the winning side drops them from
// Activity and includes them in wholePlan.dropped so preview, summary, and receiving device agree.
func resolveSavedListItemConflicts(
	choice map[RecordKey]MergePreference,
	localDS, serverDS store.Dataset,
	localPending []store.RecordChange,
	localInfo, serverInfo divergedInfo,
	localTrans, serverTrans map[string]map[RecordKey][2]string,
	prefer MergePreference,
) {
	before := listsBefore(localPending)
	losingEntries := serverInfo.coupled
	losingTrans := serverTrans
	if prefer == PreferServer {
		losingEntries = localInfo.coupled
		losingTrans = localTrans
	}
	if len(losingEntries) == 0 {
		return
	}
	for _, spec := range savedListSpecs {
		if spec.kind != listKindMapItems && spec.kind != listKindTemplates {
			continue
		}
		rk := RecordKey{Table: spec.table, ID: spec.key}
		mine := datasetValue(localDS, spec.table, spec.key)
		theirs := datasetValue(serverDS, spec.table, spec.key)
		if mine == theirs {
			continue
		}
		was, changed := before[rk]
		hasBefore := len(localPending) > 0 && changed
		collidingIDs := collidingSavedListItemIDs(spec, was, mine, theirs, hasBefore)
		if len(collidingIDs) == 0 {
			continue
		}
		for _, e := range losingEntries {
			if !entryOnlyTouchesKey(e, rk) {
				continue
			}
			delta, ok := losingTrans[e.ID][rk]
			if !ok {
				continue
			}
			if touchesAnyItemID(spec, delta[0], delta[1], collidingIDs) {
				choice[RecordKey{Table: auditLogTable, ID: e.ID}] = prefer
			}
		}
	}
}

func entryOnlyTouchesKey(e auditlog.Entry, rk RecordKey) bool {
	if len(e.Changes) == 0 {
		return false
	}
	for _, c := range e.Changes {
		if c.Table != rk.Table || c.ID != rk.ID {
			return false
		}
	}
	return true
}

func collidingSavedListItemIDs(spec savedListSpec, before, local, remote string, hasBefore bool) map[string]bool {
	switch spec.kind {
	case listKindMapItems:
		return collidingMapItemIDs(spec.key == savedTxnViewsKey, before, local, remote, hasBefore)
	case listKindTemplates:
		return collidingTemplateItemIDs(before, local, remote, hasBefore)
	default:
		return nil
	}
}

func collidingMapItemIDs(checkViewNames bool, before, local, remote string, hasBefore bool) map[string]bool {
	bMap, okB := parseJSONObject(before)
	lMap, okL := parseJSONObject(local)
	rMap, okR := parseJSONObject(remote)
	if !okB || !okL || !okR {
		return nil
	}
	keys := make(map[string]struct{}, len(bMap)+len(lMap)+len(rMap))
	for k := range bMap {
		keys[k] = struct{}{}
	}
	for k := range lMap {
		keys[k] = struct{}{}
	}
	for k := range rMap {
		keys[k] = struct{}{}
	}
	var out map[string]bool
	add := func(id string) {
		if out == nil {
			out = map[string]bool{}
		}
		out[id] = true
	}
	for k := range keys {
		bv, inB := bMap[k]
		lv, inL := lMap[k]
		rv, inR := rMap[k]
		switch {
		case inL == inR && (!inL || sameJSONRaw(lv, rv)):
		case hasBefore && inL == inB && (!inL || sameJSONRaw(lv, bv)):
		case hasBefore && inR == inB && (!inR || sameJSONRaw(rv, bv)):
		case !hasBefore && inL != inR:
		default:
			add(k)
		}
	}
	if checkViewNames {
		localAdded := map[string]string{}
		for id, raw := range lMap {
			if _, existed := bMap[id]; existed {
				continue
			}
			if _, onR := rMap[id]; onR {
				continue
			}
			if name := savedViewName(raw); name != "" {
				localAdded[strings.ToLower(strings.TrimSpace(name))] = id
			}
		}
		for id, raw := range rMap {
			if _, existed := bMap[id]; existed {
				continue
			}
			if _, onL := lMap[id]; onL {
				continue
			}
			if name := savedViewName(raw); name != "" {
				if localID, clash := localAdded[strings.ToLower(strings.TrimSpace(name))]; clash {
					add(localID)
					add(id)
				}
			}
		}
	}
	return out
}

func collidingTemplateItemIDs(before, local, remote string, hasBefore bool) map[string]bool {
	_, bMap, okB := parseTemplateItems(before)
	_, lMap, okL := parseTemplateItems(local)
	_, rMap, okR := parseTemplateItems(remote)
	if !okB || !okL || !okR {
		return nil
	}
	keys := make(map[string]struct{}, len(bMap)+len(lMap)+len(rMap))
	for k := range bMap {
		keys[k] = struct{}{}
	}
	for k := range lMap {
		keys[k] = struct{}{}
	}
	for k := range rMap {
		keys[k] = struct{}{}
	}
	var out map[string]bool
	for k := range keys {
		bv, inB := bMap[k]
		lv, inL := lMap[k]
		rv, inR := rMap[k]
		switch {
		case inL == inR && (!inL || sameJSONRaw(lv, rv)):
		case hasBefore && inL == inB && (!inL || sameJSONRaw(lv, bv)):
		case hasBefore && inR == inB && (!inR || sameJSONRaw(rv, bv)):
		case !hasBefore && inL != inR:
		default:
			if out == nil {
				out = map[string]bool{}
			}
			out[k] = true
		}
	}
	return out
}

func touchesAnyItemID(spec savedListSpec, before, after string, targets map[string]bool) bool {
	var bMap, aMap map[string]json.RawMessage
	var okB, okA bool
	switch spec.kind {
	case listKindMapItems:
		bMap, okB = parseJSONObject(before)
		aMap, okA = parseJSONObject(after)
	case listKindTemplates:
		_, bMap, okB = parseTemplateItems(before)
		_, aMap, okA = parseTemplateItems(after)
	default:
		return false
	}
	if !okB || !okA {
		return false
	}
	for id := range targets {
		bv, inB := bMap[id]
		av, inA := aMap[id]
		if inB != inA || (inB && !sameJSONRaw(bv, av)) {
			return true
		}
	}
	return false
}

func isUpkeepKey(table, id string) bool {
	return table == auditLogTable && (strings.HasPrefix(id, joinPrefix) || strings.HasPrefix(id, repairPrefix))
}

// reconcileUpkeepKey resolves two concurrent entries of joined lists or of a repair with the same ID and
// identical joined-list changes (differing only in timestamp) by keeping the earlier timestamp.
func reconcileUpkeepKey(
	rk RecordKey,
	lc, rc store.RecordChange,
	handled map[RecordKey]bool,
	apply *[]store.RecordChange,
	rewrite map[RecordKey]*store.RecordChange,
) bool {
	var le, re auditlog.Entry
	if len(lc.After) == 0 || len(rc.After) == 0 || json.Unmarshal(lc.After, &le) != nil || json.Unmarshal(rc.After, &re) != nil {
		return false
	}
	if !IsUpkeep(le.Command) || le.Command != re.Command || le.ID != re.ID || !sameSyncJoinChanges(le.Changes, re.Changes) {
		return false
	}
	handled[rk] = true
	if bytes.Equal(lc.After, rc.After) {
		rewrite[rk] = nil
		return true
	}
	if re.At.Before(le.At) {
		*apply = append(*apply, store.RecordChange{Table: rk.Table, ID: rk.ID, Before: lc.After, After: rc.After})
		rewrite[rk] = nil
		return true
	}
	ch := store.RecordChange{Table: rk.Table, ID: rk.ID, Before: rc.After, After: lc.After}
	rewrite[rk] = &ch
	return true
}

func sameSyncJoinChanges(a, b auditlog.Changes) bool {
	if len(a) != len(b) {
		return false
	}
	sa, sb := sortedAuditChanges(a), sortedAuditChanges(b)
	return slices.EqualFunc(sa, sb, func(x, y auditlog.RecordChange) bool {
		return x.Table == y.Table && x.ID == y.ID && x.After == y.After
	})
}

// SameSavedListValue reports whether two saved-value strings represent the same household state,
// ignoring per-device timestamps in timestamp-valued lists (paid bills and dismissed suggestions).
func SameSavedListValue(table, key, a, b string) bool {
	if a == b {
		return true
	}
	spec, ok := findSavedListSpec(table, key)
	if !ok {
		return false
	}
	return sameSavedListSemantically(spec, a, b)
}

// reconcileIdenticalAndAutoMergeable resolves collisions without a conflict when every colliding
// key is either an auto-mergeable value (alerts, saved lists, sync.join) or produced the exact
// same final record bytes on both devices (e.g. both devices auto-posted the same due bills).
// Redundant local audit entries whose whole record set is already identically present in remote
// are dropped so Activity and totals stay exact.
func reconcileIdenticalAndAutoMergeable(
	localPending, remoteChanges []store.RecordChange,
	colliding map[RecordKey]struct{},
) (apply []store.RecordChange, rewrite map[RecordKey]*store.RecordChange, remaining []RecordKey, handled bool, err error) {
	if allAutoMergeableKeys(colliding) {
		a, rw, rem, err := reconcileAutoMergeableChanges(localPending, remoteChanges, colliding)
		return a, rw, rem, true, err
	}
	localMap := make(map[RecordKey]store.RecordChange, len(localPending))
	for _, c := range store.CoalesceChanges(localPending) {
		localMap[RecordKey{Table: c.Table, ID: c.ID}] = c
	}
	remoteMap := make(map[RecordKey]store.RecordChange, len(remoteChanges))
	for _, c := range store.CoalesceChanges(remoteChanges) {
		remoteMap[RecordKey{Table: c.Table, ID: c.ID}] = c
	}
	autoSet := make(map[RecordKey]struct{})
	identical := make(map[RecordKey]bool)
	for k := range colliding {
		if isAutoMergeableKey(k.Table, k.ID) {
			autoSet[k] = struct{}{}
			continue
		}
		lc, okL := localMap[k]
		rc, okR := remoteMap[k]
		if !okL || !okR || !sameOptionalJSON(lc.After, rc.After) {
			return nil, nil, nil, false, nil
		}
		identical[k] = true
	}
	dropLocalAudits, ok := redundantLocalAudits(localMap, remoteMap, identical, autoSet)
	if !ok {
		return nil, nil, nil, false, nil
	}

	rewrite = make(map[RecordKey]*store.RecordChange, len(identical)+len(dropLocalAudits))
	var baseApply []store.RecordChange
	if len(autoSet) > 0 {
		var autoRem []RecordKey
		baseApply, rewrite, autoRem, err = reconcileAutoMergeableChanges(localPending, remoteChanges, autoSet)
		if err != nil || len(autoRem) > 0 {
			return nil, nil, autoRem, true, err
		}
		if rewrite == nil {
			rewrite = make(map[RecordKey]*store.RecordChange)
		}
	} else {
		baseApply = remoteChanges
	}

	apply = make([]store.RecordChange, 0, len(baseApply)+len(dropLocalAudits))
	for _, c := range baseApply {
		if identical[RecordKey{Table: c.Table, ID: c.ID}] {
			continue
		}
		apply = append(apply, c)
	}
	for k := range identical {
		rewrite[k] = nil
	}
	for _, id := range dropLocalAudits {
		rk := RecordKey{Table: auditLogTable, ID: id}
		// Leave Before nil so ChangesForHere distinguishes local dedup cleanup from inbound TrimHistory deletes.
		apply = append(apply, store.RecordChange{Table: auditLogTable, ID: id, After: nil})
		rewrite[rk] = nil
	}
	return apply, rewrite, nil, true, nil
}

func sameOptionalJSON(a, b json.RawMessage) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	return sameJSONRaw(a, b)
}

// redundantLocalAudits returns local audit entry IDs whose entire change set is already matched
// identically by remote records (for example both devices ran recurring.postDue for the same due
// dates). It returns ok=false if any colliding command also touched non-identical records or
// involves an undo chain, forcing a normal conflict instead.
func redundantLocalAudits(
	localMap, remoteMap map[RecordKey]store.RecordChange,
	identical map[RecordKey]bool,
	autoSet map[RecordKey]struct{},
) ([]string, bool) {
	localAudits, localUndone := parseAddedAudits(localMap)
	remoteAudits, remoteUndone := parseAddedAudits(remoteMap)
	known := knownRecordTables()

	checkSide := func(entries []auditlog.Entry, undone map[string]bool) ([]string, bool) {
		var touched []string
		for _, e := range entries {
			if e.Whole || nonCoupledCommand(e.Command) {
				continue
			}
			hitsIdentical := false
			for _, c := range e.Changes {
				if identical[RecordKey{Table: c.Table, ID: c.ID}] {
					hitsIdentical = true
					break
				}
			}
			if !hitsIdentical {
				continue
			}
			if len(e.Undoes) > 0 || undone[e.ID] {
				return nil, false
			}
			byApp := workedOutChanges(e)
			for _, c := range e.Changes {
				rk := RecordKey{Table: c.Table, ID: c.ID}
				if !known[c.Table] || byApp[rk] != 0 {
					continue
				}
				if _, isAuto := autoSet[rk]; isAuto {
					continue
				}
				if !identical[rk] {
					return nil, false
				}
			}
			touched = append(touched, e.ID)
		}
		return touched, true
	}

	dropLocal, okL := checkSide(localAudits, localUndone)
	if !okL {
		return nil, false
	}
	if _, okR := checkSide(remoteAudits, remoteUndone); !okR {
		return nil, false
	}
	slices.Sort(dropLocal)
	return dropLocal, true
}

func parseAddedAudits(byKey map[RecordKey]store.RecordChange) ([]auditlog.Entry, map[string]bool) {
	var out []auditlog.Entry
	undone := map[string]bool{}
	for k, c := range byKey {
		if k.Table != auditLogTable || c.Before != nil || len(c.After) == 0 {
			continue
		}
		var e auditlog.Entry
		if json.Unmarshal(c.After, &e) != nil {
			continue
		}
		out = append(out, e)
		for _, u := range e.Undoes {
			undone[u] = true
		}
	}
	return out, undone
}

// SavedListLostAnyItem reports whether (table, key) is a per-item saved list and whether any item
// from before disappeared or changed value in after. For timestamp-valued lists (paid bills and
// dismissed suggestions), differing timestamps for the same keys do not count as a loss.
func SavedListLostAnyItem(table, key, before, after string) (isList, lost bool) {
	spec, ok := findSavedListSpec(table, key)
	if !ok {
		return false, false
	}
	if before == "" || before == "{}" || before == after {
		return true, false
	}
	if after == "" {
		return true, true
	}
	switch spec.kind {
	case listKindTimestamps:
		bm, okB := parseJSONObject(before)
		am, okA := parseJSONObject(after)
		if !okB || !okA {
			return true, true
		}
		for k := range bm {
			if _, ok := am[k]; !ok {
				return true, true
			}
		}
		return true, false
	case listKindFlat:
		if isTimestampSavedList(table, key) {
			bm, okB := parseJSONObject(before)
			am, okA := parseJSONObject(after)
			if !okB || !okA {
				return true, true
			}
			for k := range bm {
				if _, ok := am[k]; !ok {
					return true, true
				}
			}
			return true, false
		}
		var bE, aE entries
		if !bE.read(before) || !aE.read(after) {
			return true, true
		}
		for k := range bE.values {
			if _, ok := aE.values[k]; !ok {
				return true, true
			}
		}
		return true, false
	case listKindMapItems:
		bm, okB := parseJSONObject(before)
		am, okA := parseJSONObject(after)
		if !okB || !okA {
			return true, true
		}
		for k, bv := range bm {
			if av, ok := am[k]; !ok || !sameJSONRaw(bv, av) {
				return true, true
			}
		}
		return true, false
	case listKindTemplates:
		_, bm, okB := parseTemplateItems(before)
		_, am, okA := parseTemplateItems(after)
		if !okB || !okA {
			return true, true
		}
		for k, bv := range bm {
			if av, ok := am[k]; !ok || !sameJSONRaw(bv, av) {
				return true, true
			}
		}
		return true, false
	default:
		return true, true
	}
}

// takeOffRemoved takes out of the lists of one side what the commands of the other side that stay took
// off theirs. Without the changes since both had the same, an item that only one side has could be new
// there or gone here. The history of the other side tells when it is gone: the mark of a payment that
// was undone goes together with the payment. Waiting changes that were sent again do not always tell:
// they can begin at a server without a payment that another device brought back later. An undo whose values
// were cleared still names the due dates whose bookings it took away.
func takeOffRemoved(
	ds *store.Dataset, other store.Dataset,
	commands []auditlog.Entry, trans map[string]map[RecordKey][2]string,
	choice map[RecordKey]MergePreference, side MergePreference, adjusted *map[RecordKey]bool,
) {
	removed := map[RecordKey]map[string]bool{}
	paid := RecordKey{Table: valueTable, ID: bills.PaidKey}
	for _, e := range commands {
		if choice[RecordKey{Table: auditLogTable, ID: e.ID}] != side {
			continue
		}
		if _, known := trans[e.ID][paid]; !known && slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.Table == paid.Table && c.ID == paid.ID }) {
			marks, _ := parseJSONObject(datasetValue(*ds, paid.Table, paid.ID))
			for mark := range marksOfBookings(e, marks, auditlog.RecordChange.Removed) {
				if removed[paid] == nil {
					removed[paid] = map[string]bool{}
				}
				removed[paid][mark] = true
			}
		}
		for rk, delta := range trans[e.ID] {
			before, okB := parseJSONObject(delta[0])
			after, okA := parseJSONObject(delta[1])
			if !okB || !okA {
				continue
			}
			for item := range before {
				if _, stayed := after[item]; !stayed {
					if removed[rk] == nil {
						removed[rk] = map[string]bool{}
					}
					removed[rk][item] = true
				}
			}
		}
	}
	for _, rk := range sortedKeys(removed) {
		mine, okM := parseJSONObject(datasetValue(*ds, rk.Table, rk.ID))
		theirs, okT := parseJSONObject(datasetValue(other, rk.Table, rk.ID))
		if !okM || !okT {
			continue
		}
		had := len(mine)
		for item := range removed[rk] {
			if _, there := theirs[item]; !there { // it may have been put back since
				delete(mine, item)
			}
		}
		if len(mine) == had {
			continue
		}
		raw, err := json.Marshal(mine)
		if err != nil {
			continue // values that were read as JSON can be written as JSON
		}
		ds.KV, ds.SettingsKV = maps.Clone(ds.KV), maps.Clone(ds.SettingsKV)
		setDatasetValue(ds, rk.Table, rk.ID, string(raw))
		if *adjusted == nil {
			*adjusted = map[RecordKey]bool{}
		}
		(*adjusted)[rk] = true
	}
}

// leftByLosers returns, for takeBackFromBefore, what losing commands of this device leave in its lists: those
// that another device's choice took away before, which stay away, and those that wait and undo each other.
// None of that is a change of this device, also when its waiting list begins with what the server had. It
// comes before the losing commands that are taken out of the lists.
func leftByLosers(stale, waiting []auditlog.Entry, trans map[string]map[RecordKey][2]string, choice map[RecordKey]MergePreference) (steps []map[RecordKey][2]string) {
	side := func(e auditlog.Entry) MergePreference { return choice[RecordKey{Table: auditLogTable, ID: e.ID}] }
	inOrder := func(a, b auditlog.Entry) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.ID, b.ID)) }
	left := slices.DeleteFunc(slices.Clone(stale), func(e auditlog.Entry) bool { return side(e) == PreferLocal })
	slices.SortFunc(left, inOrder)
	lost := slices.DeleteFunc(slices.Clone(waiting), func(e auditlog.Entry) bool { return side(e) != PreferServer })
	slices.SortFunc(lost, inOrder)
	alone := map[string]bool{}
	for _, e := range withoutUndonePairs(slices.Clone(lost)) {
		alone[e.ID] = true
	}
	for _, e := range slices.Concat(left, slices.DeleteFunc(lost, func(e auditlog.Entry) bool { return alone[e.ID] })) {
		again := map[RecordKey][2]string{}
		for rk, delta := range trans[e.ID] {
			again[rk] = [2]string{delta[1], delta[0]}
		}
		steps = append(steps, again)
	}
	return steps
}

// takenOffByBoth returns, for takeBackFromBefore, what the same command took off the lists on both
// devices. That is over and done on both. When one of them put the item on its list again, such as the
// mark of a bill that was undone twice and paid once more, it is new and not something the other removed.
func takenOffByBoth(pairs []identicalPair, trans map[string]map[RecordKey][2]string) (steps []map[RecordKey][2]string) {
	add := func(e auditlog.Entry) {
		for rk, delta := range trans[e.ID] {
			before, okB := parseJSONObject(delta[0])
			after, okA := parseJSONObject(delta[1])
			if !okB || !okA {
				continue
			}
			for item := range before {
				if _, stayed := after[item]; !stayed {
					steps = append(steps, map[RecordKey][2]string{rk: {delta[1], delta[0]}})
					break
				}
			}
		}
	}
	for _, p := range pairs {
		add(p.local)
		if p.undo != nil {
			add(p.undo[0])
		}
	}
	return steps
}
