// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// A repair of $400.00 is paid from a fund that wants $1,200.00 by the end of the year. March stays at
// $60.00, and the page says what April asks for, and December, not July of the next year (#753).
func TestAPurchaseChangesTheMonthsAfterThisOne(t *testing.T) {
	fund := wish("repairs", on(2026, 12, 31), at("savings", 20000))
	fund.Moves = []domain.GoalMove{{Kind: domain.GoalMoveSpent, Day: on(2026, 3, 18), AccountID: "savings", Amount: usd(40000), TransactionID: "t", Payee: "Garage"}}
	quiet := wish("trip", on(2026, 12, 31), at("savings", 60000))
	_, area := household(t, fund, quiet)
	got := rowOf(t, area, "repairs")
	same(t, "this month", got.Monthly, some(6000))
	same(t, "the months after it", got.Later, some(10445))
	same(t, "what was spent", got.Used, some(40000))
	same(t, "finish", got.Finish, on(2026, 12, 1))
	same(t, "standing", got.Standing, OnTrack)
	if trip := rowOf(t, area, "trip"); trip.Later != nil || trip.Used != nil || !trip.Finish.Equal(on(2026, 12, 1)) {
		t.Errorf("nothing was spent from the trip: %+v", trip)
	}
}

// What is left in a month is $1,000.00. A goal that has this month's part and cannot have the next one's
// is behind, and the page says how much the later months lack.
func TestAPurchaseThatTheLaterMonthsCannotBringBack(t *testing.T) {
	fund := wish("roof", on(2026, 5, 31), at("savings", 50000))
	fund.TargetAmount = usd(300000)
	fund.Moves = []domain.GoalMove{{Kind: domain.GoalMoveSpent, Day: on(2026, 3, 18), AccountID: "savings", Amount: usd(200000), TransactionID: "t", Payee: "Roofer"}}
	_, area := household(t, fund)
	got := rowOf(t, area, "roof")
	// It had $2,500.00 of $3,000.00: $166.67 this month, then $2,333.33 in two months.
	same(t, "this month", got.Monthly, some(16667))
	same(t, "the months after it", got.Later, some(116667))
	same(t, "standing", got.Standing, Behind)
	same(t, "what it lacks", got.Reading, Reading{Kind: ReadsLacks, Amount: usd(16667)})
	if !got.Finish.After(fund.TargetDate) {
		t.Errorf("it is behind and reached on %v", got.Finish)
	}
}

// Money that is spent in the month of the day itself has no later month to come back in.
func TestAPurchaseInTheLastMonth(t *testing.T) {
	fund := wish("trip", on(2026, 3, 31), at("savings", 20000))
	fund.Moves = []domain.GoalMove{{Kind: domain.GoalMoveSpent, Day: on(2026, 3, 18), AccountID: "savings", Amount: usd(90000), TransactionID: "t", Payee: "Airline"}}
	_, area := household(t, fund)
	got := rowOf(t, area, "trip")
	// It had $1,100.00 of $1,200.00: $100.00 this month, and $900.00 are missing after that.
	same(t, "this month", got.Monthly, some(10000))
	same(t, "after its day", got.Later, some(90000))
	same(t, "standing", got.Standing, Behind)
	same(t, "what it lacks", got.Reading, Reading{Kind: ReadsLacks, Amount: usd(90000)})
	same(t, "finish", got.Finish, on(2026, 4, 1))
	detail, err := area.Goal(context.Background(), "trip")
	ok(t, err)
	if len(detail.Needed) != 2 || detail.Needed[1].Amount != usd(120000) {
		t.Errorf("with all that is missing it goes %+v", detail.Needed)
	}
}

// For random households a goal is on track exactly when it is reached by its day, also after purchases,
// and trying the amount of today changes nothing (#753).
func TestOnTrackAndTheMonthItIsReachedAgree(t *testing.T) {
	n := uint64(753)
	under := func(most int64) int64 {
		n = n*6364136223846793005 + 1442695040888963407
		return int64(n>>33) % most
	}
	behind, onTrack := 0, 0
	for range 150 {
		var all []domain.Goal
		for i := range 1 + under(3) {
			had := under(100000)
			spent := under(had + 1)
			g := wish(string(rune('a'+i)), on(2026, 3, 31).AddDate(0, 0, int(under(400))), at("savings", had-spent))
			g.TargetAmount = usd(had + 1 + under(200000))
			if spent > 0 && under(3) > 0 {
				g.Moves = []domain.GoalMove{{Kind: domain.GoalMoveSpent, Day: on(2026, 3, 18), AccountID: "savings", Amount: usd(spent), TransactionID: "t", Payee: "Shop"}}
			}
			all = append(all, g)
		}
		_, area := household(t, all...)
		for _, g := range all {
			row := rowOf(t, area, g.ID)
			last := time.Date(g.TargetDate.Year(), g.TargetDate.Month(), 1, 0, 0, 0, 0, time.UTC)
			inTime := !row.Finish.IsZero() && !row.Finish.After(last)
			switch row.Standing {
			case OnTrack:
				onTrack++
				if !inTime {
					t.Fatalf("%+v is on track and reached on %v", row, row.Finish)
				}
			case Behind:
				behind++
				if row.Reading.Kind != ReadsLacks || !row.Reading.Amount.IsPositive() {
					t.Fatalf("%+v is behind and lacks %v", row, row.Reading)
				}
			}
			trial, err := area.Trial(context.Background(), g.ID)
			ok(t, err)
			if len(trial.Stops) > 0 && !trial.Stops[trial.Now].Ends[g.ID].Equal(row.Finish) {
				t.Fatalf("%+v: today's amount ends in %v", row, trial.Stops[trial.Now].Ends[g.ID])
			}
		}
	}
	if behind < 20 || onTrack < 20 {
		t.Errorf("%d goals behind and %d on track are too few to say anything", behind, onTrack)
	}
}
