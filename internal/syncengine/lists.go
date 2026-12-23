// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Most saved values are one choice, and a merge takes one device's version of it. These hold a list of
// things that people decided one by one. With only one device's list a bill that was marked as paid on the
// other one is due again, and is booked by itself when it is entered automatically.
var savedLists = []string{bills.PaidKey, billmatch.RefusedKey}

const valueTable = "appkv"

// keepLists puts into merged what both devices added to these lists, without what one of them took off.
// pending are the changes of this device since both had the same; without any, nobody knows what was taken off.
func keepLists(merged *store.Dataset, pending []store.RecordChange, local, server map[string]string, prefer MergePreference) error {
	before := listsBefore(pending)
	for _, key := range savedLists {
		mine, theirs := local[key], server[key]
		if _, changed := before[key]; mine == theirs || len(pending) > 0 && !changed {
			continue
		}
		if prefer != PreferLocal {
			mine, theirs = theirs, mine
		}
		both, ok, err := mergeLists(before[key], mine, theirs)
		if err != nil {
			return err
		}
		if !ok {
			continue // one that cannot be read is left as the merge has it
		}
		if merged.KV == nil {
			merged.KV = make(map[string]string)
		}
		merged.KV[key] = both
	}
	return nil
}

// mergeLists merges two versions of a stored list, which is a JSON list of texts or a JSON object with one
// entry for each thing. Of an entry that is in both, the first version counts.
func mergeLists(before, first, second string) (string, bool, error) {
	var was, a, b entries
	if !was.read(before) || !a.read(first) || !b.read(second) || a.keys != nil && b.keys != nil && a.object != b.object {
		return "", false, nil
	}
	out := entries{object: a.object || b.object, values: map[string]json.RawMessage{}}
	for _, from := range []struct{ these, others entries }{{a, b}, {b, a}} {
		for _, key := range from.these.keys {
			_, had := was.values[key]
			_, there := from.others.values[key]
			if _, done := out.values[key]; done || had && !there {
				continue
			}
			out.keys = append(out.keys, key)
			out.values[key] = from.these.values[key]
		}
	}
	raw, err := out.write()
	return raw, err == nil, err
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
func listsBefore(pending []store.RecordChange) map[string]string {
	out := map[string]string{}
	for _, c := range store.CoalesceChanges(pending) {
		if c.Table != valueTable || !slices.Contains(savedLists, c.ID) {
			continue
		}
		var value string // stays empty when there was no list yet
		if c.Before == nil || json.Unmarshal(c.Before, &value) == nil {
			out[c.ID] = value
		}
	}
	return out
}
