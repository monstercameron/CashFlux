// SPDX-License-Identifier: MIT

package budgeting

import (
	"encoding/json"
	"math/rand"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A budget begins to carry money over and stops to, or does so for another number of periods, again and again, in weeks, months
// and quarters. After each change every period that was over before says what it said, also once the budget went through a file,
// and what runs then follows the change.
func TestThePastKeepsWhetherABudgetCarriedOver(t *testing.T) {
	const zone = time.Sunday
	rates := currency.Rates{Base: "USD"}
	for seed := int64(1); seed <= 60; seed++ {
		rnd := rand.New(rand.NewSource(seed))
		rhythm := []domain.Period{domain.PeriodWeekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly}[seed%4]
		today := day(2025, 1, 1+rnd.Intn(28))
		b := domain.Budget{ID: "b", CategoryID: "food", Period: rhythm, Limit: money.New(100_00, "USD"), Rollover: rnd.Intn(2) == 0, RolloverCapPeriods: rnd.Intn(3)}
		b = StartBudget(b, today, zone, time.Time{})
		b.EffectiveFrom = b.RolloverStart
		var ledger NettedLedger
		for at := today; at.Before(day(2027, 1, 1)); at = at.AddDate(0, 0, 1+rnd.Intn(20)) {
			ledger = append(ledger, domain.Transaction{ID: at.Format(time.DateOnly), Date: at, CategoryID: "food", Amount: money.New(-int64(rnd.Intn(90_00)), "USD")})
		}
		household := MethodSimple
		look := func(at, now time.Time) (int64, bool) {
			in := ViewInput{Ledger: &ledger, Transactions: ledger, Rates: rates, Base: "USD", HouseholdMethod: household, Period: ViewPeriod{Anchor: at, Now: now, WeekStart: zone}}
			v := EvaluateViewBudget(b, in)
			if !v.Valid {
				t.Fatalf("seed %d: %v", seed, v.Error)
			}
			return v.Status.Limit.Amount, in.CarriesOn(b, at)
		}
		first := b.EffectiveFrom
		for range 8 {
			today = today.AddDate(0, 0, 5+rnd.Intn(100))
			running, _ := RangeOn(b, today, zone, time.Time{})
			type said struct {
				limit   int64
				carried bool
			}
			before := map[time.Time]said{}
			for at := first; at.Before(running); _, at = RangeOn(b, at, zone, time.Time{}) {
				limit, carried := look(at, today)
				before[at] = said{limit, carried}
			}
			was, carried := b, ViewInput{HouseholdMethod: household}.Carries(b)
			if rnd.Intn(3) == 0 {
				b.RolloverCapPeriods = rnd.Intn(4)
			} else if rnd.Intn(3) == 0 {
				if household = MethodEnvelope; carried && !b.Rollover {
					household = MethodSimple
				}
			} else {
				b.Rollover = !b.Rollover
			}
			now := ViewInput{HouseholdMethod: household}.Carries(b)
			switch {
			case carried && !now:
				b = StopCarry(b, was, today, zone, time.Time{})
			case now && carried && b.RolloverCapPeriods != was.RolloverCapPeriods:
				b = CapCarry(b, was, today, zone, time.Time{})
			case now && !carried:
				var err error
				if b, err = StartCarry(b, today, zone, time.Time{}); err != nil {
					t.Fatal(err)
				}
			}
			raw, err := json.Marshal(b)
			back := domain.Budget{}
			if err == nil {
				err = json.Unmarshal(raw, &back)
			}
			if err != nil || !reflect.DeepEqual(back.CarriedUntil, b.CarriedUntil) {
				t.Fatalf("seed %d: %v came back as %v (%v)", seed, b.CarriedUntil, back.CarriedUntil, err)
			}
			b = back
			for at, want := range before {
				if limit, did := look(at, today); limit != want.limit || did != want.carried {
					t.Fatalf("seed %d, %s, changed on %s: the period from %s had %d (carried over: %t) and now has %d (%t); %v", seed, rhythm,
						today.Format(time.DateOnly), at.Format(time.DateOnly), want.limit, want.carried, limit, did, b.CarriedUntil)
				}
			}
			limit, did := look(today, today)
			if did != now || !now && limit != 100_00 {
				t.Fatalf("seed %d, changed on %s: what runs has %d and carries over: %t, want %t", seed, today.Format(time.DateOnly), limit, did, now)
			}
			if start, _ := RangeOn(b, b.RolloverStart, zone, time.Time{}); now && start.Before(running) {
				last, _ := RangeBefore(b, running, zone, time.Time{})
				left, _ := look(last, today)
				for _, x := range ledger {
					if !x.Date.Before(last) && x.Date.Before(running) {
						left += x.Amount.Amount
					}
				}
				if most := int64(b.RolloverCapPeriods) * 100_00; most > 0 {
					left = min(left, most)
				}
				if limit != 100_00+left {
					t.Fatalf("seed %d, changed on %s: what runs has %d, want %d and what was left, %d", seed, today.Format(time.DateOnly), limit, 100_00, left)
				}
			}
			// Turned back in the same period, nothing happened.
			again, stopped := b, b
			if now && carried {
				again.RolloverCapPeriods = was.RolloverCapPeriods
				if again = CapCarry(again, b, today, zone, time.Time{}); !reflect.DeepEqual(again.CarriedUntil, was.CarriedUntil) {
					t.Fatalf("seed %d: %+v went back to %+v, want %+v", seed, stopped.CarriedUntil, again.CarriedUntil, was.CarriedUntil)
				}
			}
			if now {
				continue
			}
			if again.Rollover = true; carried {
				if again, err = StartCarry(again, today, zone, time.Time{}); err != nil || !again.RolloverStart.Equal(was.RolloverStart) || !reflect.DeepEqual(again.CarriedUntil, was.CarriedUntil) {
					t.Fatalf("seed %d: %+v went back to %+v (%v), want %+v", seed, stopped.CarriedUntil, again.CarriedUntil, err, was.CarriedUntil)
				}
			}
		}
	}
}

func TestCarryPeriodsHonorsEffectiveMonth(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	cases := []struct {
		name      string
		period    domain.Period
		start     time.Time
		limit     int64
		stopDay   time.Time
		checkDay  time.Time
		wantLimit int64
	}{
		{
			name:      "quarterly stopped in Dec keeps Q4 cap in Oct and Nov",
			period:    domain.PeriodQuarterly,
			start:     day(2026, 4, 1),
			limit:     900_00,
			stopDay:   day(2026, 12, 10),
			checkDay:  day(2026, 10, 15),
			wantLimit: 1800_00,
		},
		{
			name:      "weekly crossing Nov-Dec stopped Dec 2 keeps Nov 29 cap",
			period:    domain.PeriodWeekly,
			start:     day(2026, 10, 1),
			limit:     300_00,
			stopDay:   day(2026, 12, 2),
			checkDay:  day(2026, 11, 29),
			wantLimit: 600_00,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := domain.Budget{
				ID: "fun", CategoryID: "fun", Period: tc.period,
				Limit: money.New(tc.limit, "USD"), Rollover: true, RolloverCapPeriods: 1,
			}
			b = StartBudget(b, tc.start, time.Sunday, time.Time{})
			b.EffectiveFrom = b.RolloverStart
			var ledger NettedLedger
			inBefore := ViewInput{
				Ledger: &ledger, Transactions: ledger, Rates: rates, Base: "USD",
				Period: ViewPeriod{Anchor: tc.checkDay, Now: tc.checkDay, WeekStart: time.Sunday},
			}
			before := EvaluateViewBudget(b, inBefore)
			if !before.Valid || before.Status.Limit.Amount != tc.wantLimit {
				t.Fatalf("before: valid=%v limit=%v, want %d", before.Valid, before.Status.Limit, tc.wantLimit)
			}
			was := b
			b.Rollover = false
			b.RolloverCapPeriods = 0
			b = StopCarry(b, was, tc.stopDay, time.Sunday, time.Time{})

			inAfter := inBefore
			inAfter.Period.Now = tc.stopDay
			after := EvaluateViewBudget(b, inAfter)
			if !after.Valid || after.Status.Limit.Amount != tc.wantLimit {
				t.Errorf("after stop on %s: valid=%v limit=%v (carry=%v), want %d",
					tc.stopDay.Format(time.DateOnly), after.Valid, after.Status.Limit, after.Carry, tc.wantLimit)
			}
		})
	}
}
