// SPDX-License-Identifier: MIT

package transferpair

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Pair is a transfer with both its sides.
type Pair struct {
	// From is the side where the money left, To the one where it arrived.
	From, To domain.Transaction
}

// Pairs returns every transfer that has both its sides, in the order of the ids of From. A row is in one
// pair at most, so that two equal transfers on one day are two pairs. The result does not depend on the
// order of the rows.
func (s Sides) Pairs() []Pair { return s.PairsWith(func(string) bool { return true }) }

// PairsWith returns those of Pairs that have a row with a wanted id. The others are matched all the same,
// because which rows belong together depends on them, but they are not copied.
func (s Sides) PairsWith(wanted func(id string) bool) []Pair {
	ids := make([]string, 0, len(s.all))
	for id, i := range s.byID {
		if s.all[i].IsTransfer() {
			ids = append(ids, id)
		}
	}
	for id, t := range s.extra {
		if t.IsTransfer() {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	ordered := s
	ordered.alike = make(map[alikeSide][]string, len(s.alike))
	for side, rows := range s.alike {
		ordered.alike[side] = slices.Sorted(slices.Values(rows))
	}
	var out []Pair
	taken := make(map[string]bool, len(ids))
	for _, id := range ids {
		if taken[id] {
			continue
		}
		taken[id] = true
		other, ok := ordered.find(id, taken, nil)
		if !ok {
			continue
		}
		taken[other] = true
		if !wanted(id) && !wanted(other) {
			continue
		}
		from, _ := s.lookup(id)
		to, _ := s.lookup(other)
		pair := Pair{From: from, To: to}
		if isIncoming(&pair.From, s.accounts) {
			pair.From, pair.To = pair.To, pair.From
		}
		out = append(out, pair)
	}
	slices.SortFunc(out, func(a, b Pair) int { return strings.Compare(a.From.ID, b.From.ID) })
	return out
}
