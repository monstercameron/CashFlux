// SPDX-License-Identifier: MIT

package store

import "testing"

func TestHasTables(t *testing.T) {
	empty, err := Export(EmptyDataset())
	if err != nil {
		t.Fatal(err)
	}
	for raw, want := range map[string]bool{
		string(empty): true, `{"members":null}`: true, `{"settings":{"members":[]},"accounts":[]}`: true, `{"appState":{}}`: true,
		"": false, "null": false, "[]": false, `"members"`: false, "{}": false, `{"schemaVersion":3}`: false,
		`{"schemaVersion":3,"settings":{"members":[]}}`: false, `{"schemaVersion":3,"sett`: false, `{"what":1}`: false,
	} {
		if got := HasTables([]byte(raw)); got != want {
			t.Errorf("%.60q: %v", raw, got)
		}
	}
}
