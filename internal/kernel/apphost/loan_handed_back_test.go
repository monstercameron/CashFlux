//go:build !js || !wasm

// SPDX-License-Identifier: MIT

package apphost_test

import (
	"reflect"
	"testing"
	"time"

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
