// SPDX-License-Identifier: MIT

package transactions_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ownDetails is what each side of a transfer has of its own.
type ownDetails struct {
	Day              time.Time
	Note             string
	People           []string
	LeftOut, Cleared bool
	Size             int64
}

func ownOf(t domain.Transaction) ownDetails {
	people := slices.Sorted(slices.Values(t.Owners()))
	return ownDetails{t.Date, t.Note, append([]string{}, people...), t.ExcludeFromReports, t.Cleared, t.Amount.Abs().Amount}
}

// twoBanks joins two payments from two banks to a transfer, each with random details of its own.
func twoBanks(t *testing.T, rnd *rand.Rand) (*kerneltest.Fixture, transactions.API) {
	t.Helper()
	f, api := household(t)
	people := [][]string{{}, {"ana"}, {"ben"}, {"ana", "ben"}}
	side := func(id, account string, minor int64, code string) domain.Transaction {
		row := spent(id, "Bank "+id, "", day(2+rnd.IntN(12)), 0)
		row.AccountID, row.Amount = account, money.New(minor, code)
		row.Note, row.ExcludeFromReports = []string{"", "note of " + id, "the same"}[rnd.IntN(3)], rnd.IntN(2) == 0
		row.SetOwners(people[rnd.IntN(4)])
		if rnd.IntN(2) == 0 {
			row = row.MarkCleared(true, day(15))
		}
		return row
	}
	out, in := side("two-out", "checking", -100_00, "USD"), side("two-in", "savings", 100_00, "USD")
	if rnd.IntN(3) == 0 {
		in = side("two-in", "euro", 90_00, "EUR")
	}
	kerneltest.Seed(t, f, kernel.Transactions, out, in)
	pair := refs(t, api, "two-out", "two-in")
	done(t)(api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: pair[0], Other: &pair[1]}))
	for _, was := range []domain.Transaction{out, in} {
		same(t, "joining leaves "+was.ID+" its own", ownOf(record(t, f, kernel.Transactions, was.ID)), ownOf(was))
	}
	return f, api
}

// Whatever way a transfer is saved, the other side gets what was changed and keeps everything else, and Undo
// and Redo bring back both sides exactly. The expected sides are worked out here, detail by detail.
func TestOnlyWhatChangedGoesToTheOtherSide(t *testing.T) {
	people := [][]string{{}, {"ana"}, {"ben"}, {"ana", "ben"}}
	for seed := range uint64(120) {
		rnd := rand.New(rand.NewPCG(seed, 7))
		f, api := twoBanks(t, rnd)
		for step := range 4 {
			before := f.Store.Dump()
			ids := []string{"two-out", "two-in"}
			form, err := api.Form(t.Context(), ids[rnd.IntN(2)], transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			way := []string{"form", "bulk", "leave out"}[rnd.IntN(3)]
			if way != "form" && rnd.IntN(2) == 0 {
				form.Edit.ID, form.Edit.Stamp = "two-in", refs(t, api, "two-in")[0].Stamp // these change the side they are given
			}
			at := form.Edit.ID
			other := ids[1-slices.Index(ids, at)]
			prior := ownOf(record(t, f, kernel.Transactions, at))
			next, change := prior, transactions.Change{Transactions: refs(t, api, at)}
			if rnd.IntN(2) == 0 {
				next.LeftOut = !next.LeftOut
			}
			if way != "leave out" {
				if rnd.IntN(3) == 0 {
					next.Cleared = !next.Cleared
				}
				if rnd.IntN(3) == 0 {
					next.People = people[rnd.IntN(4)]
				}
			}
			if way == "form" {
				if rnd.IntN(3) == 0 {
					next.Day = day(2 + rnd.IntN(12))
				}
				if rnd.IntN(3) == 0 {
					next.Note = fmt.Sprint("changed ", step)
				}
				if rnd.IntN(3) == 0 {
					next.Size += 5_00
				}
			}
			want := map[string]ownDetails{at: next, other: wantOther(ownOf(record(t, f, kernel.Transactions, other)), prior, next, form.Edit.Received == nil)}
			var receipt kernel.Receipt
			switch way {
			case "form":
				e := form.Edit
				e.Day, e.Note, e.MemberIDs, e.LeftOut, e.Cleared, e.Amount = next.Day, next.Note, next.People, next.LeftOut, next.Cleared, size(next.Size)
				receipt = done(t)(api.Edit(t.Context(), e))
			case "bulk":
				change.LeftOut, change.Cleared, change.MemberIDs = &next.LeftOut, &next.Cleared, next.People
				receipt = done(t)(api.Change(t.Context(), change))
			default:
				receipt = done(t)(api.SetLeftOut(t.Context(), change.Transactions[0], next.LeftOut))
			}
			for id, details := range want {
				if got := ownOf(record(t, f, kernel.Transactions, id)); !reflect.DeepEqual(got, details) {
					t.Fatalf("seed %d step %d by %s from %s: %s has %+v, want %+v", seed, step, way, at, id, got, details)
				}
			}
			after := f.Store.Dump()
			undone := done(t)(f.Kernel.Undo(t.Context(), receipt))
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Fatalf("seed %d step %d by %s: undo is not exact", seed, step, way)
			}
			done(t)(f.Kernel.Undo(t.Context(), undone))
			if !reflect.DeepEqual(f.Store.Dump(), after) {
				t.Fatalf("seed %d step %d by %s: redo is not exact", seed, step, way)
			}
		}
	}
}

// wantOther is the other side after a change from prior to next.
func wantOther(other, prior, next ownDetails, oneCurrency bool) ownDetails {
	if !next.Day.Equal(prior.Day) {
		other.Day = next.Day
	}
	if next.Note != prior.Note {
		other.Note = next.Note
	}
	if !slices.Equal(next.People, prior.People) {
		other.People = next.People
	}
	if next.LeftOut != prior.LeftOut {
		other.LeftOut = next.LeftOut
	}
	if next.Cleared != prior.Cleared {
		other.Cleared = next.Cleared
	}
	if next.Size != prior.Size && oneCurrency {
		other.Size = next.Size
	}
	return other
}
