// SPDX-License-Identifier: MIT

package accountview

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// oldSeries reproduces History.Series prior to the forward two-pointer sweep.
func oldSeries(h *History, asOf time.Time, days int) []int64 {
	if days <= 0 {
		return nil
	}
	first := dateutil.DayStart(asOf).AddDate(0, 0, -(days - 1))
	out := make([]int64, days)
	for d := range out {
		end := first.AddDate(0, 0, d+1)
		i := sort.Search(len(h.points), func(i int) bool { return !h.points[i].date.Before(end) })
		out[d] = h.sums[i]
	}
	return out
}

// TestHistorySeriesParityMatchesOriginal compares old binary-search Series against the forward
// sweep across random histories with equal dates, multiple timezones, future dates, and windows
// from 0 to 1000 days.
func TestHistorySeriesParityMatchesOriginal(t *testing.T) {
	locs := []*time.Location{
		time.UTC,
		time.FixedZone("UTC-5", -5*3600),
		time.FixedZone("UTC+9", 9*3600),
	}
	windows := []int{0, 1, 7, 90, 176, 365, 1000}
	for seed := range uint64(30) {
		rng := rand.New(rand.NewPCG(313+seed, 2026))
		asOf := time.Date(2026, 3, 18, 22, 30, 0, 0, locs[rng.IntN(len(locs))])
		acct := domain.Account{ID: "a1", OpeningBalance: money.New(int64(rng.IntN(500_000)-200_000), "USD")}
		n := rng.IntN(120)
		txns := make([]domain.Transaction, n)
		for i := range txns {
			loc := locs[rng.IntN(len(locs))]
			dayOff := rng.IntN(600) - 30 // includes future dates
			d := asOf.In(loc).AddDate(0, 0, -dayOff)
			txns[i] = domain.Transaction{
				ID:        fmt.Sprintf("t%03d", i%40), // force ID ties
				AccountID: "a1",
				Date:      time.Date(d.Year(), d.Month(), d.Day(), rng.IntN(24), rng.IntN(60), 0, 0, loc),
				Amount:    money.New(int64(rng.IntN(40)-20)*1000, "USD"),
			}
		}
		h := PrepareHistory(acct, txns)
		for _, days := range windows {
			got := h.Series(asOf, days)
			want := oldSeries(h, asOf, days)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d days %d: Series mismatch", seed, days)
			}
		}
	}
}
