// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/savedtxnview"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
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

func TestMergeSavedViewsTemplatesAndDismissalsItemByItem(t *testing.T) {
	encodeViews := func(views ...savedtxnview.SavedTxnView) string {
		m := map[string]string{}
		for _, v := range views {
			m = savedtxnview.Put(m, v)
		}
		return mustJSONString(t, m)
	}
	encodeTemplates := func(items ...domain.TxnTemplate) string {
		raw, err := txntemplate.Marshal(txntemplate.Store{Items: items})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	viewShared := savedtxnview.SavedTxnView{ID: "v-shared", Name: "Shared", View: json.RawMessage(`{"search":"old"}`)}
	viewSharedA := savedtxnview.SavedTxnView{ID: "v-shared", Name: "Shared", View: json.RawMessage(`{"search":"a"}`)}
	viewSharedB := savedtxnview.SavedTxnView{ID: "v-shared", Name: "Shared", View: json.RawMessage(`{"search":"b"}`)}
	viewA := savedtxnview.SavedTxnView{ID: "va", Name: "View of A", View: json.RawMessage(`{"search":"aa"}`)}
	viewB := savedtxnview.SavedTxnView{ID: "vb", Name: "View of B", View: json.RawMessage(`{"search":"bb"}`)}

	tmplShared := domain.TxnTemplate{ID: "t-shared", Name: "Coffee", AccountID: "acc-1", CategoryID: "cat-1", AmountMinor: 500, Currency: "USD"}
	tmplSharedA := domain.TxnTemplate{ID: "t-shared", Name: "Coffee", AccountID: "acc-1", CategoryID: "cat-1", AmountMinor: 600, Currency: "USD"}
	tmplSharedB := domain.TxnTemplate{ID: "t-shared", Name: "Coffee", AccountID: "acc-1", CategoryID: "cat-1", AmountMinor: 700, Currency: "USD"}
	tmplA := domain.TxnTemplate{ID: "ta", Name: "Lunch", AccountID: "acc-1", CategoryID: "cat-1", AmountMinor: 1200, Currency: "USD"}
	tmplB := domain.TxnTemplate{ID: "tb", Name: "Gas", AccountID: "acc-1", CategoryID: "cat-1", AmountMinor: 4000, Currency: "USD"}

	t.Run("disjoint views templates and dismissals auto-merge without conflict", func(t *testing.T) {
		beforeViews := encodeViews(viewShared)
		localViews := encodeViews(viewShared, viewB)
		remoteViews := encodeViews(viewShared, viewA)

		beforeTmpls := encodeTemplates(tmplShared)
		localTmpls := encodeTemplates(tmplShared, tmplB)
		remoteTmpls := encodeTemplates(tmplShared, tmplA)

		beforeDismiss := `{"s0":100}`
		localDismiss := `{"s0":100,"s-b":200,"s-both":210}`
		remoteDismiss := `{"s0":100,"s-a":150,"s-both":250}`

		localPending := []store.RecordChange{
			{Table: settingValueTable, ID: savedTxnViewsKey, Before: mustKVRaw(t, beforeViews), After: mustKVRaw(t, localViews)},
			{Table: valueTable, ID: txntemplate.Key, Before: mustKVRaw(t, beforeTmpls), After: mustKVRaw(t, localTmpls)},
			{Table: valueTable, ID: taskSuggestDismissKey, Before: mustKVRaw(t, beforeDismiss), After: mustKVRaw(t, localDismiss)},
			{Table: valueTable, ID: ruleSuggestDismissKey, Before: mustKVRaw(t, beforeDismiss), After: mustKVRaw(t, localDismiss)},
		}
		remote := []ChangeBatch{{
			Version: BatchFormatVersion, ChangeID: "r1", DeviceID: "dev-a", Kind: BatchKindRecords,
			Changes: []store.RecordChange{
				{Table: settingValueTable, ID: savedTxnViewsKey, Before: mustKVRaw(t, beforeViews), After: mustKVRaw(t, remoteViews)},
				{Table: valueTable, ID: txntemplate.Key, Before: mustKVRaw(t, beforeTmpls), After: mustKVRaw(t, remoteTmpls)},
				{Table: valueTable, ID: taskSuggestDismissKey, Before: mustKVRaw(t, beforeDismiss), After: mustKVRaw(t, remoteDismiss)},
				{Table: valueTable, ID: ruleSuggestDismissKey, Before: mustKVRaw(t, beforeDismiss), After: mustKVRaw(t, remoteDismiss)},
			},
		}}

		res := ReconcileBatches(localPending, false, remote)
		if res.HasConflict {
			t.Fatalf("expected disjoint items to auto-merge, got conflict on %v", res.CollidingKeys)
		}
		applied := map[RecordKey]string{}
		var sawJoin bool
		for _, c := range res.ApplyRecords {
			if c.Table == auditLogTable {
				var e auditlog.Entry
				if err := json.Unmarshal(c.After, &e); err != nil {
					t.Fatalf("decode applied %s/%s failed: %v", c.Table, c.ID, err)
				}
				if e.Command == "sync.join" && len(e.Changes) == 4 {
					sawJoin = true
				}
				continue
			}
			s, ok := rawToString(c.After)
			if !ok {
				t.Fatalf("decode applied %s/%s failed", c.Table, c.ID)
			}
			applied[RecordKey{Table: c.Table, ID: c.ID}] = s
		}
		if !sawJoin {
			t.Fatalf("expected one sync.join audit entry covering all 4 joined lists")
		}
		var viewsMap map[string]string
		if err := json.Unmarshal([]byte(applied[RecordKey{Table: settingValueTable, ID: savedTxnViewsKey}]), &viewsMap); err != nil {
			t.Fatalf("decode merged views: %v", err)
		}
		if len(viewsMap) != 3 || viewsMap["v-shared"] == "" || viewsMap["va"] == "" || viewsMap["vb"] == "" {
			t.Fatalf("want 3 views (v-shared, va, vb), got %v", viewsMap)
		}
		tmpls, err := txntemplate.Unmarshal(applied[RecordKey{Table: valueTable, ID: txntemplate.Key}])
		if err != nil {
			t.Fatalf("decode merged templates: %v", err)
		}
		if len(tmpls.Items) != 3 {
			t.Fatalf("want 3 templates, got %+v", tmpls.Items)
		}
		for _, key := range []string{taskSuggestDismissKey, ruleSuggestDismissKey} {
			var dm map[string]int64
			if err := json.Unmarshal([]byte(applied[RecordKey{Table: valueTable, ID: key}]), &dm); err != nil {
				t.Fatalf("decode %s: %v", key, err)
			}
			if dm["s0"] != 100 || dm["s-a"] != 150 || dm["s-b"] != 200 || dm["s-both"] != 250 {
				t.Fatalf("%s merged = %v, want s0=100 s-a=150 s-b=200 s-both=250", key, dm)
			}
		}
	})

	t.Run("same view or template edited differently on both sides is a real conflict", func(t *testing.T) {
		resView := ReconcileBatches(
			[]store.RecordChange{{Table: settingValueTable, ID: savedTxnViewsKey, Before: mustKVRaw(t, encodeViews(viewShared)), After: mustKVRaw(t, encodeViews(viewSharedB))}},
			false,
			[]ChangeBatch{{Version: BatchFormatVersion, ChangeID: "r1", DeviceID: "dev-a", Kind: BatchKindRecords, Changes: []store.RecordChange{
				{Table: settingValueTable, ID: savedTxnViewsKey, Before: mustKVRaw(t, encodeViews(viewShared)), After: mustKVRaw(t, encodeViews(viewSharedA))},
			}}},
		)
		if !resView.HasConflict {
			t.Fatal("expected real conflict when same view changed on both devices")
		}

		resTmpl := ReconcileBatches(
			[]store.RecordChange{{Table: valueTable, ID: txntemplate.Key, Before: mustKVRaw(t, encodeTemplates(tmplShared)), After: mustKVRaw(t, encodeTemplates(tmplSharedB))}},
			false,
			[]ChangeBatch{{Version: BatchFormatVersion, ChangeID: "r1", DeviceID: "dev-a", Kind: BatchKindRecords, Changes: []store.RecordChange{
				{Table: valueTable, ID: txntemplate.Key, Before: mustKVRaw(t, encodeTemplates(tmplShared)), After: mustKVRaw(t, encodeTemplates(tmplSharedA))},
			}}},
		)
		if !resTmpl.HasConflict {
			t.Fatal("expected real conflict when same template changed on both devices")
		}
	})

	t.Run("MergeDatasets keeps views and templates from both devices", func(t *testing.T) {
		localDS := household()
		localDS.SettingsKV = map[string]string{savedTxnViewsKey: encodeViews(viewB)}
		localDS.KV = map[string]string{txntemplate.Key: encodeTemplates(tmplB), taskSuggestDismissKey: `{"s-b":200}`}

		serverDS := household()
		serverDS.SettingsKV = map[string]string{savedTxnViewsKey: encodeViews(viewA)}
		serverDS.KV = map[string]string{txntemplate.Key: encodeTemplates(tmplA), taskSuggestDismissKey: `{"s-a":150}`}

		localRaw, err := store.Export(localDS)
		if err != nil {
			t.Fatal(err)
		}
		serverRaw, err := store.Export(serverDS)
		if err != nil {
			t.Fatal(err)
		}
		pending := []store.RecordChange{
			{Table: settingValueTable, ID: savedTxnViewsKey, After: mustKVRaw(t, localDS.SettingsKV[savedTxnViewsKey])},
			{Table: valueTable, ID: txntemplate.Key, After: mustKVRaw(t, localDS.KV[txntemplate.Key])},
			{Table: valueTable, ID: taskSuggestDismissKey, After: mustKVRaw(t, localDS.KV[taskSuggestDismissKey])},
		}
		colliding := []RecordKey{
			{Table: settingValueTable, ID: savedTxnViewsKey},
			{Table: valueTable, ID: txntemplate.Key},
			{Table: valueTable, ID: taskSuggestDismissKey},
		}
		for _, whole := range []bool{false, true} {
			p := pending
			if whole {
				p = nil
			}
			for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
				mergedRaw, _, err := MergeDatasets(localRaw, serverRaw, p, colliding, prefer)
				if err != nil {
					t.Fatalf("whole=%v prefer=%s: %v", whole, prefer, err)
				}
				got, err := store.Import(mergedRaw)
				if err != nil {
					t.Fatal(err)
				}
				var vm map[string]string
				if err := json.Unmarshal([]byte(got.SettingsKV[savedTxnViewsKey]), &vm); err != nil {
					t.Fatalf("whole=%v prefer=%s views json: %v", whole, prefer, err)
				}
				if vm["va"] == "" || vm["vb"] == "" {
					t.Errorf("whole=%v prefer=%s missing view: %v", whole, prefer, vm)
				}
				ts, err := txntemplate.Unmarshal(got.KV[txntemplate.Key])
				if err != nil {
					t.Fatal(err)
				}
				if len(ts.Items) != 2 {
					t.Errorf("whole=%v prefer=%s want 2 templates, got %+v", whole, prefer, ts.Items)
				}
				var dm map[string]int64
				if err := json.Unmarshal([]byte(got.KV[taskSuggestDismissKey]), &dm); err != nil {
					t.Fatal(err)
				}
				if dm["s-a"] != 150 || dm["s-b"] != 200 {
					t.Errorf("whole=%v prefer=%s dismissed = %v", whole, prefer, dm)
				}
			}
		}
	})
}

// Two devices that each decline the card offered for another bill are not in conflict, and neither
// bill is offered its card again.
func TestDeclinedCardsOfTwoDevicesAreBothKept(t *testing.T) {
	spec, ok := findSavedListSpec(valueTable, bills.CardDeclinedKey)
	if !ok {
		t.Fatal("the declined cards are not merged one by one")
	}
	for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
		both, conflict, ok, err := mergeSavedList(spec, `["gym"]`, `["gym","rent"]`, `["gym","power"]`, true, prefer)
		if err != nil || !ok || conflict {
			t.Fatalf("merge: %v %v %v", ok, conflict, err)
		}
		var ids []string
		if err := json.Unmarshal([]byte(both), &ids); err != nil {
			t.Fatal(err)
		}
		slices.Sort(ids)
		if !slices.Equal(ids, []string{"gym", "power", "rent"}) {
			t.Errorf("kept %v", ids)
		}
	}
}

func TestRollbackSavedListDeltaHandlesArraysObjectsAndTemplates(t *testing.T) {
	// Declined card offers & refused matches (JSON string arrays).
	cardSpec, _ := findSavedListSpec(valueTable, bills.CardDeclinedKey)
	got, ok := rollbackSavedListDelta(cardSpec, `["bill-a","bill-b"]`, `["bill-b"]`, `["bill-b","bill-a"]`)
	if !ok || got != `["bill-b"]` {
		t.Errorf("card declined rollback added: got (%q, %v), want ([\"bill-b\"], true)", got, ok)
	}
	got, ok = rollbackSavedListDelta(cardSpec, `[]`, `["bill-a"]`, `[]`)
	if !ok || got != `["bill-a"]` {
		t.Errorf("card declined rollback removed: got (%q, %v), want ([\"bill-a\"], true)", got, ok)
	}

	refusedSpec, _ := findSavedListSpec(valueTable, billmatch.RefusedKey)
	got, ok = rollbackSavedListDelta(refusedSpec, `["m1","m2"]`, "", `["m1"]`)
	if !ok || got != `["m2"]` {
		t.Errorf("refused match rollback added: got (%q, %v), want ([\"m2\"], true)", got, ok)
	}

	// Templates ({"items":[...]}).
	tmplSpec, _ := findSavedListSpec(valueTable, txntemplate.Key)
	t1, _ := txntemplate.Marshal(txntemplate.Store{Items: []domain.TxnTemplate{{ID: "t1", Name: "One"}}})
	t12, _ := txntemplate.Marshal(txntemplate.Store{Items: []domain.TxnTemplate{{ID: "t1", Name: "One"}, {ID: "t2", Name: "Two"}}})
	got, ok = rollbackSavedListDelta(tmplSpec, t12, t1, t12)
	if !ok {
		t.Fatalf("template rollback failed")
	}
	parsed, _ := txntemplate.Unmarshal(got)
	if len(parsed.Items) != 1 || parsed.Items[0].ID != "t1" {
		t.Errorf("template rollback = %+v, want only t1", parsed.Items)
	}
}
