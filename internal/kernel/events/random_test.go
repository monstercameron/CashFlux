// SPDX-License-Identifier: MIT

package events_test

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// TestAnyEventAddsUp books anything on any days, in clocks from one end of the world to the other, and
// makes events over any stretch. Each event has the spending of its days, the first and the last
// included, its total is the sum of it, and taking an event away leaves every transaction there.
func TestAnyEventAddsUp(t *testing.T) {
	zones := []*time.Location{time.UTC, time.FixedZone("UTC-11", -11*60*60), time.FixedZone("UTC+14", 14*60*60)}
	edges, asked := 0, 0
	for seed := range uint64(60) {
		roll := rand.New(rand.NewPCG(seed, 0)).IntN // A failing seed fails again.
		f := kerneltest.New(t)
		f.Clock.Set(time.Date(2026, time.March, 18, roll(24), roll(60), 0, 0, zones[roll(3)]))
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			known := settings.Settings{BaseCurrency: "USD"}
			if err := json.Unmarshal([]byte(`{"EUR": 1.25}`), &known.FXRates); err != nil {
				return err
			}
			return kernel.PutSettings(tx, known)
		}}); err != nil {
			t.Fatal(err)
		}
		api := events.New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "salary", Kind: domain.KindIncome}, domain.Category{ID: "fun", Kind: domain.KindExpense})
		for _, currency := range []string{"USD", "EUR", "JPY"} {
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: currency, Name: currency, Currency: currency})
		}
		type booked struct {
			day    int
			amount money.Money
			counts bool
		}
		var all []booked
		for i := range 30 {
			currency, on := []string{"USD", "EUR", "JPY"}[roll(3)], 1+roll(20)
			amt := int64(4 * (roll(5_000) - 4_000))
			cat := []string{"", "fun"}[roll(2)]
			if amt > 0 {
				cat = []string{"", "fun", "salary"}[roll(3)]
			}
			one := domain.Transaction{ID: fmt.Sprint("t", i), AccountID: currency, CategoryID: cat, Amount: money.New(amt, currency)}
			// Midnight in UTC is how days are kept; an import can bring the hour and the zone of the bank.
			one.Date = time.Date(2026, time.March, on, roll(24), roll(60), 0, 0, zones[roll(3)])
			kerneltest.Seed(t, f, kernel.Transactions, one)
			all = append(all, booked{on, one.Amount, one.CategoryID != "salary"})
		}
		for i := range 4 {
			first := 1 + roll(20)
			last := first + roll(21-first)
			draft := events.Draft{ID: fmt.Sprint("e", i), Name: "Trip", FirstDay: day(first), LastDay: day(last)}
			sum, count, later, missing := new(big.Rat), 0, 0, []string(nil)
			for _, one := range all {
				if !one.counts || one.day < first || one.day > last {
					continue
				}
				if count++; one.day == first || one.day == last {
					edges++
				}
				if one.day > 18 { // dated after today (2026-03-18), so tagged but not counted yet
					later++
					continue
				}
				switch one.amount.Currency {
				case "USD":
					sum.Add(sum, big.NewRat(one.amount.Amount, 1))
				case "EUR":
					sum.Add(sum, big.NewRat(one.amount.Amount*5, 4))
				default:
					missing = []string{one.amount.Currency}
				}
			}
			tagged, err := api.Add(t.Context(), draft)
			if last-first >= 14 { // too long to take what is only on its days
				if tagged.Transactions != 0 {
					t.Fatalf("seed %d: from %d to %d took %d transactions without asking", seed, first, last, tagged.Transactions)
				}
				asked++
				tagged.Transactions = tagged.Proposed
				err = cmp.Or(err, takeAll(t, api, draft.ID))
			}
			if err != nil || tagged.Transactions != count {
				t.Fatalf("seed %d: from %d to %d are %d transactions, not %d (%v)", seed, first, last, count, tagged.Transactions, err)
			}
			got := page(t, api).Events
			at := slices.IndexFunc(got, func(row events.Row) bool { return row.ID == draft.ID })
			if net := got[at].Net; got[at].Transactions != count || got[at].Later != later || new(big.Rat).SetInt64(net.Amount.Amount).Cmp(sum) != 0 || !slices.Equal(net.Missing, missing) {
				t.Errorf("seed %d: from %d to %d are %+v, not %s of %d (%d later) without %v", seed, first, last, got[at], sum, count, later, missing)
			}
		}
		before := f.Store.Dump()["transactions"]
		for i := range 4 {
			if _, err := api.Remove(t.Context(), fmt.Sprint("e", i)); err != nil {
				t.Fatal(err)
			}
		}
		if !reflect.DeepEqual(before, f.Store.Dump()["transactions"]) || len(page(t, api).Events) != 0 || len(kerneltest.All(t, f, kernel.TxnLinks)) != 0 {
			t.Errorf("seed %d: taking the events away changed a transaction, or left something of an event", seed)
		}
	}
	if edges < 50 || asked < 10 {
		t.Errorf("only %d transactions are on a first or last day, and %d events are long: this tests too little", edges, asked)
	}
}

// takeAll answers that everything on the days of an event belongs to it.
func takeAll(t *testing.T, api events.API, id string) error {
	all, err := api.Choosing(t.Context(), id)
	if err != nil {
		return err
	}
	_, err = api.Choose(t.Context(), events.Choice{EventID: id, Take: refs(all, ids(all, events.Proposed)...)})
	return err
}

// TestAnyOverflowIsSaid adds up to five very large amounts. Either the total is exact, or the page
// says that it does not fit; it never shows a total that has turned over.
func TestAnyOverflowIsSaid(t *testing.T) {
	fits, over := 0, 0
	for seed := range uint64(80) {
		random := rand.New(rand.NewPCG(seed, 0))
		sum, sign := new(big.Int), int64(1-2*(seed%2))
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "USD", Name: "USD", Currency: "USD"})
		for i := range 5 {
			amount := sign * (random.Int64() / int64(1+seed%5))
			sum.Sub(sum, big.NewInt(amount)) // spend takes what was paid
			kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("t", i), 6, amount, "USD"))
		}
		api := events.New(f.Kernel)
		if _, err := api.Add(t.Context(), trip()); err != nil {
			t.Fatal(err)
		}
		got, err := api.Page(t.Context())
		if limit := big.NewInt(math.MaxInt64); sum.CmpAbs(limit) > 0 {
			over++
			f.Broken("amounts too large to add up", integrity.CheckBalance)
			if !errors.Is(err, money.ErrOverflow) {
				t.Errorf("seed %d: %s does not fit, and the page says %v", seed, sum, err)
			}
		} else if fits++; err != nil || got.Events[0].Net.Amount.Amount != sum.Int64() {
			t.Errorf("seed %d: got %+v (%v), want %s", seed, got.Events, err, sum)
		}
	}
	if fits < 5 || over < 5 {
		t.Errorf("%d totals fit and %d do not: this tests too little", fits, over)
	}
}
