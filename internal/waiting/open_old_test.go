// SPDX-License-Identifier: MIT

package waiting_test

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

var places = []domain.Account{{ID: "checking", Currency: "USD"}, {ID: "fund", Currency: "USD"}, {ID: "card", Currency: "USD", Class: domain.ClassLiability}}

// between are the two sides of a transfer. The one that takes the money can be booked some days before the other.
func between(id, from, to string, amount int64, left, came int) []domain.Transaction {
	return []domain.Transaction{
		{ID: id + "-out", AccountID: from, TransferAccountID: to, TransferGroupID: id, Date: on(left), Amount: usd(-amount)},
		{ID: id + "-in", AccountID: to, TransferAccountID: from, TransferGroupID: id, Date: on(came), Amount: usd(amount)},
	}
}

// Open leaves out what cannot settle anything before it looks for the other sides. What stays open is what Made leaves of
// all transfers, from before the decisions too.
func TestOpenIsWhatAllTransfersLeave(t *testing.T) {
	account := func(id string) (domain.Account, bool) {
		i := slices.IndexFunc(places, func(a domain.Account) bool { return a.ID == id })
		return places[max(i, 0)], i >= 0
	}
	settled := 0
	for seed := range uint64(300) {
		random := rand.New(rand.NewPCG(seed, 11))
		today := on(5 + random.IntN(20))
		var transactions []domain.Transaction
		var moves []waiting.Move
		for i := range 1 + random.IntN(12) {
			came := 1 + random.IntN(28)
			sides := between(fmt.Sprintf("t%d", i), "checking", places[1+random.IntN(2)].ID, int64(1+random.IntN(4))*1000, max(came-random.IntN(3), 1), came)
			transactions = append(transactions, sides...)
			if !sides[0].Date.After(today) {
				moves = append(moves, waiting.Move{In: sides[1], Out: &sides[0]})
			}
		}
		slices.SortFunc(moves, func(a, b waiting.Move) int {
			return cmp.Or(a.Out.Date.Compare(b.Out.Date), a.In.Date.Compare(b.In.Date), cmp.Compare(a.In.ID, b.In.ID))
		})
		var decided []domain.Earmark
		for i := range 1 + random.IntN(4) {
			e := entry(fmt.Sprintf("e%d", i), "checking", places[1+random.IntN(2)].ID, int64(1+random.IntN(4))*1000, 1+random.IntN(20))
			if random.IntN(3) == 0 {
				e.KnownTxnIDs = []string{transactions[random.IntN(len(transactions))].ID}
			}
			decided = append(decided, e)
		}
		made, err := waiting.Made(decided, moves, account, rates)
		if err != nil {
			t.Fatal(err)
		}
		settled += len(made)
		want := slices.DeleteFunc(slices.Clone(decided), func(e domain.Earmark) bool { return slices.Contains(made, e.ID) })
		got, err := waiting.Open(decided, places, transactions, rates, today)
		if err != nil {
			t.Fatal(err)
		}
		if idsOf(got) != idsOf(want) {
			t.Fatalf("household %d: open are %s, want %s", seed, idsOf(got), idsOf(want))
		}
	}
	if settled < 100 {
		t.Errorf("only %d decisions were carried out, too few to compare", settled)
	}
}

// Home, Accounts, Allocate, Goals and Planning ask several times on every visit, so transfers of the past must cost
// next to nothing.
func TestOldTransfersCostNothing(t *testing.T) {
	work := func(old int) float64 {
		var transactions []domain.Transaction
		for i := range old {
			transactions = append(transactions, between(fmt.Sprintf("t%d", i), "checking", "fund", 1000, 1, 1)...)
		}
		decided := []domain.Earmark{entry("new", "checking", "fund", 1000, 10)}
		return testing.AllocsPerRun(5, func() {
			if open, err := waiting.Open(decided, places, transactions, rates, on(12)); err != nil || len(open) != 1 {
				t.Fatalf("open are %v, %v", open, err)
			}
		})
	}
	if few, many := work(1), work(2000); many > few {
		t.Errorf("with 2000 old transfers it takes %.0f allocations, with one %.0f", many, few)
	}
}
