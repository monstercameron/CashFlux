// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// One device removes an account while the other one, which has not heard of it, rounds up for it and saves views
// of it. No setting that the history records names it afterwards when it is gone, and a rule about it is off. The
// saved reports, which the history leaves out, keep the name for an Undo of the removal.
func TestASettingNeverNamesWhatTheOtherDeviceRemoved(t *testing.T) {
	const rounding, views, alerts, reports = "cashflux:goals:roundupconfig", "cashflux:saved-txn-views", "cashflux:notify:ruleconfig", "cashflux:reports"
	before := func() store.Dataset {
		ds := household()
		ds.Accounts = append(ds.Accounts, accountOf("visa-1"))
		ds.Members = append(ds.Members, domain.Member{ID: "bob-1", Name: "Bob"})
		return ds
	}
	base, named, removed := before(), before(), household()
	named.KV, named.SettingsKV = maps.Clone(named.KV), maps.Clone(named.SettingsKV)
	if named.KV == nil {
		named.KV = map[string]string{}
	}
	if named.SettingsKV == nil {
		named.SettingsKV = map[string]string{}
	}
	named.KV[rounding] = `{"enabled":true,"targetGoalId":"","accountIds":["visa-1"]}`
	named.KV[reports] = `{"m1":{"views":[{"id":"v","name":"Visa","accountIds":["visa-1"]}]}}`
	named.SettingsKV[views] = `{"v":"{\"id\":\"v\",\"name\":\"Visa\",\"view\":{\"accounts\":[\"visa-1\"]}}"}`
	named.SettingsKV[alerts] = `{"enabled":{},"thresholds":{},"members":{"default-large":"bob-1"}}`
	for _, side := range []struct {
		name          string
		local, server store.Dataset
		waiting       []store.RecordChange
	}{
		{"the settings are on this device", named, removed, changesBetween(t, base, named)},
		{"the removal is on this device", removed, named, changesBetween(t, base, removed)},
	} {
		for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
			t.Run(side.name+", prefer "+string(prefer), func(t *testing.T) {
				merged, _, err := MergeDatasets(raw2JSON(t, side.local), raw2JSON(t, side.server), side.waiting, nil, prefer)
				if err != nil {
					t.Fatal(err)
				}
				ds, err := store.Import(merged)
				if err != nil {
					t.Fatal(err)
				}
				_, visa := domain.AccountByID(ds.Accounts, "visa-1")
				bob := slices.ContainsFunc(ds.Members, func(m domain.Member) bool { return m.ID == "bob-1" })
				for name, raw := range map[string]string{rounding: ds.KV[rounding], reports: ds.KV[reports], views: ds.SettingsKV[views], alerts: ds.SettingsKV[alerts]} {
					if raw == "" {
						t.Errorf("%s is lost", name)
					}
					if name == reports {
						if !strings.Contains(raw, "visa-1") {
							t.Errorf("an Undo could not bring the account of the report back: %s", raw)
						}
						continue
					}
					if !visa && strings.Contains(raw, "visa-1") || !bob && strings.Contains(raw, "bob-1") {
						t.Errorf("%s names what is gone: %s", name, raw)
					}
				}
				if !visa && strings.Contains(ds.KV[rounding], `"enabled":true`) {
					t.Errorf("rounding up is on for nothing: %s", ds.KV[rounding])
				}
				if side.name == "the removal is on this device" && visa {
					t.Error("the account is there again, so this shows nothing")
				}
			})
		}
	}
}

// The same for a person: the alert is for everybody, or for whoever got their things.
func TestAnAlertNeverNamesSomebodyTheOtherDeviceRemoved(t *testing.T) {
	for heir, want := range map[string]string{"": `"members":{}`, "m1": `"members":{"default-large":"m1"}`} {
		ds := household()
		ds.Members = []domain.Member{{ID: "m1", Name: "Alice"}}
		ds.SettingsKV = map[string]string{"cashflux:notify:ruleconfig": `{"members":{"default-large":"bob-1"}}`, "cashflux:todo-views": `{"views":[{"name":"Bob","member":"bob-1"}]}`}
		ds.KV = map[string]string{"cashflux:household:left:heir:bob-1": heir}
		arrived := []store.RecordChange{{Table: settingValueTable, ID: "cashflux:notify:ruleconfig", After: json.RawMessage(`"x"`)}}
		if !slices.ContainsFunc(arrived, mayNeedRepair) {
			t.Error("an alert that arrives is not looked at")
		}
		gone := []store.RecordChange{{Table: kernel.Members.Table(), ID: "bob-1", Before: json.RawMessage(`{"id":"bob-1","name":"Bob"}`)}}
		if _, err := repairGone(&ds, goneFrom(&ds, gone)); err != nil {
			t.Fatal(err)
		}
		if got := ds.SettingsKV["cashflux:notify:ruleconfig"]; !strings.Contains(got, want) {
			t.Errorf("heir %q: the alert is %s", heir, got)
		}
		if got := ds.SettingsKV["cashflux:todo-views"]; !strings.Contains(got, "bob-1") {
			t.Errorf("heir %q: an Undo could not bring the person of the view back: %s", heir, got)
		}
	}
}

// What the history leaves out may name something that is gone, so there is nothing to repair and nothing is said.
func TestAKeptNameNeedsNoRepair(t *testing.T) {
	ds := household()
	ds.SettingsKV = map[string]string{"cashflux:todo-views": `{"views":[{"name":"Bob","member":"bob-1"}]}`}
	ds.KV = map[string]string{"cashflux:tx-filter": `{"accounts":"visa-1","category":"old-1"}`, "cashflux:reconcile:draft:visa-1": "10.00|2026-04-01"}
	ds.Placements = []domain.Placement{{ID: "p", Surface: "dashboard", Spec: domain.WidgetSpec{ID: "p", Settings: widgetcfg.Config{"categoryId": "old-1"}}}}
	before := raw2JSON(t, ds)
	gone := []store.RecordChange{
		{Table: kernel.Members.Table(), ID: "bob-1", Before: json.RawMessage(`{"id":"bob-1","name":"Bob"}`)},
		{Table: kernel.Accounts.Table(), ID: "visa-1", Before: json.RawMessage(`{"id":"visa-1","name":"Visa"}`)},
		{Table: kernel.Categories.Table(), ID: "old-1", Before: json.RawMessage(`{"id":"old-1","name":"Old"}`)},
	}
	named, err := stillNamed(&ds, goneFrom(&ds, gone))
	if err != nil || len(named) > 0 {
		t.Errorf("these count as named: %v, %v", named, err)
	}
	changes, err := repairGone(&ds, goneFrom(&ds, gone))
	if err != nil || len(changes) > 0 || string(raw2JSON(t, ds)) != string(before) {
		t.Errorf("the repair changed %v, %v", changes, err)
	}
}

// A cycle in deleted categories' ParentID links must terminate cleanly without hanging or dropping
// ended-budget tracking for a concurrent child.
func TestGoneCategoryAncestorCycleTerminates(t *testing.T) {
	ds := household()
	ds.Categories = append(ds.Categories, domain.Category{ID: "child", Name: "Child", Kind: domain.KindExpense, ParentID: "a"})
	ds.Budgets = append(ds.Budgets, domain.Budget{
		ID: "b1", Name: "B", CategoryID: "b", OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"),
		EffectiveFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		EndedOn:       time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
	})
	gone := goneFrom(&ds, []store.RecordChange{
		{Table: categoryTable, ID: "a", Before: json.RawMessage(`{"id":"a","name":"A","parentId":"b"}`)},
		{Table: categoryTable, ID: "b", Before: json.RawMessage(`{"id":"b","name":"B","parentId":"a"}`)},
	})
	// Check newlyNamed also handles cycles without looping.
	kept := newlyNamed(gone, []store.RecordChange{
		{Table: categoryTable, ID: "child", After: json.RawMessage(`{"id":"child","name":"Child","parentId":"a"}`)},
	})
	if _, ok := kept[RecordKey{Table: categoryTable, ID: "b"}]; !ok {
		t.Fatalf("newlyNamed dropped deleted ancestor b: %v", kept)
	}
	if _, err := repairGone(&ds, kept); err != nil {
		t.Fatalf("repairGone failed on cyclic deleted ancestors: %v", err)
	}
	for _, c := range ds.Categories {
		if c.ID == "child" && c.ParentID != "" {
			t.Errorf("child.ParentID = %q, want empty after cyclic deleted ancestors", c.ParentID)
		}
	}
	for _, b := range ds.Budgets {
		if b.ID == "b1" && !slices.Contains(b.TrackedCategoryIDs(), "child") {
			t.Errorf("ended budget b1 tracked = %v, want child", b.TrackedCategoryIDs())
		}
	}
}

// newlyNamed must keep a gone category referenced only by its prior name (including names with
// commas or different case) in a condition-only workflow or cat: tile filter.
func TestNewlyNamedMatchesGoneCategoryNames(t *testing.T) {
	goneAt := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	gone := map[RecordKey]goneRecord{
		{Table: categoryTable, ID: "cat-tires"}: {
			key:    RecordKey{Table: categoryTable, ID: "cat-tires"},
			at:     goneAt,
			name:   "Tires, Wheels",
			record: json.RawMessage(`{"id":"cat-tires","name":"Tires, Wheels"}`),
		},
	}
	wfChange := store.RecordChange{
		Table: kernel.Workflows.Table(),
		ID:    "wf1",
		After: json.RawMessage(`{"id":"wf1","condition":"txn_category == \"Tires, Wheels\""}`),
	}
	tileChange := store.RecordChange{
		Table: kernel.Placements.Table(),
		ID:    "pl1",
		After: json.RawMessage(`{"id":"pl1","surface":"studio","spec":{"pipeline":{"source":{"series":{"filter":"cat:tires, wheels"}}}}}`),
	}
	for name, ch := range map[string]store.RecordChange{"workflow": wfChange, "tile": tileChange} {
		kept := newlyNamed(gone, []store.RecordChange{ch})
		if _, ok := kept[RecordKey{Table: categoryTable, ID: "cat-tires"}]; !ok {
			t.Errorf("%s: newlyNamed dropped cat-tires when referenced only by name: %v", name, kept)
		}
	}
}
