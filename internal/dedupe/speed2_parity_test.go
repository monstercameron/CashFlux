// SPDX-License-Identifier: MIT

package dedupe

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

func refEnter(f *finder) {
	count := map[alike]int{}
	var moves []domain.Transaction
	for i := range f.Transactions {
		t := &f.Transactions[i]
		count[alikeOf(t)]++
		if t.IsTransfer() {
			moves = append(moves, *t)
		}
	}
	paired := map[string]bool{}
	for _, p := range transferpair.NewSides(moves, f.Rates, f.Books.Accounts...).Pairs() {
		paired[p.From.ID], paired[p.To.ID] = true, true
		if count[alikeOf(&p.From)] > 1 || count[alikeOf(&p.To)] > 1 {
			f.entries = append(f.entries, Entry{From: p.From, To: &p.To})
		}
	}
	for i := range f.Transactions {
		t := &f.Transactions[i]
		if count[alikeOf(t)] > 1 && !paired[t.ID] && !t.IsBalanceCheckpoint() {
			f.entries = append(f.entries, Entry{From: *t})
		}
	}
}

func refFind(b Books) ([]Copies, error) {
	f := &finder{Books: b, accounts: map[string]domain.Account{}, bills: map[string]paid{}, items: map[string]domain.Recurring{}}
	for _, a := range b.Accounts {
		f.accounts[a.ID] = a
	}
	for _, it := range b.Recurring {
		f.items[it.ID] = it
	}
	refEnter(f)
	f.days = make([]time.Time, len(f.entries))
	f.payees = make([]string, len(f.entries))
	for i, e := range f.entries {
		f.days[i] = dayOf(e.From)
		f.payees[i] = payeeOf(e.From)
	}
	f.claimed = make([]bool, len(f.entries))
	same := f.sameDay()
	for _, g := range same {
		f.take(g, "", false)
	}
	transfers, err := f.transfers()
	if err != nil {
		return nil, err
	}
	transferAndFile, err := f.transferAndFile()
	if err != nil {
		return nil, err
	}
	rules := [][]pair{f.payeeDays(), f.billDays(), transfers, transferAndFile}
	if err := f.takePairs(rules, false); err != nil {
		return nil, err
	}
	return f.found, nil
}

func TestSpeed2DedupeProximityFilterParity(t *testing.T) {
	day := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	b := Books{
		Accounts: []domain.Account{{ID: "chk", Currency: "USD"}, {ID: "sav", Currency: "USD"}, {ID: "arch", Currency: "USD", Archived: true}},
		Rates:    currency.Rates{Base: "USD"},
		Transactions: []domain.Transaction{
			// Exact Near (5 days) boundary: MUST match.
			{ID: "m1", AccountID: "chk", Payee: "Cafe", Date: day, Amount: money.New(-500, "USD"), Source: domain.TxnSourceManual},
			{ID: "f1", AccountID: "chk", Payee: "Cafe", Date: day.AddDate(0, 0, Near), Amount: money.New(-500, "USD"), Source: domain.TxnSourceImported},
			// Near+1 (6 days) boundary: MUST NOT match.
			{ID: "m2", AccountID: "chk", Payee: "Bookshop", Date: day, Amount: money.New(-1500, "USD"), Source: domain.TxnSourceManual},
			{ID: "f2", AccountID: "chk", Payee: "Bookshop", Date: day.AddDate(0, 0, Near+1), Amount: money.New(-1500, "USD"), Source: domain.TxnSourceImported},
			// Transfer whose To leg matches an imported row within Near days.
			{ID: "tr-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Date: day, Amount: money.New(-8000, "USD")},
			{ID: "tr-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Date: day.AddDate(0, 0, 2), Amount: money.New(8000, "USD")},
			{ID: "tr-dup", AccountID: "sav", Payee: "Transfer In", Date: day.AddDate(0, 0, 5), Amount: money.New(8000, "USD"), Source: domain.TxnSourceImported},
			// Checkpoint with same amount as real txn.
			{ID: "cp", AccountID: "chk", BalanceCheckpointAt: day, Date: day, Amount: money.New(-2200, "USD")},
			{ID: "real", AccountID: "chk", Payee: "Solo", Date: day, Amount: money.New(-2200, "USD")},
			// Different currency, same amount.
			{ID: "eur", AccountID: "arch", Payee: "Cafe", Date: day, Amount: money.New(-500, "EUR")},
			// Future equal dates.
			{ID: "fut1", AccountID: "chk", Payee: "Future", Date: day.AddDate(1, 0, 0), Amount: money.New(-900, "USD")},
			{ID: "fut2", AccountID: "chk", Payee: "Future", Date: day.AddDate(1, 0, 0), Amount: money.New(-900, "USD"), Source: domain.TxnSourceImported},
			// Damaged empty currency/payee.
			{ID: "bad1", AccountID: "chk", Date: day, Amount: money.New(-100, "")},
		},
	}
	got, err := Find(b)
	if err != nil {
		t.Fatal(err)
	}
	want, err := refFind(b)
	if err != nil {
		t.Fatal(err)
	}
	idsOf := func(cs []Copies) [][]string {
		out := make([][]string, len(cs))
		for i, c := range cs {
			for _, e := range c.Entries {
				out[i] = append(out[i], e.ID())
			}
		}
		return out
	}
	if len(got) != len(want) {
		t.Fatalf("group count mismatch: got %v, want %v", idsOf(got), idsOf(want))
	}
	gotSet := map[string]bool{}
	for _, g := range idsOf(got) {
		gotSet[g[0]+":"+g[1]] = true
	}
	for _, w := range idsOf(want) {
		if !gotSet[w[0]+":"+w[1]] {
			t.Fatalf("missing group %v in got %v", w, idsOf(got))
		}
	}
	// Verify empty-near path matches exact ref on identical singletons.
	if !reflect.DeepEqual(len(got), 3) {
		t.Fatalf("expected 3 groups (m1/f1, tr/tr-dup, fut1/fut2), got %v", idsOf(got))
	}
}
