// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestRestartCarrySamePeriodKeepsPriorPeriods verifies F2:
// RestartCarry followed in the same period by StopCarry, CapCarry (including reverting the cap
// back to the prior value), or StopCarry -> StartCarry must preserve finished past periods'
// carry chain and cap without leaking the old saving chain into the restarted period.
func TestRestartCarrySamePeriodKeepsPriorPeriods(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	var ledger NettedLedger

	eval := func(b domain.Budget, at, now time.Time) ViewBudget {
		t.Helper()
		in := ViewInput{
			Ledger: &ledger, Transactions: ledger, Rates: rates, Base: "USD",
			Period: ViewPeriod{Anchor: at, Now: now, WeekStart: time.Sunday},
		}
		v := EvaluateViewBudget(b, in)
		if !v.Valid {
			t.Fatalf("evaluate %s (now %s) invalid: %v", at.Format(time.DateOnly), now.Format(time.DateOnly), v.Error)
		}
		return v
	}

	cases := []struct {
		name           string
		period         domain.Period
		start          time.Time
		initialCap     int
		switchDay      time.Time
		secondDay      time.Time
		resumeDay      time.Time
		checkPast      time.Time
		wantPastCarry  int64
		wantRestartDay time.Time
		wantCurCarry   int64
	}{
		{
			name:           "monthly uncapped",
			period:         domain.PeriodMonthly,
			start:          day(2026, 10, 1),
			initialCap:     0,
			switchDay:      day(2026, 12, 2),
			secondDay:      day(2026, 12, 10),
			resumeDay:      day(2026, 12, 15),
			checkPast:      day(2026, 11, 15),
			wantPastCarry:  300_00,
			wantRestartDay: day(2026, 12, 1),
			wantCurCarry:   0,
		},
		{
			name:           "monthly capped at 1",
			period:         domain.PeriodMonthly,
			start:          day(2026, 8, 1),
			initialCap:     1,
			switchDay:      day(2026, 12, 2),
			secondDay:      day(2026, 12, 10),
			resumeDay:      day(2026, 12, 15),
			checkPast:      day(2026, 11, 15),
			wantPastCarry:  300_00,
			wantRestartDay: day(2026, 12, 1),
			wantCurCarry:   0,
		},
		{
			name:           "weekly straddling Nov-Dec",
			period:         domain.PeriodWeekly,
			start:          day(2026, 10, 4),
			initialCap:     0,
			switchDay:      day(2026, 12, 2),
			secondDay:      day(2026, 12, 3),
			resumeDay:      day(2026, 12, 4),
			checkPast:      day(2026, 11, 25),
			wantPastCarry:  2100_00,
			wantRestartDay: day(2026, 11, 29),
			wantCurCarry:   0,
		},
		{
			name:           "weekly straddling Nov-Dec viewed Nov 30",
			period:         domain.PeriodWeekly,
			start:          day(2026, 10, 4),
			initialCap:     0,
			switchDay:      day(2026, 12, 2),
			secondDay:      day(2026, 12, 3),
			resumeDay:      day(2026, 12, 4),
			checkPast:      day(2026, 11, 30),
			wantPastCarry:  2400_00,
			wantRestartDay: day(2026, 11, 29),
			wantCurCarry:   0,
		},
		{
			name:           "biweekly straddling Nov-Dec viewed Nov 30",
			period:         domain.PeriodBiweekly,
			start:          day(2026, 10, 4),
			initialCap:     0,
			switchDay:      day(2026, 12, 2),
			secondDay:      day(2026, 12, 5),
			resumeDay:      day(2026, 12, 8),
			checkPast:      day(2026, 11, 30),
			wantPastCarry:  1200_00,
			wantRestartDay: day(2026, 11, 29),
			wantCurCarry:   0,
		},
		{
			name:           "quarterly month 3 viewed Nov",
			period:         domain.PeriodQuarterly,
			start:          day(2026, 7, 1),
			initialCap:     0,
			switchDay:      day(2026, 12, 2),
			secondDay:      day(2026, 12, 10),
			resumeDay:      day(2026, 12, 15),
			checkPast:      day(2026, 11, 15),
			wantPastCarry:  300_00,
			wantRestartDay: day(2026, 10, 1),
			wantCurCarry:   0,
		},
		{
			name:           "quarterly month 3 viewed Oct",
			period:         domain.PeriodQuarterly,
			start:          day(2026, 7, 1),
			initialCap:     0,
			switchDay:      day(2026, 12, 2),
			secondDay:      day(2026, 12, 10),
			resumeDay:      day(2026, 12, 15),
			checkPast:      day(2026, 10, 15),
			wantPastCarry:  300_00,
			wantRestartDay: day(2026, 10, 1),
			wantCurCarry:   0,
		},
		{
			name:           "yearly month 12 viewed Nov",
			period:         domain.PeriodYearly,
			start:          day(2025, 1, 1),
			initialCap:     0,
			switchDay:      day(2026, 12, 2),
			secondDay:      day(2026, 12, 10),
			resumeDay:      day(2026, 12, 15),
			checkPast:      day(2026, 11, 15),
			wantPastCarry:  300_00,
			wantRestartDay: day(2026, 1, 1),
			wantCurCarry:   0,
		},
	}

	for _, tc := range cases {
		for _, action := range []string{"just-switch", "stop", "cap", "cap-then-revert", "stop-then-resume"} {
			t.Run(tc.name+"/"+action, func(t *testing.T) {
				b := domain.Budget{
					ID: "em", CategoryID: "save", Period: tc.period, Direction: domain.DirectionSave,
					Limit: money.New(300_00, "USD"), Rollover: true, RolloverCapPeriods: tc.initialCap,
				}
				b = StartBudget(b, tc.start, time.Sunday, time.Time{})
				b.EffectiveFrom = b.RolloverStart

				if got := eval(b, tc.checkPast, tc.switchDay).Carry.Amount; got != tc.wantPastCarry {
					t.Fatalf("before switch: past carry = %d, want %d", got, tc.wantPastCarry)
				}

				// Switch save -> spend in switchDay's period (RestartCarry).
				was := b
				b = ChangeDirection(b, domain.DirectionSpend, tc.switchDay)
				var err error
				b, err = RestartCarry(b, was, tc.switchDay, time.Sunday, time.Time{})
				if err != nil {
					t.Fatal(err)
				}

				switch action {
				case "just-switch":
				case "stop":
					was = b
					b.Rollover = false
					b.RolloverCapPeriods = 0
					b = StopCarry(b, was, tc.secondDay, time.Sunday, time.Time{})
				case "cap":
					was = b
					b.RolloverCapPeriods = 2
					b = CapCarry(b, was, tc.secondDay, time.Sunday, time.Time{})
				case "cap-then-revert":
					was = b
					b.RolloverCapPeriods = 2
					b = CapCarry(b, was, tc.secondDay, time.Sunday, time.Time{})
					was = b
					b.RolloverCapPeriods = tc.initialCap
					b = CapCarry(b, was, tc.secondDay, time.Sunday, time.Time{})
				case "stop-then-resume":
					was = b
					b.Rollover = false
					b.RolloverCapPeriods = 0
					b = StopCarry(b, was, tc.secondDay, time.Sunday, time.Time{})
					b.Rollover = true
					b.RolloverCapPeriods = tc.initialCap
					b, err = StartCarry(b, tc.resumeDay, time.Sunday, time.Time{})
					if err != nil {
						t.Fatal(err)
					}
					if !b.RolloverStart.Equal(tc.wantRestartDay) {
						t.Errorf("after resume: RolloverStart = %s, want %s", b.RolloverStart.Format(time.DateOnly), tc.wantRestartDay.Format(time.DateOnly))
					}
				}

				if got := eval(b, tc.switchDay, tc.secondDay).Carry.Amount; got != tc.wantCurCarry {
					t.Errorf("after %s: current period carry = %d, want %d (saving carry leaked)", action, got, tc.wantCurCarry)
				}
				past := eval(b, tc.checkPast, tc.secondDay)
				if past.Carry.Amount != tc.wantPastCarry {
					t.Errorf("after %s: past carry = %d, want %d (CarriedUntil=%+v)", action, past.Carry.Amount, tc.wantPastCarry, b.CarriedUntil)
				}
				if gotFirst, _ := CarriedSince(b, mustRangeStart(b, tc.checkPast), ViewPeriod{Anchor: tc.checkPast, WeekStart: time.Sunday}); !gotFirst.Equal(tc.start) {
					t.Errorf("after %s: past CarriedSince = %s, want %s", action, gotFirst.Format(time.DateOnly), tc.start.Format(time.DateOnly))
				}
				if gotCap := carryPeriods(b, mustRangeStart(b, tc.checkPast)); gotCap != tc.initialCap {
					t.Errorf("after %s: past carryPeriods = %d, want %d", action, gotCap, tc.initialCap)
				}
			})
		}
	}
}

func mustRangeStart(b domain.Budget, d time.Time) time.Time {
	s, _ := RangeOn(b, d, time.Sunday, time.Time{})
	return s
}
