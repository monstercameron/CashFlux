// SPDX-License-Identifier: MIT

package store

import "testing"

func TestSameRecords(t *testing.T) {
	const household = `{"schemaVersion":3,"accounts":[{"id":"a","name":"Card"}],"appState":{"x":"1"},"auditEntries":[{"id":"e"}]}`
	for other, want := range map[string]bool{
		household: true,
		`{"schemaVersion":3,"accounts":[{"id":"a","name":"Card"}],"appState":{"x":"2"}}`: true,
		`{"schemaVersion":3,"accounts":[{"id":"a","name":"Visa"}]}`:                      false,
		`{`: false,
	} {
		if got := SameRecords([]byte(household), []byte(other)); got != want {
			t.Errorf("%s: %v", other, got)
		}
		if got := SameRecords([]byte(other), []byte(household)); got != want {
			t.Errorf("%s, the other way round: %v", other, got)
		}
	}
	if SameRecords([]byte("{"), []byte("{")) {
		t.Error("two files nobody can read have the same records")
	}
}
