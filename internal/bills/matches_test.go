// SPDX-License-Identifier: MIT

package bills

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Books of an earlier version can have two payments for one due date and one payment for two. Each counts once.
func TestMatchesCountOnce(t *testing.T) {
	link := func(id, bill string, day int, payment string) domain.TxnLink {
		return domain.TxnLink{ID: id, Kind: domain.TxnLinkBillMatch, TxnIDs: []string{payment}, RecurringID: bill,
			OccurrenceDate: time.Date(2026, 4, day, 13, 0, 0, 0, time.UTC)}
	}
	for name, c := range map[string]struct {
		links []domain.TxnLink
		want  map[string]string
		taken []string
	}{
		"none":                      {nil, map[string]string{}, nil},
		"one each":                  {[]domain.TxnLink{link("1", "gym", 5, "a"), link("2", "rent", 5, "b")}, map[string]string{"gym|2026-04-05": "a", "rent|2026-04-05": "b"}, []string{"a", "b"}},
		"two payments":              {[]domain.TxnLink{link("1", "gym", 5, "b"), link("2", "gym", 5, "a")}, map[string]string{"gym|2026-04-05": "a"}, []string{"a", "b"}},
		"two due dates":             {[]domain.TxnLink{link("1", "gym", 6, "a"), link("2", "gym", 5, "a")}, map[string]string{"gym|2026-04-05": "a", "gym|2026-04-06": ""}, []string{"a"}},
		"two of both":               {[]domain.TxnLink{link("1", "gym", 5, "a"), link("2", "gym", 5, "b"), link("3", "gym", 6, "a")}, map[string]string{"gym|2026-04-05": "b", "gym|2026-04-06": "a"}, []string{"a", "b"}},
		"the same twice":            {[]domain.TxnLink{link("1", "gym", 5, "a"), link("2", "gym", 5, "a")}, map[string]string{"gym|2026-04-05": "a"}, []string{"a"}},
		"a match without its bill":  {[]domain.TxnLink{{ID: "1", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"a"}}}, map[string]string{}, []string{"a"}},
		"something other than that": {[]domain.TxnLink{{ID: "1", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"a", "b"}}}, map[string]string{}, nil},
	} {
		for range 2 {
			got := MatchesOf(c.links)
			if !maps.Equal(got.ByDue, c.want) || !slices.Equal(slices.Sorted(maps.Keys(got.Taken)), c.taken) {
				t.Errorf("%s: %+v", name, got)
			}
			for key, txnID := range got.ByDue {
				if txnID == "" {
					continue
				}
				ref, ok := got.ByTxn[txnID]
				if !ok || billmatch.Key(ref.RecurringID, ref.Due) != key {
					t.Errorf("%s: ByTxn[%q] = %+v, want key %q", name, txnID, ref, key)
				}
			}
			slices.Reverse(c.links)
		}
	}
}
