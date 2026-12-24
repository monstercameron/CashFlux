// SPDX-License-Identifier: MIT

package syncengine

import (
	"maps"
	"testing"
)

// Menus are stored per member in appkv as whole choices: different members merge together,
// concurrent edits for the same member pick one version whole, and a missing key does not drop
// the other device's menu.
func TestMenusMergePerMember(t *testing.T) {
	const (
		keyA = "cashflux:nav-menu:ana"
		keyB = "cashflux:nav-menu:ben"

		menuBase = `{"groups":[{"id":"plan","entries":[{"id":"budgets"}]}]}`
		menuA1   = `{"groups":[{"id":"g-a1","name":"Friday","own":true,"entries":[{"id":"x1","name":"Bank","address":"https://bank.example"}]}],"favourites":[{"Group":"plan","Entry":"goals"}]}`
		menuA2   = `{"groups":[{"id":"plan","hidden":true,"entries":[{"id":"goals"},{"id":"budgets"}]}]}`
		menuB    = `{"groups":[{"id":"g-b","name":"Weekend","own":true,"entries":[{"id":"debts"}]}]}`
	)

	t.Run("different members keep both menus", func(t *testing.T) {
		start := map[string]string{"other": "as it was"}
		local := maps.Clone(start)
		local[keyA] = menuA1
		server := maps.Clone(start)
		server[keyB] = menuB

		for _, whole := range []bool{false, true} {
			for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
				got := mergeValues(t, start, local, server, prefer, whole)
				if got[keyA] != menuA1 || got[keyB] != menuB || got["other"] != "as it was" {
					t.Errorf("whole=%v prefer=%s: got %v", whole, prefer, got)
				}
			}
		}
	})

	t.Run("same member changed on both devices keeps one whole version", func(t *testing.T) {
		for name, start := range map[string]map[string]string{
			"changed from existing": {keyA: menuBase, "other": "as it was"},
			"created on both sides": {"other": "as it was"},
		} {
			local := maps.Clone(start)
			local[keyA] = menuA1
			server := maps.Clone(start)
			server[keyA] = menuA2

			for _, whole := range []bool{false, true} {
				for prefer, want := range map[MergePreference]string{PreferLocal: menuA1, PreferServer: menuA2} {
					got := mergeValues(t, start, local, server, prefer, whole)
					if got[keyA] != want {
						t.Errorf("%s whole=%v prefer=%s: got %q, want %q", name, whole, prefer, got[keyA], want)
					}
					if got["other"] != "as it was" {
						t.Errorf("%s whole=%v prefer=%s: lost other key", name, whole, prefer)
					}
				}
			}
		}
	})

	t.Run("missing menu value does not remove the other device's menu", func(t *testing.T) {
		empty := map[string]string{}
		withA := map[string]string{keyA: menuA1}
		for name, tc := range map[string]struct{ local, server map[string]string }{
			"local has menu, server has none": {local: withA, server: empty},
			"server has menu, local has none": {local: empty, server: withA},
		} {
			for _, whole := range []bool{false, true} {
				for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
					got := mergeValues(t, empty, tc.local, tc.server, prefer, whole)
					if got[keyA] != menuA1 {
						t.Errorf("%s whole=%v prefer=%s: got %q, want %q", name, whole, prefer, got[keyA], menuA1)
					}
				}
			}
		}
	})
}
