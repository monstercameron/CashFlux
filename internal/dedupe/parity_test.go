// SPDX-License-Identifier: MIT

package dedupe

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// oldRow preserves the unoptimized row shape prior to precomputing day.
type oldRow struct {
	entry int
	domain.Transaction
}

// oldNear reproduces dedupe.near prior to 0ecfb52ba.
func oldNear(left, right map[alike][]oldRow, reason Reason) []pair {
	var out []pair
	for key, mine := range left {
		theirs := slices.Clone(right[key])
		slices.SortFunc(theirs, func(x, y oldRow) int {
			return cmp.Or(dayOf(x.Transaction).Compare(dayOf(y.Transaction)), x.entry-y.entry)
		})
		for _, l := range mine {
			first, last := dayOf(l.Transaction).AddDate(0, 0, -Near), dayOf(l.Transaction).AddDate(0, 0, Near)
			from, _ := slices.BinarySearchFunc(theirs, first, func(r oldRow, day time.Time) int { return dayOf(r.Transaction).Compare(day) })
			for _, r := range theirs[from:] {
				if dayOf(r.Transaction).After(last) {
					break
				}
				out = append(out, pair{a: min(l.entry, r.entry), b: max(l.entry, r.entry), days: daysApart(l.Transaction, r.Transaction), reason: reason})
			}
		}
	}
	return nearestFirst(out)
}

// TestNearParityMatchesOriginal compares oldNear and near across random left/right buckets
// covering boundary days (-Near-1, -Near, 0, +Near, +Near+1), equal days, entry-index ties,
// non-UTC timestamps, multiple currencies, and empty right buckets.
func TestNearParityMatchesOriginal(t *testing.T) {
	locs := []*time.Location{
		time.UTC,
		time.FixedZone("UTC-5", -5*3600),
		time.FixedZone("UTC+8", 8*3600),
	}
	currencies := []string{"USD", "EUR", "JPY", "usd"}
	reasons := []Reason{Days, BillDays, TransferAndFile}

	for seed := range uint64(30) {
		rng := rand.New(rand.NewPCG(491+seed, 2026))
		base := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
		left := map[alike][]row{}
		right := map[alike][]row{}
		oldLeft := map[alike][]oldRow{}
		oldRight := map[alike][]oldRow{}

		makeRow := func(entry int, key alike, dayOff int) (row, oldRow) {
			loc := locs[rng.IntN(len(locs))]
			d := base.AddDate(0, 0, dayOff)
			txn := domain.Transaction{
				ID:        fmt.Sprintf("t%d", entry),
				AccountID: key.account,
				Payee:     key.payee,
				Date:      time.Date(d.Year(), d.Month(), d.Day(), rng.IntN(24), rng.IntN(60), 0, 0, loc),
				Amount:    money.New(key.amount, key.currency),
			}
			return row{entry: entry, day: dayOf(txn)}, oldRow{entry: entry, Transaction: txn}
		}

		entry := 0
		nKeys := 3 + rng.IntN(5)
		for k := range nKeys {
			key := alike{
				account:  fmt.Sprintf("a%d", k%3),
				currency: currencies[k%len(currencies)],
				amount:   -int64(1000 * (1 + rng.IntN(4))),
				payee:    fmt.Sprintf("p%d", rng.IntN(2)),
			}
			nLeft := rng.IntN(8)
			for range nLeft {
				dayOff := []int{-Near - 2, -Near - 1, -Near, -1, 0, 1, Near, Near + 1, Near + 2}[rng.IntN(9)]
				r, o := makeRow(entry, key, dayOff)
				left[key] = append(left[key], r)
				oldLeft[key] = append(oldLeft[key], o)
				entry++
			}
			// Occasionally leave right[key] empty to test empty fast-path.
			if rng.IntN(5) == 0 {
				continue
			}
			nRight := rng.IntN(10)
			for range nRight {
				dayOff := []int{-Near - 2, -Near - 1, -Near, -1, 0, 1, Near, Near + 1, Near + 2}[rng.IntN(9)]
				r, o := makeRow(entry, key, dayOff)
				right[key] = append(right[key], r)
				oldRight[key] = append(oldRight[key], o)
				entry++
			}
		}

		reason := reasons[rng.IntN(len(reasons))]
		got := near(left, right, reason)
		want := oldNear(oldLeft, oldRight, reason)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d reason %v: near mismatch\ngot:  %v\nwant: %v", seed, reason, got, want)
		}
	}
}
