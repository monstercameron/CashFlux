// SPDX-License-Identifier: MIT

package transactions

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestFinishHitsSortsAsAStableSort(t *testing.T) {
	zones := []*time.Location{
		time.UTC,
		time.FixedZone("UTC-6", -6*3600),
		time.FixedZone("UTC+8", 8*3600),
	}
	rng := rand.New(rand.NewPCG(7, 13))
	for trial := range 50 {
		n := rng.IntN(40)
		in := make([]hit, n)
		for i := range n {
			day := 1 + rng.IntN(4)
			id := fmt.Sprintf("id-%d", rng.IntN(5))
			loc := zones[rng.IntN(len(zones))]
			in[i] = hit{
				Transaction: domain.Transaction{
					ID:     id,
					Payee:  fmt.Sprintf("seq-%d", i), // distinguishes equal (day, id) entries to verify stability
					Date:   time.Date(2026, 3, day, rng.IntN(24), rng.IntN(60), 0, 0, loc),
					Amount: money.New(-int64(i+1)*100, "USD"),
				},
			}
		}
		want := slices.Clone(in)
		slices.SortStableFunc(want, func(x, y hit) int { return newestFirst(x.Transaction, y.Transaction) })
		var b bucket
		for _, h := range in {
			b.found.add(h)
		}
		if err := (&filter{}).finishHits(&b); err != nil {
			t.Fatal(err)
		}
		if len(b.hits) != len(want) || len(want) > 0 && !reflect.DeepEqual(b.hits, want) {
			t.Fatalf("trial %d: the matches are not in the order of a stable sort", trial)
		}
	}
}
