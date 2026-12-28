// SPDX-License-Identifier: MIT

package accountview

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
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
		i := sort.Search(len(h.points), func(i int) bool { return h.points[i].second >= end.Unix() })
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

// oneHistory is PrepareHistory as it was when it kept the date and the id of every transaction.
func oneHistory(account domain.Account, transactions []domain.Transaction) (dates []time.Time, sums []int64, overflowed bool) {
	type point struct {
		date   time.Time
		id     string
		amount int64
	}
	var points []point
	for _, txn := range transactions {
		if txn.AccountID == account.ID {
			amount := txn.Amount.Amount
			if txn.Amount.Currency != account.Currency {
				amount = 0 // it is in no balance
			}
			points = append(points, point{txn.Date, txn.ID, amount})
		}
	}
	sort.SliceStable(points, func(i, j int) bool {
		if points[i].date.Equal(points[j].date) {
			return points[i].id < points[j].id
		}
		return points[i].date.Before(points[j].date)
	})
	sums = []int64{account.OpeningBalance.Amount}
	for i, point := range points {
		next, err := money.Add(sums[i], point.amount)
		if err != nil {
			overflowed = true
			next = sums[i] + point.amount
		}
		dates, sums = append(dates, point.date), append(sums, next)
	}
	return dates, sums, overflowed
}

// randomLedger has accounts without transactions, transactions of unknown accounts, equal dates and ids,
// zero dates, fractions of a second and amounts that do not fit when they are added up.
func randomLedger(seed uint64) ([]domain.Account, []domain.Transaction) {
	rng := rand.New(rand.NewPCG(seed, 99))
	locs := []*time.Location{time.UTC, time.FixedZone("UTC-11", -11*3600), time.FixedZone("UTC+14", 14*3600)}
	accounts := make([]domain.Account, 1+rng.IntN(6))
	for i := range accounts {
		accounts[i] = domain.Account{ID: fmt.Sprintf("a%d", i), Currency: "USD", OpeningBalance: money.New(rng.Int64N(900_000)-300_000, "USD")}
	}
	if seed%5 == 0 { // the same account twice, with another opening balance
		accounts = append(accounts, domain.Account{ID: "a0", Currency: "USD", OpeningBalance: money.New(77, "USD")})
	}
	transactions := make([]domain.Transaction, rng.IntN(90))
	for i := range transactions {
		date := time.Date(2026, 3, 1+rng.IntN(25), rng.IntN(24), rng.IntN(3), rng.IntN(2), rng.IntN(3), locs[rng.IntN(len(locs))])
		if rng.IntN(20) == 0 {
			date = time.Time{}
		}
		amount := rng.Int64N(200_000) - 100_000
		if seed%7 == 0 && rng.IntN(4) == 0 {
			amount = math.MaxInt64 / 2 * (1 - 2*rng.Int64N(2))
		}
		transactions[i] = domain.Transaction{
			ID: fmt.Sprintf("t%d", rng.IntN(40)), AccountID: fmt.Sprintf("a%d", rng.IntN(8)), Date: date,
			Amount: money.New(amount, []string{"USD", "EUR"}[rng.IntN(2)]),
		}
	}
	return accounts, transactions
}

func TestPrepareHistoriesMatchesOneByOne(t *testing.T) {
	overflows := 0
	for seed := range uint64(500) {
		accounts, transactions := randomLedger(seed)
		histories := PrepareHistories(accounts, transactions)
		for i, account := range accounts {
			h := histories[i]
			dates, sums, overflowed := oneHistory(account, transactions)
			if overflowed {
				overflows++
			}
			if !reflect.DeepEqual(h.sums, sums) || h.Overflowed() != overflowed || len(h.points) != len(dates) {
				t.Fatalf("seed %d, %s: %v %v, want %v %v", seed, account.ID, h.sums, h.overflowed, sums, overflowed)
			}
			for j, date := range dates {
				if h.points[j].second != date.Unix() {
					t.Fatalf("seed %d, %s: point %d is at %d, want %s", seed, account.ID, j, h.points[j].second, date)
				}
			}
			first, begun := h.FirstDay()
			if want, wantBegun := ledger.FirstDay([]domain.Account{{ID: account.ID}}, transactions); !first.Equal(want) || begun != wantBegun {
				t.Fatalf("seed %d, %s: begins %s %v, want %s %v", seed, account.ID, first, begun, want, wantBegun)
			}
		}
	}
	if overflows == 0 {
		t.Error("no balance was too large")
	}
}
