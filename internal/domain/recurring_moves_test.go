// SPDX-License-Identifier: MIT

package domain

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

func namesOf(payments []Payment) []string {
	var out []string
	for _, p := range payments {
		out = append(out, p.Scheduled.Format(time.DateOnly)+">"+p.Day.Format(time.DateOnly))
	}
	return out
}

func TestAMovedPaymentLeavesTheRhythmAlone(t *testing.T) {
	rent := Recurring{Cadence: CadenceMonthly, NextDue: utcDay(2026, time.December, 31)}
	moved := rent.Move(rent.NextDue, utcDay(2027, time.January, 4))
	if len(rent.Moves) != 0 {
		t.Error("the item that was moved from has changed")
	}
	for _, c := range []struct {
		from, until time.Time
		want        []string
	}{
		{utcDay(2026, time.December, 1), utcDay(2026, time.December, 31), nil},
		{utcDay(2027, time.January, 1), utcDay(2027, time.February, 28), []string{"2026-12-31>2027-01-04", "2027-01-31>2027-01-31", "2027-02-28>2027-02-28"}},
	} {
		if got := namesOf(moved.OpenPayments(c.from, c.until)); !slices.Equal(got, c.want) {
			t.Errorf("open from %s: %v", c.from.Format(time.DateOnly), got)
		}
	}
	if got := namesOf(moved.Payments(utcDay(2026, time.November, 1), utcDay(2027, time.January, 4))); !slices.Equal(got, []string{"2026-11-30>2026-11-30", "2026-12-31>2027-01-04"}) {
		t.Errorf("with the one before: %v", got)
	}
	if got := namesOf(moved.MovedIn(time.Time{}, utcDay(2027, time.March, 1))); !slices.Equal(got, []string{"2026-12-31>2027-01-04"}) {
		t.Errorf("moved in: %v", got)
	}
	if got := namesOf(moved.MovedOut(utcDay(2026, time.December, 1), utcDay(2026, time.December, 31))); !slices.Equal(got, []string{"2026-12-31>2027-01-04"}) {
		t.Errorf("moved out: %v", got)
	}
	if moved.MovedOut(utcDay(2027, time.January, 1), utcDay(2027, time.January, 31)) != nil || rent.MovedIn(time.Time{}, utcDay(2030, 1, 1)) != nil {
		t.Error("something moved that did not")
	}
	if !moved.MovedAway(rent.NextDue) || moved.MovedAway(utcDay(2027, time.January, 31)) {
		t.Error("the wrong payment is moved away")
	}
	for day, want := range map[time.Time]time.Time{utcDay(2027, time.January, 4): rent.NextDue, rent.NextDue: rent.NextDue, utcDay(2027, time.January, 5): utcDay(2027, time.January, 5)} {
		if got := moved.ScheduledOn(day); !got.Equal(want) {
			t.Errorf("what is due on %s is called %s", day.Format(time.DateOnly), got.Format(time.DateOnly))
		}
	}

	next := moved.Advance()
	if !next.NextDue.Equal(utcDay(2027, time.January, 31)) || next.Moves != nil {
		t.Errorf("after paying it: %+v", next)
	}
	if back := moved.Move(rent.NextDue, rent.NextDue); back.Moves != nil {
		t.Errorf("put back: %+v", back.Moves)
	}
	if again := moved.Move(rent.NextDue, utcDay(2027, time.January, 6)); len(again.Moves) != 1 || !again.Moves[0].To.Equal(utcDay(2027, time.January, 6)) {
		t.Errorf("moved again: %+v", again.Moves)
	}
	if later := moved.Move(utcDay(2027, time.January, 31), utcDay(2027, time.February, 2)); len(later.Moves) != 1 || !later.Moves[0].From.Equal(utcDay(2027, time.January, 31)) {
		t.Errorf("a move that is used up stays: %+v", later.Moves)
	}
}

func TestTheNextPaymentIsTheOneThatIsDueNext(t *testing.T) {
	item := Recurring{Cadence: CadenceMonthly, NextDue: utcDay(2026, time.March, 28)}.Move(utcDay(2026, time.March, 28), utcDay(2026, time.April, 2))
	for from, want := range map[time.Time]string{
		utcDay(2026, time.March, 1): "2026-03-28>2026-04-02", utcDay(2026, time.April, 2): "2026-03-28>2026-04-02", utcDay(2026, time.April, 3): "2026-04-28>2026-04-28",
	} {
		if p, ok := item.NextPayment(from); !ok || namesOf([]Payment{p})[0] != want {
			t.Errorf("from %s: %v, %v", from.Format(time.DateOnly), p, ok)
		}
	}
	item.CancelledOn = utcDay(2026, time.March, 30)
	if _, ok := item.NextPayment(utcDay(2026, time.April, 3)); ok {
		t.Error("a cancelled item has another payment")
	}
	if p, ok := item.NextPayment(utcDay(2026, time.March, 31)); !ok || !p.Day.Equal(utcDay(2026, time.April, 2)) {
		t.Error("what was due before it was cancelled is gone")
	}
	if _, ok := (Recurring{}).NextPayment(time.Time{}); ok || (Recurring{}).OpenPayments(time.Time{}, utcDay(2026, 1, 1)) != nil {
		t.Error("an item without a date has a payment")
	}
}

// Whatever the rhythm, the move and the day it was cancelled: over any stretch of time that is cut into
// months, weeks or days, every payment of the rhythm is due exactly once.
func TestEveryPaymentCountsExactlyOnce(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 584))
	for range 3000 {
		cadence := Cadences()[random.IntN(len(Cadences()))]
		start := utcDay(2026, time.Month(1+random.IntN(12)), 1+random.IntN(31))
		if cadence == CadenceSemimonthly {
			start = utcDay(start.Year(), start.Month(), []int{1, 15}[random.IntN(2)])
		}
		item := Recurring{Cadence: cadence, NextDue: start}
		before, after := item.DueBefore(start), item.DueAfter(start)
		if room := int(after.Sub(before).Hours()/24) - 1; room > 0 && random.IntN(5) > 0 {
			item = item.Move(start, before.AddDate(0, 0, 1+random.IntN(room)))
		}
		if random.IntN(4) == 0 {
			item.CancelledOn = start.AddDate(0, 0, random.IntN(60)-5)
		}
		if fitting := item.Fitting(); len(fitting.Moves) != len(item.Moves) && !item.Ended(start) {
			t.Fatalf("a move that is allowed does not fit: %+v", item)
		}
		from, until := utcDay(2025, time.November, 1), utcDay(2027, time.December, 31)
		all, open := map[string]int{}, map[string]int{}
		for day := from; !day.After(until); {
			next := day.AddDate(0, 1, 0)
			switch random.IntN(3) {
			case 0:
				next = day.AddDate(0, 0, 7)
			case 1:
				next = day.AddDate(0, 0, 1)
			}
			if next.After(until) {
				next = until.AddDate(0, 0, 1)
			}
			for _, p := range item.Payments(day, next.AddDate(0, 0, -1)) {
				all[p.Scheduled.Format(time.DateOnly)]++
			}
			for _, p := range item.OpenPayments(day, next.AddDate(0, 0, -1)) {
				open[p.Scheduled.Format(time.DateOnly)]++
			}
			day = next
		}
		for _, due := range item.DueDates(from.AddDate(0, 0, 366), until.AddDate(0, 0, -366)) {
			name := due.Format(time.DateOnly)
			if all[name] != 1 || !due.Before(item.NextDue) && open[name] != 1 {
				t.Fatalf("%s counts %d times and is open %d times: %+v", name, all[name], open[name], item)
			}
		}
		for name, count := range all {
			if count != 1 {
				t.Fatalf("%s counts %d times: %+v", name, count, item)
			}
		}
	}
}

func TestAMoveGoesWithItsPayment(t *testing.T) {
	base := Recurring{Cadence: CadenceMonthly, NextDue: utcDay(2026, time.March, 20)}.Move(utcDay(2026, time.March, 20), utcDay(2026, time.April, 10))
	for name, c := range map[string]struct {
		change func(*Recurring)
		stays  bool
	}{
		"another name":             {func(r *Recurring) { r.Label = "x" }, true},
		"another start day":        {func(r *Recurring) { r.NextDue = utcDay(2026, time.March, 21) }, false},
		"a start after it":         {func(r *Recurring) { r.NextDue = utcDay(2026, time.April, 20) }, false},
		"every four weeks":         {func(r *Recurring) { r.Cadence = CadenceFourWeeks }, true},
		"weekly, so past the next": {func(r *Recurring) { r.Cadence = CadenceWeekly }, false},
	} {
		item := base
		c.change(&item)
		if got := len(item.Fitting().Moves) == 1; got != c.stays {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestAnItemWithoutMovesIsStoredAsBefore(t *testing.T) {
	const stored = `{"id":"rent","label":"Rent","amount":{"Amount":-120000,"Currency":"USD"},"cadence":"monthly","nextDue":"2026-02-28T00:00:00Z","dueDay":31,"accountId":"chk"}`
	var item Recurring
	if err := json.Unmarshal([]byte(stored), &item); err != nil {
		t.Fatal(err)
	}
	if out, err := json.Marshal(item.Fitting()); err != nil || string(out) != stored {
		t.Errorf("%s, %v", out, err)
	}
	moved := item.Move(item.NextDue, utcDay(2026, time.March, 3))
	raw, err := json.Marshal(moved)
	if err != nil {
		t.Fatal(err)
	}
	var again Recurring
	if err := json.Unmarshal(raw, &again); err != nil || !slices.Equal(again.Moves, moved.Moves) {
		t.Errorf("%s: %+v, %v", raw, again.Moves, err)
	}
}
