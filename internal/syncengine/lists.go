// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/savedtxnview"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
)

const (
	valueTable        = "appkv"
	settingValueTable = "settingskv"

	savedTxnViewsKey      = "cashflux:saved-txn-views"
	taskSuggestDismissKey = "cashflux:tasksuggest:dismissed"
	ruleSuggestDismissKey = "cashflux:rulesuggest:dismissed"
)

type listKind int

const (
	listKindFlat       listKind = iota // JSON array of strings or flat JSON object (paid bills, refused bill matches, declined cards)
	listKindMapItems                   // JSON object of id -> item JSON where same item edited differently is a conflict
	listKindTemplates                  // JSON {"items": [{id: ...}, ...]} merged by id where same id edited differently is a conflict
	listKindTimestamps                 // JSON map[string]int64 taking max timestamp on shared keys
)

type savedListSpec struct {
	table string
	key   string
	kind  listKind
}

// Most saved values are one choice, and a merge takes one device's version of it. These hold a list of
// things that people decided one by one (paid bills, refused matches, saved views, transaction templates,
// and dismissed suggestions) and are merged item by item.
var savedListSpecs = []savedListSpec{
	{table: valueTable, key: bills.PaidKey, kind: listKindFlat},
	{table: valueTable, key: billmatch.RefusedKey, kind: listKindFlat},
	{table: valueTable, key: bills.CardDeclinedKey, kind: listKindFlat},
	{table: settingValueTable, key: savedTxnViewsKey, kind: listKindMapItems},
	{table: valueTable, key: txntemplate.Key, kind: listKindTemplates},
	{table: valueTable, key: taskSuggestDismissKey, kind: listKindTimestamps},
	{table: valueTable, key: ruleSuggestDismissKey, kind: listKindTimestamps},
	{table: valueTable, key: categoryMergesKey, kind: listKindFlat},
}

func findSavedListSpec(table, id string) (savedListSpec, bool) {
	for _, spec := range savedListSpecs {
		if spec.table == table && spec.key == id {
			return spec, true
		}
	}
	return savedListSpec{}, false
}

func isSavedListKey(table, id string) bool {
	_, ok := findSavedListSpec(table, id)
	return ok
}

func isAutoMergeableKey(table, id string) bool {
	return isAlertKey(table, id) || isSavedListKey(table, id) || isUpkeepKey(table, id) || table == conversationTable
}

// IsAlertKey reports whether (table, id) is an alert value that sync always joins without loss.
func IsAlertKey(table, id string) bool { return isAlertKey(table, id) }

// IsJoinedWithoutLoss reports whether (table, id) will be joined by Combine both without losing
// any item from either device (alerts, flat lists, timestamp maps, or item lists with no
// colliding item edits).
func IsJoinedWithoutLoss(table, id string, pending []store.RecordChange, localDS, serverDS store.Dataset) bool {
	if isAlertKey(table, id) {
		return true
	}
	spec, ok := findSavedListSpec(table, id)
	if !ok {
		return false
	}
	if spec.kind == listKindFlat || spec.kind == listKindTimestamps {
		return true
	}
	before := listsBefore(pending)
	was, changed := before[RecordKey{Table: table, ID: id}]
	hasBefore := len(pending) > 0 && changed
	mine := datasetValue(localDS, table, id)
	theirs := datasetValue(serverDS, table, id)
	_, itemConflict, mergedOK, err := mergeSavedList(spec, was, mine, theirs, hasBefore, PreferLocal)
	return err == nil && mergedOK && !itemConflict
}

func allAutoMergeableKeys(keys map[RecordKey]struct{}) bool {
	if len(keys) == 0 {
		return false
	}
	for k := range keys {
		if !isAutoMergeableKey(k.Table, k.ID) {
			return false
		}
	}
	return true
}

// keepLists puts into merged what both devices added to these lists, without what one of them took off.
// pending are the changes of this device since both had the same; without any, nobody knows what was taken off.
// adjusted marks lists whose inputs were rolled back because a losing command touched them, so they are
// always rewritten into merged even when the two sides now match or localPending did not touch the list.
func keepLists(merged *store.Dataset, pending []store.RecordChange, local, server store.Dataset, adjusted map[RecordKey]bool, takenBack []map[RecordKey][2]string, prefer MergePreference) error {
	before := listsBefore(pending)
	takeBackFromBefore(before, takenBack)
	hasBefore := len(pending) > 0
	var joined []joinedList
	for _, spec := range savedListSpecs {
		rk := RecordKey{Table: spec.table, ID: spec.key}
		mine := datasetValue(local, spec.table, spec.key)
		theirs := datasetValue(server, spec.table, spec.key)
		was, changed := before[rk]
		wasAdjusted := adjusted[rk]
		if !wasAdjusted && mine == theirs {
			continue
		}
		if hasBefore && !changed {
			// This device did not touch the list, or it put back what it changed. The replay writes a list
			// that was put back over the one of the server, with everything that is new there. Take the
			// server's, which also keeps old items of this device from bringing back dropped commands.
			if theirs == "" {
				deleteDatasetValue(merged, spec.table, spec.key)
			} else {
				setDatasetValue(merged, spec.table, spec.key, theirs)
			}
			continue
		}
		if wasAdjusted && mine == "" && theirs == "" {
			deleteDatasetValue(merged, spec.table, spec.key)
			continue
		}
		useBefore := hasBefore && changed
		both, _, ok, err := mergeSavedList(spec, was, mine, theirs, useBefore, prefer)
		if err != nil {
			return err
		}
		if !ok {
			continue // one that cannot be read is left as the merge has it
		}
		if both == "" {
			deleteDatasetValue(merged, spec.table, spec.key)
			continue
		}
		setDatasetValue(merged, spec.table, spec.key, both)
		if !sameSavedListSemantically(spec, both, mine) && !sameSavedListSemantically(spec, both, theirs) {
			afterRaw, mErr := marshalKVString(both)
			if mErr != nil {
				return mErr
			}
			var beforeRaw json.RawMessage
			if useBefore && was != "" {
				if beforeRaw, mErr = marshalKVString(was); mErr != nil {
					return mErr
				}
			}
			joined = append(joined, joinedList{table: spec.table, id: spec.key, beforeRaw: beforeRaw, afterRaw: afterRaw})
		}
	}
	if len(joined) > 0 {
		entry, _, err := buildListJoinEntry(joined, maxAuditEntryTime(merged.AuditEntries))
		if err != nil {
			return err
		}
		if idx := slices.IndexFunc(merged.AuditEntries, func(e auditlog.Entry) bool { return e.ID == entry.ID }); idx < 0 {
			merged.AuditEntries = append(merged.AuditEntries, entry)
		} else if entry.At.Before(merged.AuditEntries[idx].At) {
			merged.AuditEntries[idx] = entry
		}
	}
	return nil
}

// takeBackFromBefore takes the losing commands of both sides out of the lists that the waiting changes
// start from. A waiting change that was sent again after a sync starts from the list of the server,
// which has the commands of the server and can have the same marks as this device. Without this, what was
// taken back would look like something that one side removed, and the same mark of the other would go too.
func takeBackFromBefore(before map[RecordKey]string, takenBack []map[RecordKey][2]string) {
	for _, byKey := range takenBack {
		for rk, delta := range byKey {
			spec, ok := findSavedListSpec(rk.Table, rk.ID)
			was, waiting := before[rk]
			if !ok || !waiting {
				continue
			}
			if back, ok := rollbackSavedListDelta(spec, was, delta[0], delta[1]); ok {
				before[rk] = back
			}
		}
	}
}

func deleteDatasetValue(ds *store.Dataset, table, key string) {
	if table == settingValueTable {
		delete(ds.SettingsKV, key)
		return
	}
	delete(ds.KV, key)
}

// reconstructSideListTransitions recovers the exact (before, after) raw KV strings for every
// saved-list change inside a device's audit entries by walking backwards from sideDS's final values.
func reconstructSideListTransitions(entries []auditlog.Entry, sideDS store.Dataset) map[string]map[RecordKey][2]string {
	if len(entries) == 0 {
		return nil
	}
	ordered := slices.Clone(entries)
	slices.SortStableFunc(ordered, func(a, b auditlog.Entry) int {
		if a.Later(b) {
			return 1
		}
		if b.Later(a) {
			return -1
		}
		return cmp.Compare(a.ID, b.ID)
	})

	cur := make(map[RecordKey]string, len(savedListSpecs))
	for _, spec := range savedListSpecs {
		rk := RecordKey{Table: spec.table, ID: spec.key}
		cur[rk] = datasetValue(sideDS, spec.table, spec.key)
	}

	out := make(map[string]map[RecordKey][2]string)
	for i := len(ordered) - 1; i >= 0; i-- {
		e := ordered[i]
		if IsUpkeep(e.Command) {
			continue
		}
		for _, c := range e.Changes {
			spec, isList := findSavedListSpec(c.Table, c.ID)
			if !isList {
				continue
			}
			rk := RecordKey{Table: c.Table, ID: c.ID}
			var beforeVal, afterVal string
			var nextCur string
			switch {
			case len(c.Fields) > 0 && c.Fields[0].Key == "":
				if e.Dropped {
					continue // the values were cleared; their empty places are not an empty list
				}
				bStr, okB := rawToString(c.Fields[0].Before)
				aStr, okA := rawToString(c.Fields[0].After)
				if !okB || !okA {
					continue
				}
				beforeVal, afterVal, nextCur = bStr, aStr, bStr
				// The current list may hold items added concurrently by another device and joined
				// later; roll back only this entry's delta so earlier entries still find their items.
				if back, ok := rollbackSavedListDelta(spec, cur[rk], bStr, aStr); ok {
					nextCur = back
				}
			case c.After == "" && len(c.Record) > 0:
				bStr, okB := rawToString(c.Record)
				if !okB {
					continue
				}
				beforeVal, afterVal, nextCur = bStr, "", bStr
				if back, ok := rollbackSavedListDelta(spec, cur[rk], bStr, ""); ok {
					nextCur = back
				}
			case c.Before == "" && c.After != "":
				matched, remaining, ok := matchAddedSavedList(spec, cur[rk], c.After)
				if !ok && spec.key == bills.PaidKey {
					matched, remaining, ok = matchBookedMarks(e, cur[rk], c.After)
				}
				if !ok {
					continue
				}
				beforeVal, afterVal, nextCur = "", matched, remaining
			default:
				continue
			}
			if out[e.ID] == nil {
				out[e.ID] = make(map[RecordKey][2]string)
			}
			out[e.ID][rk] = [2]string{beforeVal, afterVal}
			cur[rk] = nextCur
		}
	}
	return out
}

// matchAddedSavedList recovers the exact KV value written by an Added() audit change (where Before
// was empty so Fields were not recorded), even when two devices independently added the first item
// to the same saved list and their values were later joined together. It verifies candidates
// against the exact plainRecordCheck hash stored in wantHash.
func matchAddedSavedList(spec savedListSpec, current, wantHash string) (matched, remaining string, ok bool) {
	if current == "" {
		return "", "", false
	}
	hashOf := func(val string) string {
		raw, err := marshalKVString(val)
		if err != nil {
			return ""
		}
		return plainRecordCheck(raw)
	}
	if hashOf(current) == wantHash {
		return current, "", true
	}
	switch spec.kind {
	case listKindFlat:
		var curE entries
		if !curE.read(current) {
			return "", current, false
		}
		if curE.object {
			return matchAddedObjectItem(current, wantHash, hashOf)
		}
		for i, k := range curE.keys {
			cand, err := json.Marshal([]string{k})
			if err != nil {
				continue
			}
			if hashOf(string(cand)) == wantHash {
				rest := append(slices.Clone(curE.keys[:i]), curE.keys[i+1:]...)
				if len(rest) == 0 {
					return string(cand), "", true
				}
				remRaw, _ := json.Marshal(rest)
				return string(cand), string(remRaw), true
			}
		}
	case listKindMapItems, listKindTimestamps:
		return matchAddedObjectItem(current, wantHash, hashOf)
	case listKindTemplates:
		order, byID, parsed := parseTemplateItems(current)
		if !parsed {
			return "", current, false
		}
		for _, id := range order {
			cand, err := json.Marshal(struct {
				Items []json.RawMessage `json:"items"`
			}{Items: []json.RawMessage{byID[id]}})
			if err != nil {
				continue
			}
			if hashOf(string(cand)) == wantHash {
				var rest []json.RawMessage
				for _, oid := range order {
					if oid != id {
						rest = append(rest, byID[oid])
					}
				}
				if len(rest) == 0 {
					return string(cand), "", true
				}
				remRaw, _ := json.Marshal(struct {
					Items []json.RawMessage `json:"items"`
				}{Items: rest})
				return string(cand), string(remRaw), true
			}
		}
	}
	return "", current, false
}

func matchAddedObjectItem(current, wantHash string, hashOf func(string) string) (matched, remaining string, ok bool) {
	curM, parsed := parseJSONObject(current)
	if !parsed {
		return "", current, false
	}
	for _, k := range slices.Sorted(maps.Keys(curM)) {
		candRaw, err := json.Marshal(map[string]json.RawMessage{k: curM[k]})
		if err != nil {
			continue
		}
		if hashOf(string(candRaw)) == wantHash {
			rest := maps.Clone(curM)
			delete(rest, k)
			if len(rest) == 0 {
				return string(candRaw), "", true
			}
			remRaw, _ := json.Marshal(rest)
			return string(candRaw), string(remRaw), true
		}
	}
	// Multi-bill first-ever PostDue writes several keys with the same timestamp in one commit;
	// check equal-value groups against the exact SHA-256 record hash.
	byVal := make(map[string][]string)
	for _, k := range slices.Sorted(maps.Keys(curM)) {
		v := string(compactJSON(curM[k]))
		byVal[v] = append(byVal[v], k)
	}
	for _, v := range slices.Sorted(maps.Keys(byVal)) {
		ks := byVal[v]
		if len(ks) < 2 {
			continue
		}
		cand := make(map[string]json.RawMessage, len(ks))
		for _, k := range ks {
			cand[k] = curM[k]
		}
		candRaw, err := json.Marshal(cand)
		if err != nil {
			continue
		}
		if hashOf(string(candRaw)) == wantHash {
			rest := maps.Clone(curM)
			for _, k := range ks {
				delete(rest, k)
			}
			if len(rest) == 0 {
				return string(candRaw), "", true
			}
			remRaw, _ := json.Marshal(rest)
			return string(candRaw), string(remRaw), true
		}
	}
	return "", current, false
}

// matchBookedMarks recovers the first paid marks of a household when one command booked several bills. Each
// booking is a record of its own in the same entry, so the entry says which due dates it marked. A bill
// that was booked on its day has the time of the command as its mark, and the list can have the time of
// another device for it since. The hash proves that these are exactly the marks that were written.
func matchBookedMarks(e auditlog.Entry, current, wantHash string) (matched, remaining string, ok bool) {
	marks, parsed := parseJSONObject(current)
	if !parsed {
		return "", current, false
	}
	rest := maps.Clone(marks)
	asListed, asBooked := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	for key, due := range marksOfBookings(e, marks, auditlog.RecordChange.Added) {
		delete(rest, key)
		asListed[key], asBooked[key] = marks[key], marks[key]
		if bills.PaidAt(e.At, due).Equal(e.At) {
			asBooked[key] = json.RawMessage(strconv.FormatInt(e.At.Unix(), 10))
		}
	}
	for _, own := range []map[string]json.RawMessage{asListed, asBooked} {
		raw, err := json.Marshal(own)
		if err != nil {
			continue
		}
		if value, err := marshalKVString(string(raw)); err != nil || plainRecordCheck(value) != wantHash {
			continue
		}
		if len(rest) == 0 {
			return string(raw), "", true
		}
		restRaw, err := json.Marshal(rest)
		return string(raw), string(restRaw), err == nil
	}
	return "", current, false
}

// marksOfBookings gives the paid marks, with their due dates, of the bookings that a command added or removed.
// Each booking is a record of its own that names the bill and the due date, also when the values of the
// command were cleared.
func marksOfBookings(e auditlog.Entry, marks map[string]json.RawMessage, did func(auditlog.RecordChange) bool) map[string]time.Time {
	booked := make(map[string]bool, len(e.Changes))
	for _, c := range e.Changes {
		if c.Table == valueTable && did(c) {
			booked[c.ID] = true
		}
	}
	out := map[string]time.Time{}
	for key := range marks {
		bill, day, _ := strings.Cut(key, "|")
		item, repeats := bills.RecurringIDFromAccount(bill)
		if due, err := time.Parse(dateutil.Layout, day); repeats && err == nil && booked[bills.BookedKey(item, due)] {
			out[key] = due
		}
	}
	return out
}

// adjustListsForLosingCommands rolls back saved-list additions, removals, and edits made by losing
// commands on each side so no list item survives for a dropped record (or stays missing for a kept one).
func adjustListsForLosingCommands(
	localDS, serverDS store.Dataset,
	losingLocal, losingServer []auditlog.Entry,
	localTrans, serverTrans map[string]map[RecordKey][2]string,
) (adjLocal, adjServer store.Dataset, adjusted map[RecordKey]bool, takenBack []map[RecordKey][2]string) {
	adjLocal, adjServer = localDS, serverDS
	rollbackSide := func(ds *store.Dataset, losing []auditlog.Entry, trans map[string]map[RecordKey][2]string) (back []map[RecordKey][2]string) {
		if len(losing) == 0 || len(trans) == 0 {
			return nil
		}
		ordered := slices.Clone(losing)
		slices.SortStableFunc(ordered, func(a, b auditlog.Entry) int {
			if a.Later(b) {
				return 1
			}
			if b.Later(a) {
				return -1
			}
			return cmp.Compare(a.ID, b.ID)
		})
		ordered = withoutUndonePairs(ordered)
		clonedKV, clonedSettings := false, false
		for i := len(ordered) - 1; i >= 0; i-- {
			e := ordered[i]
			byKey := trans[e.ID]
			if len(byKey) == 0 {
				continue
			}
			back = append(back, byKey)
			for _, spec := range savedListSpecs {
				rk := RecordKey{Table: spec.table, ID: spec.key}
				delta, ok := byKey[rk]
				if !ok {
					continue
				}
				cur := datasetValue(*ds, spec.table, spec.key)
				next, ok := rollbackSavedListDelta(spec, cur, delta[0], delta[1])
				if !ok || next == cur {
					continue
				}
				if spec.table == settingValueTable && !clonedSettings {
					ds.SettingsKV = maps.Clone(ds.SettingsKV)
					clonedSettings = true
				}
				if spec.table == valueTable && !clonedKV {
					ds.KV = maps.Clone(ds.KV)
					clonedKV = true
				}
				if next == "" {
					deleteDatasetValue(ds, spec.table, spec.key)
				} else {
					setDatasetValue(ds, spec.table, spec.key, next)
				}
				if adjusted == nil {
					adjusted = make(map[RecordKey]bool)
				}
				adjusted[rk] = true
			}
		}
		return back
	}
	takenBack = rollbackSide(&adjLocal, losingLocal, localTrans)
	takenBack = append(takenBack, rollbackSide(&adjServer, losingServer, serverTrans)...)
	return adjLocal, adjServer, adjusted, takenBack
}

// withoutUndonePairs leaves out each command that is there with its undo, the latest first. The two
// changed nothing. Rolling them back, or doing them again, would take off what a command that stays put
// there later, such as the mark of a bill that was paid, undone and paid again. ordered has the oldest
// command first.
func withoutUndonePairs(ordered []auditlog.Entry) []auditlog.Entry {
	there := make(map[string]bool, len(ordered))
	for _, e := range ordered {
		there[e.ID] = true
	}
	left := map[string]bool{}
	for _, e := range slices.Backward(ordered) {
		if left[e.ID] || len(e.Undoes) != 1 || !there[e.Undoes[0]] || left[e.Undoes[0]] {
			continue
		}
		left[e.ID], left[e.Undoes[0]] = true, true
	}
	return slices.DeleteFunc(ordered, func(e auditlog.Entry) bool { return left[e.ID] })
}

func rollbackSavedListDelta(spec savedListSpec, current, before, after string) (string, bool) {
	switch spec.kind {
	case listKindFlat:
		return rollbackFlatListDelta(current, before, after)
	case listKindMapItems, listKindTimestamps:
		return rollbackObjectListDelta(current, before, after)
	case listKindTemplates:
		return rollbackTemplateListDelta(current, before, after)
	default:
		return current, false
	}
}

// reapplySavedListDelta applies the saved-list transition (before -> after) onto current, which
// is the inverse of rolling back (after -> before). Used when a command dropped elsewhere comes
// back whole on Combine both so its list additions/removals return with it.
func reapplySavedListDelta(spec savedListSpec, current, before, after string) (string, bool) {
	return rollbackSavedListDelta(spec, current, after, before)
}

func rollbackFlatListDelta(current, before, after string) (string, bool) {
	var curE, bE, aE entries
	if !curE.read(current) || !bE.read(before) || !aE.read(after) {
		return current, false
	}
	isObj := curE.object || bE.object || aE.object
	if isObj {
		return rollbackObjectListDelta(current, before, after)
	}
	added := make(map[string]bool)
	for _, k := range aE.keys {
		if _, had := bE.values[k]; !had {
			added[k] = true
		}
	}
	var out []string
	seen := make(map[string]bool)
	for _, k := range curE.keys {
		if added[k] || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	for _, k := range bE.keys {
		if _, stayed := aE.values[k]; !stayed && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	if len(out) == 0 && strings.TrimSpace(before) == "" {
		return "", true
	}
	raw, err := json.Marshal(slices.Concat([]string{}, out))
	return string(raw), err == nil
}

func rollbackObjectListDelta(current, before, after string) (string, bool) {
	curM, okC := parseJSONObject(current)
	bM, okB := parseJSONObject(before)
	aM, okA := parseJSONObject(after)
	if !okC || !okB || !okA {
		return current, false
	}
	out := maps.Clone(curM)
	for k := range aM {
		if _, had := bM[k]; !had {
			delete(out, k)
		}
	}
	for k, bv := range bM {
		av, stayed := aM[k]
		if !stayed {
			out[k] = bv
			continue
		}
		if !sameJSONRaw(bv, av) {
			if cv, exists := out[k]; exists && sameJSONRaw(cv, av) {
				out[k] = bv
			}
		}
	}
	if len(out) == 0 && strings.TrimSpace(before) == "" {
		return "", true
	}
	raw, err := json.Marshal(out)
	return string(raw), err == nil
}

func rollbackTemplateListDelta(current, before, after string) (string, bool) {
	curOrder, curM, okC := parseTemplateItems(current)
	bOrder, bM, okB := parseTemplateItems(before)
	_, aM, okA := parseTemplateItems(after)
	if !okC || !okB || !okA {
		return current, false
	}
	added := make(map[string]bool)
	for id := range aM {
		if _, had := bM[id]; !had {
			added[id] = true
		}
	}
	outMap := make(map[string]json.RawMessage, len(curM)+len(bM))
	var order []string
	seen := make(map[string]bool)
	for _, id := range curOrder {
		if added[id] {
			continue
		}
		val := curM[id]
		if bv, hadB := bM[id]; hadB {
			if av, hadA := aM[id]; hadA && !sameJSONRaw(bv, av) && sameJSONRaw(val, av) {
				val = bv
			}
		}
		outMap[id] = val
		seen[id] = true
		order = append(order, id)
	}
	for _, id := range bOrder {
		if _, stayed := aM[id]; !stayed && !seen[id] {
			outMap[id] = bM[id]
			seen[id] = true
			order = append(order, id)
		}
	}
	if len(order) == 0 && strings.TrimSpace(before) == "" {
		return "", true
	}
	items := make([]json.RawMessage, 0, len(order))
	for _, id := range order {
		items = append(items, outMap[id])
	}
	raw, err := json.Marshal(struct {
		Items []json.RawMessage `json:"items"`
	}{Items: items})
	return string(raw), err == nil
}

func datasetValue(ds store.Dataset, table, key string) string {
	if table == settingValueTable {
		return ds.SettingsKV[key]
	}
	return ds.KV[key]
}

func setDatasetValue(ds *store.Dataset, table, key, value string) {
	if table == settingValueTable {
		if ds.SettingsKV == nil {
			ds.SettingsKV = make(map[string]string)
		}
		ds.SettingsKV[key] = value
		return
	}
	if ds.KV == nil {
		ds.KV = make(map[string]string)
	}
	ds.KV[key] = value
}

// reconcileAutoMergeableChanges attempts to auto-merge colliding alert keys and saved lists.
// Any saved list where the same item was changed differently on both devices (or any malformed
// payload) is returned in remaining so the caller pauses in conflict.
func reconcileAutoMergeableChanges(localPending, remoteChanges []store.RecordChange, colliding map[RecordKey]struct{}) (apply []store.RecordChange, rewrite map[RecordKey]*store.RecordChange, remaining []RecordKey, err error) {
	var hasAlerts bool
	listSpecs := make([]savedListSpec, 0, len(savedListSpecs))
	var joinKeys, talkKeys []RecordKey
	for k := range colliding {
		if isAlertKey(k.Table, k.ID) {
			hasAlerts = true
			continue
		}
		if spec, ok := findSavedListSpec(k.Table, k.ID); ok {
			listSpecs = append(listSpecs, spec)
			continue
		}
		if isUpkeepKey(k.Table, k.ID) {
			joinKeys = append(joinKeys, k)
			continue
		}
		if k.Table == conversationTable {
			talkKeys = append(talkKeys, k)
			continue
		}
		remaining = append(remaining, k)
	}
	if len(remaining) > 0 {
		return nil, nil, sortedKeySlice(remaining), nil
	}

	rewrite = make(map[RecordKey]*store.RecordChange)
	handled := make(map[RecordKey]bool)

	if hasAlerts {
		alertApply, alertRewrite, ok, aErr := reconcileAlertChanges(localPending, remoteChanges)
		if aErr != nil {
			return nil, nil, nil, aErr
		}
		if !ok {
			for k := range colliding {
				if isAlertKey(k.Table, k.ID) {
					remaining = append(remaining, k)
				}
			}
			return nil, nil, sortedKeySlice(remaining), nil
		}
		for _, key := range alertKeys {
			handled[RecordKey{Table: valueTable, ID: key}] = true
		}
		for _, c := range alertApply {
			if isAlertKey(c.Table, c.ID) {
				apply = append(apply, c)
			}
		}
		for rk, ch := range alertRewrite {
			rewrite[rk] = ch
		}
	}

	// A list that one side changed and put back counts as well. Its steps would otherwise be written one by
	// one over the list of the other side, and what is new there would go.
	local, remote := lastChanges(localPending), lastChanges(remoteChanges)

	slices.SortFunc(listSpecs, func(a, b savedListSpec) int {
		if a.table != b.table {
			return strings.Compare(a.table, b.table)
		}
		return strings.Compare(a.key, b.key)
	})

	var joined []joinedList
	for _, spec := range listSpecs {
		rk := RecordKey{Table: spec.table, ID: spec.key}
		lc, hasL := local[rk]
		rc, hasR := remote[rk]
		if !hasL || !hasR {
			continue
		}
		var beforeStr string
		hasBefore := false
		if lc.Before != nil {
			if s, ok := rawToString(lc.Before); ok {
				beforeStr, hasBefore = s, true
			}
		} else if rc.Before != nil {
			if s, ok := rawToString(rc.Before); ok {
				beforeStr, hasBefore = s, true
			}
		} else {
			// Both sides had nil Before (neither had the list before); empty string is the known before state.
			beforeStr, hasBefore = "", true
		}
		localStr, okL := rawToString(lc.After)
		remoteStr, okR := rawToString(rc.After)
		if !okL || !okR {
			remaining = append(remaining, rk)
			continue
		}
		mergedStr, itemConflict, ok, mErr := mergeSavedList(spec, beforeStr, localStr, remoteStr, hasBefore, PreferLocal)
		if mErr != nil {
			return nil, nil, nil, mErr
		}
		if !ok || itemConflict {
			remaining = append(remaining, rk)
			continue
		}
		handled[rk] = true
		var afterRaw json.RawMessage
		if mergedStr != localStr || mergedStr != remoteStr {
			afterRaw, mErr = marshalKVString(mergedStr)
			if mErr != nil {
				return nil, nil, nil, mErr
			}
		}
		if mergedStr != localStr {
			apply = append(apply, store.RecordChange{
				Table:  spec.table,
				ID:     spec.key,
				Before: lc.After,
				After:  afterRaw,
			})
		}
		if mergedStr == remoteStr {
			rewrite[rk] = nil
		} else {
			ch := store.RecordChange{
				Table:  spec.table,
				ID:     spec.key,
				Before: rc.After,
				After:  afterRaw,
			}
			rewrite[rk] = &ch
		}
		if !sameSavedListSemantically(spec, mergedStr, localStr) && !sameSavedListSemantically(spec, mergedStr, remoteStr) {
			beforeRaw := lc.Before
			if beforeRaw == nil {
				beforeRaw = rc.Before
			}
			joined = append(joined, joinedList{table: spec.table, id: spec.key, beforeRaw: beforeRaw, afterRaw: afterRaw})
		}
	}

	for _, rk := range sortedKeySlice(joinKeys) {
		lc, hasL := local[rk]
		rc, hasR := remote[rk]
		if !hasL || !hasR || bytes.Equal(lc.Before, lc.After) || bytes.Equal(rc.Before, rc.After) {
			continue
		}
		if !reconcileUpkeepKey(rk, lc, rc, handled, &apply, rewrite) {
			remaining = append(remaining, rk)
		}
	}
	for _, key := range sortedKeySlice(talkKeys) {
		lc, hasL := local[key]
		rc, hasR := remote[key]
		if !hasL || !hasR {
			continue
		}
		if err := reconcileTalk(key, lc, rc, handled, &apply, rewrite); err != nil {
			return nil, nil, nil, err
		}
	}

	if len(remaining) > 0 {
		return nil, nil, sortedKeySlice(remaining), nil
	}

	if len(joined) > 0 {
		_, joinChange, jErr := buildListJoinEntry(joined, latestAuditTime(localPending, remoteChanges))
		if jErr != nil {
			return nil, nil, nil, jErr
		}
		apply = append(apply, joinChange)
		ch := joinChange
		rewrite[RecordKey{Table: auditLogTable, ID: joinChange.ID}] = &ch
	}

	// Preserve all non-handled remote records in their original order, followed by merged updates.
	ordered := make([]store.RecordChange, 0, len(remoteChanges)+len(apply))
	for _, c := range remoteChanges {
		if !handled[RecordKey{Table: c.Table, ID: c.ID}] {
			ordered = append(ordered, c)
		}
	}
	ordered = append(ordered, apply...)
	return ordered, rewrite, nil, nil
}

func sortedKeySlice(in []RecordKey) []RecordKey {
	set := make(map[RecordKey]struct{}, len(in))
	for _, k := range in {
		set[k] = struct{}{}
	}
	return sortedRecordKeys(set)
}

func mergeSavedList(spec savedListSpec, before, local, remote string, hasBefore bool, prefer MergePreference) (string, bool, bool, error) {
	switch spec.kind {
	case listKindFlat:
		first, second := local, remote
		if prefer != PreferLocal {
			first, second = remote, local
		}
		out, ok, err := mergeLists(before, first, second, isTimestampSavedList(spec.table, spec.key))
		return out, false, ok, err
	case listKindMapItems:
		return mergeMapItems(spec.key == savedTxnViewsKey, before, local, remote, hasBefore, prefer)
	case listKindTemplates:
		return mergeTemplateList(before, local, remote, hasBefore, prefer)
	case listKindTimestamps:
		return mergeTimestampMap(before, local, remote, hasBefore)
	default:
		return "", false, false, nil
	}
}

// mergeMapItems merges a JSON object (id -> value) item by item, detecting real same-item conflicts.
// When checkViewNames is true (cashflux:saved-txn-views), two distinct IDs added concurrently with
// the same case-insensitive view name and different definitions also count as a conflict.
func mergeMapItems(checkViewNames bool, before, local, remote string, hasBefore bool, prefer MergePreference) (string, bool, bool, error) {
	bMap, ok := parseJSONObject(before)
	if !ok {
		return "", false, false, nil
	}
	lMap, ok := parseJSONObject(local)
	if !ok {
		return "", false, false, nil
	}
	rMap, ok := parseJSONObject(remote)
	if !ok {
		return "", false, false, nil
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

	out := make(map[string]json.RawMessage, len(keys))
	itemConflict := false
	for k := range keys {
		bv, inB := bMap[k]
		lv, inL := lMap[k]
		rv, inR := rMap[k]
		switch {
		case inL == inR && (!inL || sameJSONRaw(lv, rv)):
			if inL {
				out[k] = lv
			}
		case hasBefore && inL == inB && (!inL || sameJSONRaw(lv, bv)):
			if inR {
				out[k] = rv
			}
		case hasBefore && inR == inB && (!inR || sameJSONRaw(rv, bv)):
			if inL {
				out[k] = lv
			}
		case !hasBefore && inL && !inR:
			out[k] = lv
		case !hasBefore && inR && !inL:
			out[k] = rv
		default:
			itemConflict = true
			if prefer == PreferLocal {
				if inL {
					out[k] = lv
				}
			} else if inR {
				out[k] = rv
			}
		}
	}

	if checkViewNames && !itemConflict {
		// Detect concurrent creation of two different view IDs that claim the same name.
		localAddedNames := map[string]string{}
		for id, raw := range lMap {
			if _, existed := bMap[id]; existed {
				continue
			}
			if _, onR := rMap[id]; onR {
				continue
			}
			if name := savedViewName(raw); name != "" {
				localAddedNames[strings.ToLower(strings.TrimSpace(name))] = id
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
				if _, clash := localAddedNames[strings.ToLower(strings.TrimSpace(name))]; clash {
					itemConflict = true
					break
				}
			}
		}
	}

	raw, err := json.Marshal(out)
	if err != nil {
		return "", false, false, fmt.Errorf("syncengine: marshal merged map list: %w", err)
	}
	return string(raw), itemConflict, true, nil
}

func savedViewName(raw json.RawMessage) string {
	var encoded string
	if json.Unmarshal(raw, &encoded) != nil {
		return ""
	}
	var v savedtxnview.SavedTxnView
	if json.Unmarshal([]byte(encoded), &v) != nil {
		return ""
	}
	return v.Name
}

// mergeTemplateList merges {"items": [domain.TxnTemplate, ...]} item by item by template ID.
func mergeTemplateList(before, local, remote string, hasBefore bool, prefer MergePreference) (string, bool, bool, error) {
	bOrder, bMap, ok := parseTemplateItems(before)
	if !ok {
		return "", false, false, nil
	}
	lOrder, lMap, ok := parseTemplateItems(local)
	if !ok {
		return "", false, false, nil
	}
	rOrder, rMap, ok := parseTemplateItems(remote)
	if !ok {
		return "", false, false, nil
	}

	seen := make(map[string]bool, len(bOrder)+len(lOrder)+len(rOrder))
	order := make([]string, 0, len(bOrder)+len(lOrder)+len(rOrder))
	firstOrder, secondOrder := lOrder, rOrder
	if prefer != PreferLocal {
		firstOrder, secondOrder = rOrder, lOrder
	}
	for _, list := range [][]string{firstOrder, secondOrder, bOrder} {
		for _, id := range list {
			if !seen[id] {
				seen[id] = true
				order = append(order, id)
			}
		}
	}

	outItems := make([]json.RawMessage, 0, len(order))
	itemConflict := false
	for _, id := range order {
		bv, inB := bMap[id]
		lv, inL := lMap[id]
		rv, inR := rMap[id]
		switch {
		case inL == inR && (!inL || sameJSONRaw(lv, rv)):
			if inL {
				outItems = append(outItems, lv)
			}
		case hasBefore && inL == inB && (!inL || sameJSONRaw(lv, bv)):
			if inR {
				outItems = append(outItems, rv)
			}
		case hasBefore && inR == inB && (!inR || sameJSONRaw(rv, bv)):
			if inL {
				outItems = append(outItems, lv)
			}
		case !hasBefore && inL && !inR:
			outItems = append(outItems, lv)
		case !hasBefore && inR && !inL:
			outItems = append(outItems, rv)
		default:
			itemConflict = true
			if prefer == PreferLocal {
				if inL {
					outItems = append(outItems, lv)
				}
			} else if inR {
				outItems = append(outItems, rv)
			}
		}
	}

	raw, err := json.Marshal(struct {
		Items []json.RawMessage `json:"items"`
	}{Items: outItems})
	if err != nil {
		return "", false, false, fmt.Errorf("syncengine: marshal merged templates: %w", err)
	}
	return string(raw), itemConflict, true, nil
}

func parseTemplateItems(raw string) ([]string, map[string]json.RawMessage, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil, map[string]json.RawMessage{}, true
	}
	var doc struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(trimmed), &doc); err != nil {
		return nil, nil, false
	}
	order := make([]string, 0, len(doc.Items))
	byID := make(map[string]json.RawMessage, len(doc.Items))
	for _, item := range doc.Items {
		var head struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(item, &head); err != nil || strings.TrimSpace(head.ID) == "" {
			return nil, nil, false
		}
		if _, dup := byID[head.ID]; !dup {
			order = append(order, head.ID)
		}
		byID[head.ID] = item
	}
	return order, byID, true
}

// mergeTimestampMap merges map[string]int64 dismissed-suggestion maps item by item, keeping the
// later dismissal time when both devices dismissed the same suggestion.
func mergeTimestampMap(before, local, remote string, hasBefore bool) (string, bool, bool, error) {
	bMap, ok := parseTimestampMap(before)
	if !ok {
		return "", false, false, nil
	}
	lMap, ok := parseTimestampMap(local)
	if !ok {
		return "", false, false, nil
	}
	rMap, ok := parseTimestampMap(remote)
	if !ok {
		return "", false, false, nil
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

	out := make(map[string]int64, len(keys))
	for k := range keys {
		bv, inB := bMap[k]
		lv, inL := lMap[k]
		rv, inR := rMap[k]
		switch {
		case inL && inR:
			out[k] = max(lv, rv)
		case inL && !inR:
			if !hasBefore || !inB || lv > bv {
				out[k] = lv
			}
		case inR && !inL:
			if !hasBefore || !inB || rv > bv {
				out[k] = rv
			}
		}
	}

	raw, err := json.Marshal(out)
	if err != nil {
		return "", false, false, fmt.Errorf("syncengine: marshal merged dismissed suggestions: %w", err)
	}
	return string(raw), false, true, nil
}

func parseJSONObject(raw string) (map[string]json.RawMessage, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return map[string]json.RawMessage{}, true
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, false
	}
	if out == nil {
		out = map[string]json.RawMessage{}
	}
	return out, true
}

func parseTimestampMap(raw string) (map[string]int64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return map[string]int64{}, true
	}
	var out map[string]int64
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, false
	}
	if out == nil {
		out = map[string]int64{}
	}
	return out, true
}

func sameJSONRaw(a, b json.RawMessage) bool {
	if bytes.Equal(a, b) {
		return true
	}
	var va, vb any
	if json.Unmarshal(a, &va) != nil || json.Unmarshal(b, &vb) != nil {
		return false
	}
	na, errA := json.Marshal(va)
	nb, errB := json.Marshal(vb)
	return errA == nil && errB == nil && bytes.Equal(na, nb)
}

// mergeLists merges two versions of a stored list, which is a JSON list of texts or a JSON object with one
// entry for each thing. For timestamp-valued maps (paid bills), the earlier timestamp of two equal marks
// is kept so all devices converge deterministically; otherwise the first version counts.
func mergeLists(before, first, second string, keepEarlierTimestamp bool) (string, bool, error) {
	var was, a, b entries
	if !was.read(before) || !a.read(first) || !b.read(second) || a.keys != nil && b.keys != nil && a.object != b.object {
		return "", false, nil
	}
	out := entries{object: a.object || b.object, values: map[string]json.RawMessage{}}
	for _, from := range []struct{ these, others entries }{{a, b}, {b, a}} {
		for _, key := range from.these.keys {
			_, had := was.values[key]
			otherVal, there := from.others.values[key]
			if _, done := out.values[key]; done || had && !there {
				continue
			}
			val := from.these.values[key]
			if keepEarlierTimestamp && out.object && there {
				val = earlierTimestampRaw(val, otherVal)
			}
			out.keys = append(out.keys, key)
			out.values[key] = val
		}
	}
	raw, err := out.write()
	return raw, err == nil, err
}

func earlierTimestampRaw(a, b json.RawMessage) json.RawMessage {
	var ta, tb int64
	if json.Unmarshal(a, &ta) == nil && json.Unmarshal(b, &tb) == nil && tb < ta {
		return b
	}
	return a
}

func sameSavedListSemantically(spec savedListSpec, a, b string) bool {
	if a == b {
		return true
	}
	if !isTimestampSavedList(spec.table, spec.key) {
		return false
	}
	am, okA := parseJSONObject(a)
	bm, okB := parseJSONObject(b)
	if !okA || !okB || len(am) != len(bm) {
		return false
	}
	for k := range am {
		if _, ok := bm[k]; !ok {
			return false
		}
	}
	return true
}

// entries is a stored list in its order.
type entries struct {
	object bool
	keys   []string
	values map[string]json.RawMessage
}

func (e *entries) read(raw string) bool {
	if raw == "" || raw == "null" {
		return true
	}
	e.keys = []string{}
	if err := json.Unmarshal([]byte(raw), &e.values); err == nil {
		e.object = true
		for key := range e.values {
			e.keys = append(e.keys, key)
		}
		slices.Sort(e.keys)
		return true
	}
	if err := json.Unmarshal([]byte(raw), &e.keys); err != nil {
		return false
	}
	e.values = make(map[string]json.RawMessage, len(e.keys))
	for _, key := range e.keys {
		e.values[key] = nil
	}
	return true
}

func (e entries) write() (string, error) {
	var value any = e.values
	if !e.object {
		value = slices.Concat([]string{}, e.keys)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("syncengine: write a merged list: %w", err)
	}
	return string(raw), nil
}

// listsBefore returns the lists that this device changed, as they were before.
func listsBefore(pending []store.RecordChange) map[RecordKey]string {
	out := map[RecordKey]string{}
	for _, c := range store.CoalesceChanges(pending) {
		if !isSavedListKey(c.Table, c.ID) {
			continue
		}
		var value string // stays empty when there was no list yet
		if c.Before == nil || json.Unmarshal(c.Before, &value) == nil {
			out[RecordKey{Table: c.Table, ID: c.ID}] = value
		}
	}
	return out
}

type joinedList struct {
	table     string
	id        string
	beforeRaw json.RawMessage
	afterRaw  json.RawMessage
}

func plainRecordCheck(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	compact, err := json.Marshal(raw)
	if err != nil {
		compact = raw
	}
	sum := sha256.Sum256(compact)
	return base64.RawURLEncoding.EncodeToString(sum[:9])
}

func latestAuditTime(sets ...[]store.RecordChange) time.Time {
	var maxAt time.Time
	for _, changes := range sets {
		for _, c := range changes {
			if c.Table != auditLogTable || len(c.After) == 0 {
				continue
			}
			var e auditlog.Entry
			if json.Unmarshal(c.After, &e) == nil && e.At.After(maxAt) {
				maxAt = e.At
			}
		}
	}
	return maxAt
}

func maxAuditEntryTime(entries []auditlog.Entry) time.Time {
	var maxAt time.Time
	for _, e := range entries {
		if e.At.After(maxAt) {
			maxAt = e.At
		}
	}
	return maxAt
}

// buildListJoinEntry creates one deterministic Activity entry recording that sync joined one or
// more saved lists from two devices into their combined value.
func buildListJoinEntry(joined []joinedList, baseAt time.Time) (auditlog.Entry, store.RecordChange, error) {
	sorted := slices.Clone(joined)
	slices.SortFunc(sorted, func(a, b joinedList) int {
		return cmp.Or(cmp.Compare(a.table, b.table), cmp.Compare(a.id, b.id))
	})
	h := sha256.New()
	changes := make(auditlog.Changes, 0, len(sorted))
	for _, j := range sorted {
		h.Write([]byte(j.table))
		h.Write([]byte{0})
		h.Write([]byte(j.id))
		h.Write([]byte{0})
		h.Write(j.afterRaw)
		h.Write([]byte{0})
		rc := auditlog.RecordChange{
			Table:  j.table,
			ID:     j.id,
			Before: plainRecordCheck(j.beforeRaw),
			After:  plainRecordCheck(j.afterRaw),
		}
		if len(j.beforeRaw) > 0 && len(j.afterRaw) > 0 {
			rc.Fields = []auditlog.FieldValues{{Key: "", Before: j.beforeRaw, After: j.afterRaw}}
		}
		changes = append(changes, rc)
	}
	at := baseAt.UTC().Add(time.Millisecond)
	if baseAt.IsZero() {
		at = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	entry := auditlog.Entry{
		ID:         joinPrefix + hex.EncodeToString(h.Sum(nil)[:9]),
		At:         at,
		Actor:      "system",
		Action:     "updated",
		EntityType: "list",
		EntityID:   sorted[0].id,
		Command:    joinCommand,
		Needs:      "app",
		Changes:    changes,
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return auditlog.Entry{}, store.RecordChange{}, fmt.Errorf("syncengine: marshal list join audit entry: %w", err)
	}
	return entry, store.RecordChange{Table: auditLogTable, ID: entry.ID, After: raw}, nil
}
