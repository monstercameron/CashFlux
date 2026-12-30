// SPDX-License-Identifier: MIT

package loans_test

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
)

// Random payments of a loan with taxes come and go, and then one of those changes is undone. Interest, taxes and
// insurance are those of a household in which the change, and what the Undo takes along, never happened. Taxes
// also depend on the order of what happened, so for them it is enough to have what the forms leave when somebody
// does the same by hand. Putting the Undo back restores every record.
func TestTheSharesAfterAnUndoAreThoseWithoutTheChange(t *testing.T) {
	type step struct {
		put    []domain.Transaction
		remove []string
	}
	compared, mended := 0, 0
	for seed := range uint64(400) {
		rng := rand.New(rand.NewPCG(seed, 5))
		loan := carLoan()
		if seed%2 == 1 {
			loan.Type, loan.PaymentIncludes = domain.TypeMortgage, ptr(usd(120_00))
		}
		f := household(t, loan)
		var steps []step
		var entries []string
		paid := map[string]time.Time{}
		for i := range 2 + rng.IntN(5) {
			var s step
			if ids := slices.Sorted(maps.Keys(paid)); len(ids) > 0 && rng.IntN(3) == 0 {
				id := ids[rng.IntN(len(ids))]
				s.remove = []string{id, id + "-out"}
				delete(paid, id)
			} else {
				id := fmt.Sprintf("p%d", i)
				paid[id] = on(time.Month(2+rng.IntN(4)), []int{5, 20}[rng.IntN(2)])
				s.put = pays(id, "car", paid[id], 620_00)
			}
			steps, entries = append(steps, s), append(entries, change(t, f, s.put, s.remove...).EntryID)
			f.Clock.Set(f.Now().Add(time.Minute))
		}
		before := f.Store.Dump()["transactions"]
		was := extras(t, f, "car")
		var taken []string
		payments := func(f *kerneltest.Fixture) map[string]domain.Transaction {
			out := map[string]domain.Transaction{}
			for _, row := range kerneltest.All(t, f, kernel.Transactions) {
				if row.IsTransfer() {
					out[row.ID] = row
				}
			}
			return out
		}
		there := payments(f)
		undone, err := f.Reverse(t.Context(), entries[rng.IntN(len(entries))], func(_ *kernel.Tx, reversal kernel.Reversal) error {
			for _, e := range reversal.Entries {
				taken = append(taken, e.ID)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		without := household(t, loan)
		for i, s := range steps {
			if !slices.Contains(taken, entries[i]) {
				change(t, without, s.put, s.remove...)
			}
		}
		// The same with the form: what is gone is removed, and what is back is added.
		hand, then := household(t, loan), payments(f)
		for _, s := range steps {
			change(t, hand, s.put, s.remove...)
		}
		var put []domain.Transaction
		var remove []string
		for id, row := range then {
			if _, ok := there[id]; !ok {
				put = append(put, row)
			}
		}
		for id := range there {
			if _, ok := then[id]; !ok {
				remove = append(remove, id)
			}
		}
		change(t, hand, put, remove...)
		byHand := byMonth(extras(t, hand, "car"))
		got, want := byMonth(extras(t, f, "car")), byMonth(extras(t, without, "car"))
		if !reflect.DeepEqual(got, want) && (seed%2 == 0 || !reflect.DeepEqual(got, byHand)) {
			t.Errorf("seed %d: after the undo %v, without the change %v, by hand %v (it was %v)", seed, got, want, byHand, was)
		}
		compared++
		if !reflect.DeepEqual(was, got) {
			mended++
		}
		if _, err := f.Undo(t.Context(), undone); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		if back := f.Store.Dump()["transactions"]; !reflect.DeepEqual(back, before) {
			t.Errorf("seed %d: put back it is\n%v\nand was\n%v", seed, back, before)
		}
	}
	if mended < compared/3 {
		t.Errorf("only %d of %d changed the shares, so this shows little", mended, compared)
	}
}

// byMonth adds up the taxes and insurance of a month: the names of two in one month depend on their order.
func byMonth(entries map[string]int64) map[string]int64 {
	out := map[string]int64{}
	for id, amount := range entries {
		out[strings.TrimSuffix(id, "-next")] += amount
	}
	return out
}

// The payments of an earlier version have no interest next to them, and an Undo that brings one back adds none.
func TestAnUndoBooksNothingForAPaymentWithoutInterest(t *testing.T) {
	f := household(t, carLoan())
	kerneltest.Seed(t, f, kernel.Transactions, pays("old", "car", on(3, 5), 620_00)...)
	removed := change(t, f, nil, "old", "old-out")
	change(t, f, pays("new", "car", on(5, 5), 620_00))
	if _, err := f.Reverse(t.Context(), removed.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := extras(t, f, "car"); len(got) != 1 || got["loan-interest-car-2026-05"] == 0 {
		t.Errorf("the interest is %v", got)
	}
}

// What somebody noted on the taxes and insurance comes back with them, also when other payments came later.
func TestAnUndoBringsTaxesBackAsTheyWere(t *testing.T) {
	loan := carLoan()
	loan.Type, loan.PaymentIncludes = domain.TypeMortgage, ptr(usd(120_00))
	f := household(t, loan)
	change(t, f, pays("march", "car", on(3, 5), 620_00))
	const id = "loan-included-car-2026-03"
	taxes := func() domain.Transaction {
		t.Helper()
		rows := kerneltest.All(t, f, kernel.Transactions)
		i := slices.IndexFunc(rows, func(row domain.Transaction) bool { return row.ID == id })
		if i < 0 {
			t.Fatalf("the taxes of March are missing: %v", extras(t, f, "car"))
		}
		return rows[i]
	}
	noted := taxes()
	noted.Desc = "County taxes"
	change(t, f, []domain.Transaction{noted})
	removed := change(t, f, nil, "march", "march-out")
	change(t, f, pays("may", "car", on(5, 5), 620_00))
	if _, err := f.Reverse(t.Context(), removed.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if row := taxes(); row.Desc != "County taxes" || row.Amount != noted.Amount {
		t.Errorf("the taxes came back as %q, %v", row.Desc, row.Amount)
	}
}

// A sync brings what another device entered earlier, after what this one did by its clock. An Undo of the latest
// change then finds a payment that nobody counted, and ends with what somebody has who entered it all in order.
func TestAnUndoCountsWhatASyncBrought(t *testing.T) {
	loan := carLoan()
	loan.Type, loan.PaymentIncludes = domain.TypeMortgage, ptr(usd(120_00))
	for name, c := range map[string]struct {
		before  []domain.Transaction // known to both
		does    func(f *kerneltest.Fixture) kernel.Receipt
		brought []domain.Transaction // by the sync
		left    []domain.Transaction // of what this device did, after the Undo
	}{
		"an older payment": {
			does: func(f *kerneltest.Fixture) kernel.Receipt {
				change(t, f, pays("own", "car", on(5, 28), 620_00))
				return change(t, f, nil, "own", "own-out")
			}, brought: pays("other", "car", on(4, 14), 620_00), left: pays("own", "car", on(5, 28), 620_00),
		},
		"a payment of the same month": {
			does: func(f *kerneltest.Fixture) kernel.Receipt {
				return change(t, f, pays("own", "car", on(5, 9), 620_00))
			}, brought: pays("other", "car", on(5, 14), 620_00),
		},
		"the second part": {
			before: pays("part", "car", on(5, 3), 310_00),
			does: func(f *kerneltest.Fixture) kernel.Receipt {
				return change(t, f, pays("own", "car", on(5, 17), 620_00))
			}, brought: pays("other", "car", on(5, 17), 620_00),
		},
	} {
		t.Run(name, func(t *testing.T) {
			want := household(t, loan)
			for _, rows := range [][]domain.Transaction{c.before, c.brought, c.left} {
				if len(rows) > 0 {
					change(t, want, rows)
				}
			}
			f, other := household(t, loan), household(t, loan)
			if len(c.before) > 0 {
				change(t, f, c.before)
				change(t, other, c.before)
			}
			change(t, other, c.brought)
			did := c.does(f)
			for _, row := range kerneltest.All(t, other, kernel.Transactions) {
				if !slices.ContainsFunc(kerneltest.All(t, f, kernel.Transactions), func(own domain.Transaction) bool { return own.ID == row.ID }) {
					kerneltest.Seed(t, f, kernel.Transactions, row) // sync starts no reaction
				}
			}
			if _, err := f.Reverse(t.Context(), did.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
				t.Fatal(err)
			}
			if got, want := extras(t, f, "car"), extras(t, want, "car"); !reflect.DeepEqual(got, want) {
				t.Errorf("booked are %v, want %v", got, want)
			}
		})
	}
}

// The interest of an earlier version can be another one than this app works out. An Undo right after a change
// brings it back as it was.
func TestAnUndoRightAfterAChangeKeepsOldInterest(t *testing.T) {
	f := household(t, carLoan())
	kerneltest.Seed(t, f, kernel.Transactions, append(pays("old", "car", on(5, 5), 620_00),
		domain.Transaction{ID: may, AccountID: "car", Date: on(5, 5), Desc: "Interest, estimated", Amount: usd(-77_00)})...)
	did := change(t, f, pays("older", "car", on(4, 5), 620_00))
	if got := extras(t, f, "car"); got[may] == -77_00 {
		t.Fatal("the older payment did not change the interest after it, so this shows nothing")
	}
	if _, err := f.Reverse(t.Context(), did.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
		t.Fatal(err)
	}
	expect(t, f, "after the Undo", map[string]int64{may: -77_00})
}

// Somebody deletes the interest of a month and then its payment. The Undo in the
// message of the first finds no payment that the interest belongs to. (The one in Activity brings both back.)
func TestAnUndoBringsNoInterestBackWithoutAPayment(t *testing.T) {
	f := household(t, carLoan())
	change(t, f, pays("may", "car", on(5, 5), 620_00))
	deleted := change(t, f, nil, may)
	f.Clock.Set(time.Date(2026, 6, 20, 13, 0, 0, 0, time.UTC))
	change(t, f, nil, "may", "may-out")
	if _, err := f.Undo(t.Context(), deleted); err != nil {
		t.Fatal(err)
	}
	expect(t, f, "after the Undo", map[string]int64{})
}

// A payment of another device comes with a sync, and the app works the interest of later months out again. Taking that
// back brings the interest of before back, to the cent, also from Activity, and again after putting it back.
func TestTheInterestOfBeforeComesBack(t *testing.T) {
	for _, way := range []string{"message", "history"} {
		t.Run(way, func(t *testing.T) {
			f := household(t, carLoan())
			change(t, f, pays("may", "car", on(5, 5), 620_00))
			change(t, f, pays("june", "car", on(6, 5), 620_00))
			kerneltest.Seed(t, f, kernel.Transactions, pays("april", "car", on(4, 5), 3000_00)...)
			rows := func() map[string]string { return f.Store.Dump()["transactions"] }
			before := rows()
			settled, err := loans.NewOld(f.Kernel).Settle(t.Context(), []string{"april"})
			if err != nil {
				t.Fatal(err)
			}
			after := rows()
			if reflect.DeepEqual(before, after) {
				t.Fatal("nothing to take back")
			}
			if way == "history" {
				reverse(t, f, settled)
			} else if settled, err = f.Undo(t.Context(), settled); err != nil {
				t.Fatal(err)
			}
			if got := rows(); !reflect.DeepEqual(got, before) {
				t.Errorf("after the Undo: %v, want %v", got, before)
			}
			if way == "message" {
				if _, err := f.Undo(t.Context(), settled); err != nil || !reflect.DeepEqual(rows(), after) {
					t.Errorf("after the Redo: %v, want %v, %v", rows(), after, err)
				}
			}
		})
	}
}
