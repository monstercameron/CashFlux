// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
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
