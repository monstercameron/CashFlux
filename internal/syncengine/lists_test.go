// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"maps"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/store"
)

// saved is a household whose saved values are kv.
func saved(kv map[string]string) store.Dataset {
	ds := household()
	ds.KV = kv
	return ds
}

// mergeValues merges what two devices made of the same saved values.
func mergeValues(t *testing.T, before, local, server map[string]string, prefer MergePreference, whole bool) map[string]string {
	t.Helper()
	text := func(kv map[string]string, key string) json.RawMessage {
		value, ok := kv[key]
		if !ok {
			return nil
		}
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var pending []store.RecordChange
	var colliding []RecordKey
	for key := range unionOfKeys(before, local) {
		if before[key] == local[key] {
			continue
		}
		pending = append(pending, store.RecordChange{Table: "appkv", ID: key, Before: text(before, key), After: text(local, key)})
		if before[key] != server[key] {
			colliding = append(colliding, RecordKey{Table: "appkv", ID: key})
		}
	}
	if whole {
		pending = nil // the server no longer has the changes, only two copies are left
	}
	var copies [2][]byte
	for i, kv := range []map[string]string{local, server} {
		raw, err := store.Export(saved(kv))
		if err != nil {
			t.Fatal(err)
		}
		copies[i] = raw
	}
	raw, _, err := MergeDatasets(copies[0], copies[1], pending, colliding, prefer)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := store.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ds.KV
}

// One person marks the rent as paid on the phone, the other the power bill on the laptop. The merge used to
// keep the list of one device, so that the other bill was due again, and a bill that is entered by itself was
// booked although somebody had said that it was paid.
func TestAMergeKeepsWhatBothDevicesDealtWith(t *testing.T) {
	due := func(d int) time.Time { return time.Date(2026, 7, d, 0, 0, 0, 0, time.UTC) }
	mark := func(raw, bill string, d int) string {
		out, err := bills.MarkPaid(raw, bill, due(d), due(1).Add(time.Duration(d)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	refuse := func(raw, item string, d int) string {
		out, err := billmatch.Refuse(raw, item, due(d), "row-"+item)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	start := map[string]string{bills.PaidKey: mark("", "gym", 1), billmatch.RefusedKey: refuse("", "gym", 1), "other": "as it was"}
	phone, laptop := maps.Clone(start), maps.Clone(start)
	phone[bills.PaidKey] = mark(start[bills.PaidKey], "rent", 2)
	phone[billmatch.RefusedKey] = refuse(start[billmatch.RefusedKey], "rent", 2)
	laptop[bills.PaidKey] = mark(mark(start[bills.PaidKey], "power", 3), "water", 4)
	laptop[billmatch.RefusedKey] = refuse(start[billmatch.RefusedKey], "power", 3)
	undone := maps.Clone(start)
	delete(undone, bills.PaidKey)
	undone[billmatch.RefusedKey] = "[]"

	paid := func(kv map[string]string) map[string]bool {
		list, err := bills.Paid(kv[bills.PaidKey])
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for key := range list {
			out[key] = true
		}
		var refused []string
		if err := json.Unmarshal([]byte(kv[billmatch.RefusedKey]), &refused); err != nil {
			t.Fatal(err)
		}
		for _, pair := range refused {
			if out[pair] {
				t.Errorf("%s is there twice", pair)
			}
			out[pair] = true
		}
		return out
	}
	all := maps.Clone(paid(phone))
	maps.Copy(all, paid(laptop))
	withoutGym := maps.Clone(paid(laptop))
	maps.DeleteFunc(withoutGym, func(key string, _ bool) bool { return paid(start)[key] })

	for name, tc := range map[string]struct {
		local, server map[string]string
		whole         bool
		want          map[string]bool
	}{
		"phone":                       {phone, laptop, false, all},
		"laptop":                      {laptop, phone, false, all},
		"two whole copies":            {phone, laptop, true, all},
		"nothing new on one of them":  {phone, start, false, paid(phone)},
		"one was taken back here":     {undone, laptop, false, withoutGym},
		"nothing was there before":    {phone, map[string]string{billmatch.RefusedKey: "[]"}, true, paid(phone)},
		"the server has no such list": {phone, map[string]string{}, true, paid(phone)},
	} {
		for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
			got := paid(mergeValues(t, start, tc.local, tc.server, prefer, tc.whole))
			if !maps.Equal(got, tc.want) {
				t.Errorf("%s, %s first: got %v, want %v", name, prefer, got, tc.want)
			}
		}
	}

	// A list that cannot be read is not mended. The choice of the person decides, as for any other value.
	phone[bills.PaidKey] = "{"
	for prefer, want := range map[MergePreference]string{PreferLocal: "{", PreferServer: laptop[bills.PaidKey]} {
		if got := mergeValues(t, start, phone, laptop, prefer, false)[bills.PaidKey]; got != want {
			t.Errorf("%s first: %q", prefer, got)
		}
	}
}
