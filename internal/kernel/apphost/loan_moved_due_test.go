// SPDX-License-Identifier: MIT

package apphost_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// interestNamed is the interest of the loan by the due date in its name and the day on which it is booked.
func interestNamed(t *testing.T, f *kerneltest.Fixture) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if month, ok := strings.CutPrefix(row.ID, repay.InterestPrefix+"car-"); ok {
			out[month+" on "+row.Date.Format("01-02")] = row.Amount.Amount
		}
	}
	return out
}

// The loan of $5,000.00 at 6 % is due on the 20th, with $1,500.00 each time. The due date of March is put on another day,
// skipped or marked, and paid late, early or twice. The interest belongs to the due date that the money is for, by its day
// in the rhythm, wherever it was put: 5,000.00 cost 25.00, 3,525.00 cost 17.63 and 2,042.63 cost 10.21.
func TestInterestBelongsToTheDueDateWhereverItWasPut(t *testing.T) {
	march, april, may := in2026(3, 20), in2026(4, 20), in2026(5, 20)
	type paid struct {
		day    time.Time
		amount int64
	}
	whole := func(days ...time.Time) (out []paid) {
		for _, day := range days {
			out = append(out, paid{day, 1_500_00})
		}
		return out
	}
	move := func(to time.Time) func(recurring.API) (kernel.Receipt, error) {
		return func(s recurring.API) (kernel.Receipt, error) { return s.Move(t.Context(), "bill", march, to) }
	}
	for name, c := range map[string]struct {
		does func(recurring.API) (kernel.Receipt, error)
		pays []paid
		want map[string]int64
		// without is what it is once that is undone, when it is something else.
		without map[string]int64
	}{
		"moved earlier, paid on that day": {does: move(in2026(3, 12)), pays: whole(in2026(3, 12), april), want: map[string]int64{"2026-03 on 03-12": -25_00, "2026-04 on 04-20": -17_63}},
		"moved earlier, paid late":        {does: move(in2026(3, 12)), pays: whole(in2026(3, 31), april), want: map[string]int64{"2026-03 on 03-31": -25_00, "2026-04 on 04-20": -17_63}},
		"moved later, paid late":          {does: move(in2026(3, 23)), pays: whole(in2026(3, 31), april), want: map[string]int64{"2026-03 on 03-31": -25_00, "2026-04 on 04-20": -17_63}},
		"moved into the next month":       {does: move(in2026(4, 2)), pays: whole(in2026(4, 5), april), want: map[string]int64{"2026-03 on 04-05": -25_00, "2026-04 on 04-20": -17_63}},
		"moved into the next month, paid on the old day": {does: move(in2026(4, 2)), pays: whole(march, april, may),
			want: map[string]int64{"2026-03 on 03-20": -25_00, "2026-04 on 04-20": -17_63, "2026-05 on 05-20": -10_21}},
		// The first payment is for April then, and the one of April 20 is on top: 2,025.00 cost 10.13 in May.
		"skipped": {does: func(s recurring.API) (kernel.Receipt, error) { return s.Skip(t.Context(), "bill", march) }, pays: whole(in2026(3, 31), april, may),
			want:    map[string]int64{"2026-04 on 03-31": -25_00, "2026-05 on 05-20": -10_13},
			without: map[string]int64{"2026-03 on 03-31": -25_00, "2026-04 on 04-20": -17_63, "2026-05 on 05-20": -10_21}},
		"marked as paid": {does: func(s recurring.API) (kernel.Receipt, error) { return s.MarkPaid(t.Context(), "recurring:bill", march) }, pays: whole(in2026(3, 31), april, may),
			want:    map[string]int64{"2026-04 on 03-31": -25_00, "2026-05 on 05-20": -10_13},
			without: map[string]int64{"2026-03 on 03-31": -25_00, "2026-04 on 04-20": -17_63, "2026-05 on 05-20": -10_21}},
		// 3,525.00 are owed on March 31. That payment is the first one for April, and the rest of April costs nothing.
		"moved, paid, and a second payment": {does: move(in2026(3, 23)), pays: []paid{{in2026(3, 23), 1_500_00}, {in2026(3, 31), 500_00}, {april, 1_000_00}, {may, 1_500_00}},
			want: map[string]int64{"2026-03 on 03-23": -25_00, "2026-04 on 03-31": -17_63, "2026-05 on 05-20": -10_21}},
	} {
		t.Run(name, func(t *testing.T) {
			f := billByHand(t)
			f.Clock.Set(in2026(3, 10).Add(12 * time.Hour))
			put, err := c.does(recurring.New(f.Kernel))
			if err != nil {
				t.Fatal(err)
			}
			for i, p := range c.pays {
				f.Clock.Set(p.day.Add(12 * time.Hour))
				payLoan(t, f, string(rune('a'+i)), p.day, p.amount)
			}
			if got := interestNamed(t, f); !reflect.DeepEqual(got, c.want) {
				t.Errorf("the interest is %v, want %v", got, c.want)
			}
			// Taking it back after the payments, and putting it back, ends where it was.
			rows := f.Store.Dump()["transactions"]
			back, err := f.Undo(t.Context(), put)
			if err != nil {
				t.Fatal(err)
			}
			if c.without == nil {
				c.without = c.want
			}
			if got := interestNamed(t, f); !reflect.DeepEqual(got, c.without) {
				t.Errorf("without it the interest is %v, want %v", got, c.without)
			}
			if _, err := f.Undo(t.Context(), back); err != nil {
				t.Fatal(err)
			}
			if got := f.Store.Dump()["transactions"]; !reflect.DeepEqual(got, rows) {
				t.Errorf("after Undo and Redo the interest is %v, want %v and the same records", interestNamed(t, f), c.want)
			}
		})
	}
}
