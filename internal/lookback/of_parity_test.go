// SPDX-License-Identifier: MIT

package lookback

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// byDayOfTimes is how byDay was worked out before, with a time for each transaction.
func byDayOfTimes(all []domain.Transaction, asked Asked) []int {
	hasRange := !asked.From.IsZero() && !asked.To.IsZero()
	from, to := dateutil.CalendarDayUTC(asked.From), dateutil.CalendarDayUTC(asked.To)
	out := []int{}
	for i := range all {
		day := dateutil.CalendarDayUTC(all[i].Date)
		if asked.Account != nil && !asked.Account(all[i].AccountID) || hasRange && (day.Before(from) || day.After(to)) {
			continue
		}
		out = append(out, i)
	}
	slices.SortFunc(out, func(a, b int) int {
		return cmp.Or(dateutil.CalendarDayUTC(all[a].Date).Compare(dateutil.CalendarDayUTC(all[b].Date)), cmp.Compare(a, b))
	})
	return out
}

// mixedTransactions are transfers, splits, refunds, amounts in several currencies and one without a
// rate, corrections and rows that are left out, with days written down in several places.
func mixedTransactions(random *rand.Rand) ([]domain.Transaction, []domain.TxnLink) {
	zones := []*time.Location{time.UTC, time.UTC, time.FixedZone("west", -11*3600), time.FixedZone("east", 13*3600+1800)}
	codes := []string{"USD", "USD", "USD", "EUR", "XXX"}
	start := time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
	txns := make([]domain.Transaction, random.IntN(90))
	var links []domain.TxnLink
	for i := range txns {
		code := codes[random.IntN(len(codes))]
		amount := int64(random.IntN(20_000) - 14_000)
		t := domain.Transaction{ID: fmt.Sprint("t", i), AccountID: fmt.Sprint("a", random.IntN(4)), CategoryID: fmt.Sprint("c", random.IntN(5)), Amount: money.New(amount, code)}
		t.Date = start.Add(time.Duration(random.IntN(200*24)) * time.Hour).In(zones[random.IntN(len(zones))])
		if random.IntN(3) > 0 {
			t.Date = dateutil.CalendarDayUTC(t.Date)
		}
		switch random.IntN(12) {
		case 0:
			t.TransferAccountID = "a0"
		case 1, 2:
			t.Splits = []domain.CategorySplit{{CategoryID: "c1", Amount: money.New(amount/3, code)}, {CategoryID: "c2", Amount: money.New(amount-amount/3, code)}}
		case 3:
			t.ExcludeFromReports = true
		case 4:
			if i > 0 && amount > 0 {
				links = append(links, domain.TxnLink{ID: fmt.Sprint("l", i), Kind: domain.TxnLinkRefundPair, TxnIDs: []string{txns[random.IntN(i)].ID, t.ID}})
			}
		case 5:
			t.Date = time.Time{}
		}
		txns[i] = t
	}
	return txns, links
}

func TestDayNumberFollowsTheCalendar(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 5))
	for range 20_000 {
		zone := time.FixedZone("", random.IntN(28*3600)-14*3600)
		a := time.Unix(int64(random.IntN(1<<37))-1<<36, int64(random.IntN(1e9))).In(zone)
		b := a.Add(time.Duration(random.IntN(72)-36) * time.Hour).UTC()
		want := dateutil.CalendarDayUTC(a).Compare(dateutil.CalendarDayUTC(b))
		if got := cmp.Compare(dayNumber(a), dayNumber(b)); got != want {
			t.Fatalf("%v and %v compare as %d, want %d", a, b, got, want)
		}
	}
}

// A book that is limited afterwards is the one that was limited from the start.
func TestOfMatchesNew(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.0837})}
	today := time.Date(2026, 5, 20, 0, 0, 0, 0, time.UTC)
	found := 0
	for seed := range uint64(1500) {
		random := rand.New(rand.NewPCG(seed, 2))
		txns, links := mixedTransactions(random)
		var asked Asked
		if random.IntN(2) == 0 {
			asked.Account = func(id string) bool { return id != "a1" }
		}
		if random.IntN(2) == 0 {
			asked.Line = func(t domain.Transaction, line counted.Line) bool { return line.CategoryID == "c1" }
		}
		if random.IntN(2) == 0 {
			asked.From = today.AddDate(0, 0, -random.IntN(150))
			asked.To = asked.From.AddDate(0, 0, random.IntN(60)-5)
		}
		if got, want := byDay(txns, asked), byDayOfTimes(txns, asked); !slices.Equal(got, want) {
			t.Fatalf("seed %d: order %v, want %v", seed, got, want)
		}
		whole, err := New(txns, links, rates, today, Asked{})
		if err != nil {
			t.Fatal(err)
		}
		before := slices.Clone(whole.entries)
		want, err := New(txns, links, rates, today, asked)
		if err != nil {
			t.Fatal(err)
		}
		got, err := whole.Of(asked)
		if err != nil {
			t.Fatal(err)
		}
		found += len(want.entries)
		if len(got.entries)+len(want.entries) > 0 && !reflect.DeepEqual(got.entries, want.entries) {
			t.Fatalf("seed %d: entries\n%+v\nwant\n%+v", seed, got.entries, want.entries)
		}
		for back := range 6 {
			p := Month(today.AddDate(0, -back, 0))
			gotFlow, gotErr := got.Flow(p)
			wantFlow, wantErr := refFlow(want, p)
			if !reflect.DeepEqual(gotFlow, wantFlow) || (gotErr == nil) != (wantErr == nil) {
				t.Fatalf("seed %d: flow %+v %v, want %+v %v", seed, gotFlow, gotErr, wantFlow, wantErr)
			}
			gotScope, _ := got.Scope(p)
			if wantScope, _ := want.Scope(p); !reflect.DeepEqual(gotScope, wantScope) {
				t.Fatalf("seed %d: scope %+v, want %+v", seed, gotScope, wantScope)
			}
		}
		if !reflect.DeepEqual(whole.entries, before) {
			t.Fatalf("seed %d: the whole book changed", seed)
		}
	}
	if found < 10_000 {
		t.Errorf("only %d entries were compared", found)
	}
}

func BenchmarkNew(b *testing.B) {
	random := rand.New(rand.NewPCG(3, 3))
	end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	txns := make([]domain.Transaction, 3000)
	for i := range txns {
		txns[i] = domain.Transaction{ID: fmt.Sprint(i), AccountID: "a", CategoryID: "c", Date: end.AddDate(0, 0, -random.IntN(3650)), Amount: money.New(int64(random.IntN(9000)-8000), "USD")}
	}
	rates := currency.Rates{Base: "USD"}
	b.Run("New", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := New(txns, nil, rates, end, Asked{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	for name, order := range map[string]func([]domain.Transaction, Asked) []int{"order of numbers": byDay, "order of times": byDayOfTimes} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				order(txns, Asked{})
			}
		})
	}
}
