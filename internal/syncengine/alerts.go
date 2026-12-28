// SPDX-License-Identifier: MIT

package syncengine

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/notifyfeed"
	"github.com/monstercameron/CashFlux/internal/notifyhistory"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Alert values live in appkv and are merged automatically across devices so opening the app or
// checking alerts on two devices never asks a person to choose between them.
const (
	alertFeedKey      = "cashflux:notify:feed"
	alertDeliveredKey = "cashflux:notify:delivered"
	alertAnswersKey   = "cashflux:notify:answers"
	alertArchiveKey   = "cashflux:notifhistory"
	alertWinsKey      = "cashflux:wins-seen"

	alertArchiveCap = 500
)

var alertKeys = []string{alertFeedKey, alertDeliveredKey, alertAnswersKey, alertArchiveKey, alertWinsKey}

func isAlertKey(table, id string) bool {
	if table != valueTable {
		return false
	}
	return slices.Contains(alertKeys, id)
}

// keepAlerts merges the alert keys into merged during conflict resolution so neither device loses
// raised alerts, read marks, snoozes, or dismissals.
func keepAlerts(merged *store.Dataset, pending []store.RecordChange, local, server map[string]string) error {
	before := alertValuesBefore(pending)
	anyDiff := false
	for _, key := range alertKeys {
		if local[key] != server[key] {
			anyDiff = true
			break
		}
	}
	if !anyDiff {
		return nil
	}
	// When pending is available, any alert key local did not touch had its before-value equal to local.
	if len(pending) > 0 {
		for _, key := range alertKeys {
			if _, ok := before[key]; !ok {
				before[key] = local[key]
			}
		}
	}
	out, ok, err := mergeAlertMaps(before, local, server)
	if err != nil || !ok {
		return err
	}
	for _, key := range alertKeys {
		val, present := out[key]
		if !present {
			continue
		}
		if merged.KV == nil {
			merged.KV = make(map[string]string)
		}
		merged.KV[key] = val
	}
	return nil
}

// reconcileAlertChanges auto-merges colliding alert keys between localPending and remoteChanges.
// It returns updated records to apply locally, outbox rewrites so the merged result propagates to
// the server, and ok=false if any alert payload could not be decoded.
func reconcileAlertChanges(localPending, remoteChanges []store.RecordChange) (apply []store.RecordChange, rewrite map[RecordKey]*store.RecordChange, ok bool, err error) {
	localMap := alertChanges(localPending)
	remoteMap := alertChanges(remoteChanges)

	before := make(map[string]string, len(alertKeys))
	local := make(map[string]string, len(alertKeys))
	remote := make(map[string]string, len(alertKeys))
	touched := make(map[string]bool, len(alertKeys))

	for _, key := range alertKeys {
		lc, hasL := localMap[key]
		rc, hasR := remoteMap[key]
		if !hasL && !hasR {
			continue
		}
		touched[key] = true
		switch {
		case hasL && hasR:
			lb, lok := rawToString(lc.Before)
			rb, rok := rawToString(rc.Before)
			if lok && lc.Before != nil {
				before[key] = lb
			} else if rok && rc.Before != nil {
				before[key] = rb
			}
			la, okL := rawToString(lc.After)
			ra, okR := rawToString(rc.After)
			if !okL || !okR {
				return nil, nil, false, nil
			}
			local[key], remote[key] = la, ra
		case hasL:
			lb, okB := rawToString(lc.Before)
			la, okA := rawToString(lc.After)
			if !okB || !okA {
				return nil, nil, false, nil
			}
			before[key], local[key], remote[key] = lb, la, lb
		case hasR:
			rb, okB := rawToString(rc.Before)
			ra, okA := rawToString(rc.After)
			if !okB || !okA {
				return nil, nil, false, nil
			}
			before[key], local[key], remote[key] = rb, rb, ra
		}
	}

	merged, ok, err := mergeAlertMaps(before, local, remote)
	if err != nil || !ok {
		return nil, nil, ok, err
	}

	// Keep all non-alert remote records in their original order.
	for _, c := range remoteChanges {
		if !isAlertKey(c.Table, c.ID) {
			apply = append(apply, c)
		}
	}
	rewrite = make(map[RecordKey]*store.RecordChange, len(touched))
	for _, key := range alertKeys {
		if !touched[key] {
			continue
		}
		rk := RecordKey{Table: valueTable, ID: key}
		val, present := merged[key]
		if !present {
			continue
		}
		if val != local[key] {
			afterRaw, err := marshalKVString(val)
			if err != nil {
				return nil, nil, false, err
			}
			var beforeRaw json.RawMessage
			if lc, hasL := localMap[key]; hasL {
				beforeRaw = lc.After
			} else if rc, hasR := remoteMap[key]; hasR {
				beforeRaw = rc.Before
			}
			apply = append(apply, store.RecordChange{
				Table:  valueTable,
				ID:     key,
				Before: beforeRaw,
				After:  afterRaw,
			})
		}
		if val == remote[key] {
			if _, hasL := localMap[key]; hasL {
				rewrite[rk] = nil
			}
			continue
		}
		afterRaw, err := marshalKVString(val)
		if err != nil {
			return nil, nil, false, err
		}
		var remoteRaw json.RawMessage
		if rc, hasR := remoteMap[key]; hasR {
			remoteRaw = rc.After
		} else if lc, hasL := localMap[key]; hasL {
			remoteRaw = lc.Before
		}
		change := store.RecordChange{
			Table:  valueTable,
			ID:     key,
			Before: remoteRaw,
			After:  afterRaw,
		}
		rewrite[rk] = &change
	}
	return apply, rewrite, true, nil
}

// alertChanges gives the change of each alert value, also of one that ended as it began.
func alertChanges(changes []store.RecordChange) map[string]store.RecordChange {
	out := make(map[string]store.RecordChange, len(alertKeys))
	for _, c := range flatten(changes) {
		if isAlertKey(c.Table, c.ID) {
			out[c.ID] = c
		}
	}
	return out
}

func alertValuesBefore(pending []store.RecordChange) map[string]string {
	out := make(map[string]string, len(alertKeys))
	for _, c := range flatten(pending) {
		if !isAlertKey(c.Table, c.ID) {
			continue
		}
		if s, ok := rawToString(c.Before); ok {
			out[c.ID] = s
		}
	}
	return out
}

func rawToString(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", true
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

func marshalKVString(s string) (json.RawMessage, error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("syncengine: encode alert value: %w", err)
	}
	return raw, nil
}

// mergeAlertMaps merges the alert KV entries together so both devices' alerts are kept and
// whatever was seen, snoozed, or dismissed on one device is so on both.
func mergeAlertMaps(before, local, remote map[string]string) (map[string]string, bool, error) {
	bFeed, ok := parseFeed(before[alertFeedKey])
	if !ok {
		return nil, false, nil
	}
	lFeed, ok := parseFeed(local[alertFeedKey])
	if !ok {
		return nil, false, nil
	}
	rFeed, ok := parseFeed(remote[alertFeedKey])
	if !ok {
		return nil, false, nil
	}

	bDeliv, ok := parseStringList(before[alertDeliveredKey])
	if !ok {
		return nil, false, nil
	}
	lDeliv, ok := parseStringList(local[alertDeliveredKey])
	if !ok {
		return nil, false, nil
	}
	rDeliv, ok := parseStringList(remote[alertDeliveredKey])
	if !ok {
		return nil, false, nil
	}

	bArch, ok := parseArchive(before[alertArchiveKey])
	if !ok {
		return nil, false, nil
	}
	lArch, ok := parseArchive(local[alertArchiveKey])
	if !ok {
		return nil, false, nil
	}
	rArch, ok := parseArchive(remote[alertArchiveKey])
	if !ok {
		return nil, false, nil
	}

	beforeFeedIDs := feedIDSet(bFeed)
	beforeDelivIDs := stringSet(bDeliv)
	beforeArchIDs := archiveIDSet(bArch.Items)

	lFeedMap := feedByID(lFeed)
	rFeedMap := feedByID(rFeed)
	lDelivSet := stringSet(lDeliv)
	rDelivSet := stringSet(rDeliv)
	lArchMap := archiveByID(lArch.Items)
	rArchMap := archiveByID(rArch.Items)

	dismissedOn := func(id string, sideFeed map[string]notifyfeed.Item, sideDeliv map[string]bool, sideArch map[string]notifyhistory.Record) bool {
		if _, present := sideFeed[id]; present {
			return false
		}
		if beforeFeedIDs[id] {
			return true
		}
		if sideDeliv[id] && !beforeDelivIDs[id] {
			return true
		}
		if _, inArch := sideArch[id]; inArch && !beforeArchIDs[id] {
			return true
		}
		return false
	}

	allFeedIDs := make(map[string]struct{}, len(lFeedMap)+len(rFeedMap))
	for id := range lFeedMap {
		allFeedIDs[id] = struct{}{}
	}
	for id := range rFeedMap {
		allFeedIDs[id] = struct{}{}
	}

	// noRoom is what was done with alerts that were in a list until now and for which there is no room.
	noRoom, never := notifyfeed.Answers{}, time.Unix(0, 0)
	mergedFeed := make([]notifyfeed.Item, 0, len(allFeedIDs))
	feedRead := make(map[string]bool, len(allFeedIDs))
	for id := range allFeedIDs {
		if dismissedOn(id, lFeedMap, lDelivSet, lArchMap) || dismissedOn(id, rFeedMap, rDelivSet, rArchMap) {
			for _, side := range []map[string]notifyfeed.Item{lFeedMap, rFeedMap} {
				if item, listed := side[id]; listed {
					noRoom.Leave(item, never)
				}
			}
			continue
		}
		li, inL := lFeedMap[id]
		ri, inR := rFeedMap[id]
		var item notifyfeed.Item
		switch {
		case inL && inR:
			item = mergeFeedItem(li, ri)
		case inL:
			item = li
		default:
			item = ri
		}
		if item.Read {
			feedRead[id] = true
		}
		mergedFeed = append(mergedFeed, item)
	}
	slices.SortStableFunc(mergedFeed, func(a, b notifyfeed.Item) int {
		return cmp.Or(notifyfeed.NewestFirst(a, b), cmp.Compare(a.ID, b.ID))
	})
	mergedFeed = noRoom.Trim(mergedFeed, never)

	// Union delivered IDs so dismissed rule findings never re-fire on either device.
	delivUnion := make(map[string]struct{}, len(lDelivSet)+len(rDelivSet))
	for id := range lDelivSet {
		delivUnion[id] = struct{}{}
	}
	for id := range rDelivSet {
		delivUnion[id] = struct{}{}
	}
	mergedDeliv := make([]string, 0, len(delivUnion))
	for id := range delivUnion {
		mergedDeliv = append(mergedDeliv, id)
	}
	slices.Sort(mergedDeliv)

	// Merge archive records by ID; respect ClearHistory for records that existed before.
	allArchIDs := make(map[string]struct{}, len(lArchMap)+len(rArchMap))
	for id := range lArchMap {
		allArchIDs[id] = struct{}{}
	}
	for id := range rArchMap {
		allArchIDs[id] = struct{}{}
	}
	mergedArchItems := make([]notifyhistory.Record, 0, len(allArchIDs))
	for id := range allArchIDs {
		lr, inL := lArchMap[id]
		rr, inR := rArchMap[id]
		if beforeArchIDs[id] && (!inL || !inR) {
			continue
		}
		var rec notifyhistory.Record
		switch {
		case inL && inR:
			rec = mergeArchiveRecord(lr, rr)
		case inL:
			rec = lr
		default:
			rec = rr
		}
		if feedRead[id] {
			rec.Read = true
		}
		mergedArchItems = append(mergedArchItems, rec)
	}
	slices.SortStableFunc(mergedArchItems, func(a, b notifyhistory.Record) int {
		return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(a.ID, b.ID))
	})
	if len(mergedArchItems) > alertArchiveCap {
		mergedArchItems = mergedArchItems[:alertArchiveCap]
	}

	out := make(map[string]string, len(alertKeys))
	if ok, err := mergeAnswers(out, before, local, remote, feedIDSet(mergedFeed), noRoom); err != nil || !ok {
		return nil, ok, err
	}
	if local[alertFeedKey] != "" || remote[alertFeedKey] != "" || len(mergedFeed) > 0 {
		raw, err := json.Marshal(mergedFeed)
		if err != nil {
			return nil, false, fmt.Errorf("syncengine: marshal merged alerts: %w", err)
		}
		out[alertFeedKey] = string(raw)
	}
	if local[alertDeliveredKey] != "" || remote[alertDeliveredKey] != "" || len(mergedDeliv) > 0 {
		raw, err := json.Marshal(mergedDeliv)
		if err != nil {
			return nil, false, fmt.Errorf("syncengine: marshal merged delivered alerts: %w", err)
		}
		out[alertDeliveredKey] = string(raw)
	}
	if local[alertArchiveKey] != "" || remote[alertArchiveKey] != "" || len(mergedArchItems) > 0 {
		arch := notifyhistory.Archive{Items: mergedArchItems}
		raw, err := json.Marshal(arch)
		if err != nil {
			return nil, false, fmt.Errorf("syncengine: marshal merged alert archive: %w", err)
		}
		out[alertArchiveKey] = string(raw)
	}
	if local[alertWinsKey] != "" || remote[alertWinsKey] != "" {
		out[alertWinsKey] = mergeWinsSeen(local[alertWinsKey], remote[alertWinsKey])
	}
	return out, true, nil
}

func mergeFeedItem(a, b notifyfeed.Item) notifyfeed.Item {
	out := a
	switch {
	case notifyfeed.Rank(b.Severity) > notifyfeed.Rank(a.Severity):
		out = b
	case notifyfeed.Rank(b.Severity) == notifyfeed.Rank(a.Severity) && b.At > a.At:
		out = b
	case notifyfeed.Rank(b.Severity) == notifyfeed.Rank(a.Severity) && b.At == a.At && a.TitleText.Empty() && !b.TitleText.Empty():
		out = b
	}
	out.Read = a.Read || b.Read
	out.SnoozedUntil = max(a.SnoozedUntil, b.SnoozedUntil)
	return out
}

func mergeArchiveRecord(a, b notifyhistory.Record) notifyhistory.Record {
	out := a
	if b.At > a.At || (b.At == a.At && a.MessageText.Empty() && !b.MessageText.Empty()) {
		out = b
	}
	if out.MessageText.Empty() {
		if !a.MessageText.Empty() {
			out.MessageText = a.MessageText
		} else if !b.MessageText.Empty() {
			out.MessageText = b.MessageText
		}
	}
	out.Read = a.Read || b.Read
	return out
}

func mergeWinsSeen(a, b string) string {
	seen := make(map[string]struct{})
	for _, raw := range []string{a, b} {
		for line := range strings.SplitSeq(raw, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				seen[line] = struct{}{}
			}
		}
	}
	if len(seen) == 0 {
		return ""
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func parseFeed(raw string) ([]notifyfeed.Item, bool) {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "null" {
		return nil, true
	}
	var items []notifyfeed.Item
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, false
	}
	return items, true
}

func parseStringList(raw string) ([]string, bool) {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "null" {
		return nil, true
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, false
	}
	return ids, true
}

func parseArchive(raw string) (notifyhistory.Archive, bool) {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "null" {
		return notifyhistory.Archive{}, true
	}
	var arch notifyhistory.Archive
	if err := json.Unmarshal([]byte(raw), &arch); err != nil {
		return notifyhistory.Archive{}, false
	}
	return arch, true
}

func feedIDSet(items []notifyfeed.Item) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, it := range items {
		out[it.ID] = true
	}
	return out
}

func feedByID(items []notifyfeed.Item) map[string]notifyfeed.Item {
	out := make(map[string]notifyfeed.Item, len(items))
	for _, it := range items {
		out[it.ID] = it
	}
	return out
}

func stringSet(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func archiveIDSet(items []notifyhistory.Record) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, it := range items {
		out[it.ID] = true
	}
	return out
}

func archiveByID(items []notifyhistory.Record) map[string]notifyhistory.Record {
	out := make(map[string]notifyhistory.Record, len(items))
	for _, it := range items {
		out[it.ID] = it
	}
	return out
}
