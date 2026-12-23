// SPDX-License-Identifier: MIT

package workflow

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestADamagedWorkflowIsKeptAsItWas(t *testing.T) {
	for raw, name := range map[string]string{
		`{"id":"w","name":"Rent","enabled":true,"trigger":{"kind":"manual"},"actions":"none"}`: "Rent",
		`{"id":"w","name":["Rent"],"trigger":5,"new":{"a":[1,2]}}`:                             "",
		`{"id":"w","trigger":{"kind":"scheduled","nextRun":"soon"}}`:                           "",
	} {
		var w Workflow
		if err := json.Unmarshal([]byte(raw), &w); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if !w.Damaged() || w.ID != "w" || w.Name != name || w.Enabled || len(w.Actions) != 0 || w.Trigger != (Trigger{}) {
			t.Errorf("%s: got %+v", raw, w)
		}
		if again, err := json.Marshal([]Workflow{w}); err != nil || string(again) != "["+raw+"]" {
			t.Errorf("%s: written as %s, %v", raw, again, err)
		}
	}
	for _, raw := range []string{`"{"`, `5`, `[]`, `{"name":"Rent","trigger":5}`, `{"id":7,"trigger":5}`, `{"id":"","trigger":5}`} {
		var w Workflow
		if err := json.Unmarshal([]byte(raw), &w); err == nil {
			t.Errorf("%s: nobody could tell which one it is, and it was read as %+v", raw, w)
		}
	}
}

func TestAWorkflowIsStoredAsBefore(t *testing.T) {
	w := Workflow{ID: "w", Name: "A & B", Enabled: true, Trigger: Trigger{Kind: TriggerScheduled, NextRun: time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)},
		Condition: "net_worth < 1", Actions: []Action{{Kind: ActionNotify, Message: "x"}}}
	raw, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"id":"w","name":"A \u0026 B","enabled":true,"trigger":{"kind":"scheduled","nextRun":"2026-03-18T00:00:00Z"},` +
		`"condition":"net_worth \u003c 1","actions":[{"kind":"notify","message":"x"}]}`
	if string(raw) != want {
		t.Errorf("got  %s\nwant %s", raw, want)
	}
	var again Workflow
	if err := json.Unmarshal(raw, &again); err != nil || again.Damaged() || !reflect.DeepEqual(again, w) {
		t.Errorf("read as %+v, %v", again, err)
	}
}
