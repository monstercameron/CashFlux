// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

// One device removes an account while the other one, which has not heard of it, rounds up for it and saves views
// of it. No setting names it afterwards when it is gone, and a rule about it is off.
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
		if got := ds.SettingsKV["cashflux:todo-views"]; strings.Contains(got, "bob-1") {
			t.Errorf("heir %q: the view of to-dos is %s", heir, got)
		}
	}
}
