// SPDX-License-Identifier: MIT

package recurdiscover

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// TestOneDayStopsWhenNoDayIsLeft shows that a long group of payments on all kinds of days is not read to
// its end: the page of bills asks this for every group there is.
func TestOneDayStopsWhenNoDayIsLeft(t *testing.T) {
	read := 0
	payments := func(yield func(time.Time) bool) {
		for i := range 500 {
			read++
			if !yield(time.Date(2026, 1, 5+11*i, 0, 0, 0, 0, time.UTC)) {
				return
			}
		}
	}
	if onOneDay(payments) {
		t.Fatal("payments every 11 days are on one day of the month")
	}
	if read > 3 {
		t.Errorf("%d payments were read, want at most 3", read)
	}
}

// TestOneDayIsTheDayThatIsNeverOff compares the answer with the sum of the days that all payments are off.
func TestOneDayIsTheDayThatIsNeverOff(t *testing.T) {
	random := rand.New(rand.NewPCG(8, 11))
	answers := map[bool]int{}
	for range 5000 {
		ds := make([]time.Time, random.IntN(8))
		due, moved := 1+random.IntN(31), random.IntN(3)
		for i := range ds {
			month := time.Date(2026, time.Month(1+i), 1, 0, 0, 0, 0, time.UTC)
			ds[i] = month.AddDate(0, 0, min(due, daysIn(month, 0))-1+random.IntN(moved+1))
		}
		var off [domain.LastDayOfMonth + 1]int
		for _, day := range ds {
			for i, found := range fits(day) {
				off[i] += found.off
			}
		}
		want := slices.Contains(off[1:], 0)
		answers[want]++
		if got := onOneDay(slices.Values(ds)); got != want {
			t.Fatalf("%v on one day: %v, want %v", ds, got, want)
		}
	}
	if min(answers[true], answers[false]) < 500 {
		t.Errorf("the random payments are too much alike: %v", answers)
	}
}
