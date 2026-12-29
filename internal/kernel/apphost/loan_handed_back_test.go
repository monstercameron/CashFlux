//go:build !js || !wasm

// SPDX-License-Identifier: MIT

package apphost_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

// payAndTakeBack presses Pay for a due date of the bill and undoes it at once. The app leaves that due date to the person
// from then on (#779), so money that came before is for it, and the entries stay as they were.
func payAndTakeBack(t *testing.T, f *kerneltest.Fixture, due time.Time) {
	t.Helper()
	before := f.Store.Dump()["transactions"]
	done, err := recurring.New(f.Kernel).Pay(t.Context(), recurring.Payment{ID: "bill", Due: due})
	if err != nil || done.Already {
		t.Fatalf("Pay for %s: already %v, %v", due.Format(time.DateOnly), done.Already, err)
	}
	if _, err := f.Undo(t.Context(), done.Receipt); err != nil {
		t.Fatal(err)
	}
	if after := f.Store.Dump()["transactions"]; !reflect.DeepEqual(after, before) {
		t.Fatalf("the Undo leaves\n%v\nwant\n%v", after, before)
	}
}

// A payment on March 28 is for April while the app is still going to book March, so its interest has the name of April.
// Whoever pays March and takes that back has it for March, with the interest that it has. April is charged by itself,
// once, whoever pays it: 5,000.00 costs 25.00, 3,525.00 costs 17.63 and 2,042.63 costs 10.21.
func TestADueDateThatIsHandedBackKeepsItsInterest(t *testing.T) {
	for name, pay := range map[string]func(t *testing.T, f *kerneltest.Fixture, id string, day time.Time){
		"by hand": func(t *testing.T, f *kerneltest.Fixture, id string, day time.Time) {
			payLoan(t, f, id, day, 1_500_00)
		},
		"by the app": func(t *testing.T, f *kerneltest.Fixture, _ string, _ time.Time) {
			if posted, err := recurring.New(f.Kernel).PostDue(t.Context()); err != nil || posted.Count != 1 {
				t.Fatalf("the app booked %d: %v", posted.Count, err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := bookedLoan(t)
			f.Clock.Set(in2026(3, 28).Add(12 * time.Hour))
			payLoan(t, f, "own", in2026(3, 28), 1_500_00)
			payAndTakeBack(t, f, in2026(3, 20))
			want := map[string]int64{"2026-03-28": -25_00}
			for _, month := range []time.Month{4, 5} {
				day := in2026(month, 20)
				f.Clock.Set(day.Add(12 * time.Hour))
				pay(t, f, month.String(), day)
				want[day.Format(time.DateOnly)] = map[time.Month]int64{4: -17_63, 5: -10_21}[month]
				if got := interestOn(t, f); !reflect.DeepEqual(got, want) {
					t.Errorf("after the payment of %s the interest is %v, want %v", month, got, want)
				}
			}
		})
	}
}

// The app booked March and is still going to book April when somebody pays on April 28. That payment is for May and has
// the interest of April and May: 3,525.00 costs 35.25. When April is paid and that is taken back, the payment is for
// April, and its entry stays. May has its interest with it, so the payment of May costs nothing.
func TestInterestOfTwoMonthsIsNotChargedAgain(t *testing.T) {
	f, step := bookedLoan(t)
	step(3, 20, false)
	f.Clock.Set(in2026(4, 28).Add(12 * time.Hour))
	payLoan(t, f, "own", in2026(4, 28), 1_500_00)
	want := map[string]int64{"2026-03-20": -25_00, "2026-04-28": -35_25}
	if got := interestOn(t, f); !reflect.DeepEqual(got, want) {
		t.Fatalf("the interest is %v, want %v", got, want)
	}
	payAndTakeBack(t, f, in2026(4, 20))
	f.Clock.Set(in2026(5, 20).Add(12 * time.Hour))
	payLoan(t, f, "may", in2026(5, 20), 500_00)
	if got := interestOn(t, f); !reflect.DeepEqual(got, want) {
		t.Errorf("after the payment of May the interest is %v, want %v", got, want)
	}
}

// The bill comes in two halves, on the 20th by hand and on the 25th by the app. The first half carries the interest of March.
// The payment of March 31 is for April as long as the app is going to book the second half, and costs 4,275.00 at half a
// percent. When that half is handed back the payment is for it, and April still has its interest: its payment costs nothing.
func TestInterestOfAPaymentThatBecomesTheSecondOneIsNotChargedAgain(t *testing.T) {
	f, _ := bookedLoan(t)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "first", Label: "First half", Amount: dollars(-750_00), Cadence: domain.CadenceMonthly, NextDue: in2026(3, 20), AccountID: "checking", PaysAccountID: "car", CreatedAt: in2026(3, 1)},
		domain.Recurring{ID: "bill", Label: "Second half", Amount: dollars(-750_00), Cadence: domain.CadenceMonthly, NextDue: in2026(3, 25), AccountID: "checking", PaysAccountID: "car", Autopost: true, CreatedAt: in2026(3, 1)})
	for id, day := range map[string]time.Time{"a": in2026(3, 20), "b": in2026(3, 31)} {
		f.Clock.Set(in2026(3, 31).Add(12 * time.Hour))
		payLoan(t, f, id, day, 750_00)
	}
	want := map[string]int64{"2026-03-20": -25_00, "2026-03-31": -21_38}
	if got := interestOn(t, f); !reflect.DeepEqual(got, want) {
		t.Fatalf("the interest is %v, want %v", got, want)
	}
	payAndTakeBack(t, f, in2026(3, 25))
	f.Clock.Set(in2026(4, 20).Add(12 * time.Hour))
	payLoan(t, f, "april", in2026(4, 20), 750_00)
	if got := interestOn(t, f); !reflect.DeepEqual(got, want) {
		t.Errorf("after the payment of April the interest is %v, want %v", got, want)
	}
}

// An edit is not an Undo: when the second half of March is removed, the payment of March 31 is for March, and the interest
// of April goes to the payment of April 20 that is left for it, with what somebody noted on it. 5,000.00 costs 25.00, and
// the 3,525.00 that are owed on April 20 cost 17.63.
func TestInterestGoesWithItsNoteToThePaymentThatIsLeft(t *testing.T) {
	f, _ := bookedLoan(t)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "first", Label: "First half", Amount: dollars(-750_00), Cadence: domain.CadenceMonthly, NextDue: in2026(3, 20), AccountID: "checking", PaysAccountID: "car", CreatedAt: in2026(3, 1)},
		domain.Recurring{ID: "bill", Label: "Second half", Amount: dollars(-750_00), Cadence: domain.CadenceMonthly, NextDue: in2026(3, 25), AccountID: "checking", PaysAccountID: "car", CreatedAt: in2026(3, 1)})
	f.Clock.Set(in2026(4, 20).Add(12 * time.Hour))
	payLoan(t, f, "a", in2026(3, 20), 750_00)
	second := payLoan(t, f, "b", in2026(3, 25), 750_00)
	payLoan(t, f, "c", in2026(3, 31), 750_00)
	payLoan(t, f, "d", in2026(4, 20), 750_00)
	of := func(day time.Time) (out domain.Transaction) {
		for _, row := range kerneltest.All(t, f, kernel.Transactions) {
			if row.AccountID == "car" && !row.IsTransfer() && row.Date.Equal(day) {
				out = row
			}
		}
		return out
	}
	april := of(in2026(3, 31))
	if april.Amount.Amount != -17_63 {
		t.Fatalf("the interest of March 31 is %v, want -17.63", april.Amount)
	}
	april.Note = "asked the bank"
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.note", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, april)
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(t.Context(), second); err != nil {
		t.Fatal(err)
	}
	if got, want := interestOn(t, f), map[string]int64{"2026-03-20": -25_00, "2026-04-20": -17_63}; !reflect.DeepEqual(got, want) {
		t.Errorf("the interest is %v, want %v", got, want)
	}
	if moved := of(in2026(4, 20)); moved.ID != april.ID || moved.Note != april.Note {
		t.Errorf("the interest of April is %+v, want that of before with its note", moved)
	}
}

// The entry of April 28 was booked before April was handed back, with the interest of April and May. That of June 20 was
// booked after it: April still lacks 800.00, so the payment of June 10 is for April, and that of June 20 is for the rest of
// it and the first one for June. The 2,810.25 that are owed then cost 14.05. No one view of the bills explains both entries,
// and still nothing is missing. So taking the last payment back and putting it back changes no entry.
func TestARedoAfterADueDateIsHandedBackIsExact(t *testing.T) {
	f, step := bookedLoan(t)
	step(3, 20, false)
	on := func(day time.Time, id string, amount int64) kernel.Receipt {
		f.Clock.Set(day.Add(12 * time.Hour))
		return payLoan(t, f, id, day, amount)
	}
	on(in2026(4, 28), "own", 700_00)
	payAndTakeBack(t, f, in2026(4, 20))
	on(in2026(6, 10), "part", 50_00)
	before := f.Store.Dump()["transactions"]
	last := on(in2026(6, 20), "last", 900_00)
	want, after := map[string]int64{"2026-03-20": -25_00, "2026-04-28": -35_25, "2026-06-20": -14_05}, f.Store.Dump()["transactions"]
	if got := interestOn(t, f); !reflect.DeepEqual(got, want) {
		t.Fatalf("the interest is %v, want %v", got, want)
	}
	back, err := f.Undo(t.Context(), last)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.Store.Dump()["transactions"], before) {
		t.Errorf("after the Undo the interest is %v, want the records of before", interestOn(t, f))
	}
	if _, err := f.Undo(t.Context(), back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.Store.Dump()["transactions"], after) {
		t.Errorf("after the Redo the interest is %v, want %v and the same records", interestOn(t, f), want)
	}
}
