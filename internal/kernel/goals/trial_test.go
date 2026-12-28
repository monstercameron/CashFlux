// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Two goals want $1,100 of the $1,000 that is left. What one is given, the other goes without, and
// every figure about the end of a goal says the same month.
func TestATrial(t *testing.T) {
	june := on(2026, 6, 30)
	first := wish("first", june)
	first.TargetAmount, first.FundingOrder, first.CreatedAt = usd(320000), 1, on(2026, 1, 5) // $800 a month
	second := wish("second", june)
	second.FundingOrder = 2 // $300 a month, and $200 is left
	_, area := household(t, first, second)
	got, err := area.Trial(t.Context(), "first")
	ok(t, err)
	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	rows := rowsOf(page)
	same(t, "since", rows["first"].Since, on(2026, 1, 5))
	same(t, "part", rows["first"].Monthly, some(80000))

	now := got.Stops[got.Now]
	if got.GoalID != "first" || now.Monthly != usd(80000) || now.Outcome.Kind != Same || got.Stops[0].Monthly != usd(0) || len(got.Stops) > 60 {
		t.Errorf("%d stops, now %+v", len(got.Stops), now)
	}
	wantStops := make([]money.Money, len(got.Stops))
	for i, s := range got.Stops {
		wantStops[i] = s.Monthly
	}
	same(t, "row stops match trial", rows["first"].Stops, wantStops)
	same(t, "row now matches trial", rows["first"].Now, got.Now)
	for id, row := range rows {
		same(t, id, now.Ends[id], row.Finish)
	}
	if now.Moved != nil {
		t.Errorf("today's part moved %+v", now.Moved)
	}
	order, err := area.Order(t.Context(), nil)
	ok(t, err)
	for _, o := range order {
		same(t, "in the order "+o.GoalID, o.Finish, rows[o.GoalID].Finish)
	}
	// With nothing for the first, the second gets its $300 and is there in June.
	same(t, "nothing", got.Stops[0].Ends, map[string]time.Time{"second": on(2026, 6, 1)})
	same(t, "nothing", got.Stops[0].Outcome, Outcome{Kind: Never})
	same(t, "nothing", got.Stops[0].Moved, []Moved{{GoalID: "second", Goal: "second", Was: rows["second"].Finish, Finish: on(2026, 6, 1)}})
	neg := usd(-500)
	if _, err := area.Outcome(t.Context(), OutcomeAsk{GoalID: "first", Monthly: &neg}); err == nil {
		t.Fatal("expected negative monthly amount to return an error")
	} else if !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("got %v, want ErrInvalid", err)
	}
	before := int64(-1)
	for _, stop := range got.Stops[1:] {
		if stop.Monthly.Amount <= before {
			t.Errorf("%v comes after %d", stop.Monthly, before)
		}
		before = stop.Monthly.Amount
		asked, err := area.Outcome(t.Context(), OutcomeAsk{GoalID: "first", Monthly: &stop.Monthly})
		ok(t, err)
		same(t, "outcome", stop.Outcome, asked)
		if tooMuch := stop.Monthly.Amount > 100000; (stop.Outcome.TooMuch != nil) != tooMuch || !tooMuch && !stop.Outcome.Finish.Equal(stop.Ends["first"]) {
			t.Errorf("%v: %+v ends %v", stop.Monthly, stop.Outcome, stop.Ends)
		}
	}
	same(t, "the most", before, int64(160000))
	// All that is left goes to the first until June: 1,000, 1,000, 1,000 and 200. Only then the second gets its 300.
	i := 0
	for got.Stops[i].Monthly.Amount < 100000 {
		i++
	}
	same(t, "all of it", got.Stops[i].Ends, map[string]time.Time{"first": on(2026, 6, 1), "second": on(2026, 9, 1)})
}

// What a goal asks for and the month it is reached in count the same months and the same growth: with
// the part it is there in the last month before its day, and with a cent less a month later (#712).
func TestThePartReachesTheGoalByItsDay(t *testing.T) {
	for _, growth := range []int{0, 500} {
		house := wish("house", on(2028, 11, 1))
		house.TargetAmount, house.ExpectedReturnBips = usd(2000000), growth
		_, area := household(t, house)
		page, err := area.Page(t.Context(), View{})
		ok(t, err)
		row, october := rowsOf(page)["house"], on(2028, 10, 1)
		if row.Standing != OnTrack || !row.Finish.Equal(october) || (row.Monthly.Amount < 62500) != (growth > 0) {
			t.Errorf("%d: %v a month, %s, reached in %s", growth, row.Monthly, row.Standing, row.Finish)
		}
		if growth == 0 && (row.Growth != 0 || row.Flat != nil) || growth > 0 && (row.Growth != growth || row.Flat == nil || *row.Flat != usd(62500)) {
			t.Errorf("%d: without growth it takes %v", growth, row.Flat)
		}
		trial, err := area.Trial(t.Context(), "house")
		ok(t, err)
		now := trial.Stops[trial.Now]
		if now.Monthly != *row.Monthly || !now.Ends["house"].Equal(october) || !now.Outcome.Finish.Equal(october) {
			t.Errorf("%d: the trial says %+v", growth, now)
		}
		less, err := area.Outcome(t.Context(), OutcomeAsk{GoalID: "house", Monthly: some(row.Monthly.Amount - 1)})
		if err != nil || less.Kind != Later || less.Months != 1 {
			t.Errorf("%d: a cent less gives %+v, %v", growth, less, err)
		}
	}
}

func TestNothingToTry(t *testing.T) {
	june := on(2026, 6, 30)
	paused, unrated, bill := wish("paused", june), wish("unrated", june, domain.GoalAllocation{AccountID: "savings", Amount: money.New(5, "XYZ")}), wish("bill", june)
	paused.PausedUntil = on(2026, 5, 1)
	bill.Custom = map[string]any{"smoothingRecurringID": "rent"}
	steps := domain.Goal{ID: "steps", Name: "Papers", Kind: domain.GoalKindChecklist, TargetAmount: usd(0), CurrentAmount: usd(0)}
	reached := wish("reached", june, at("savings", 120000))
	_, area := household(t, paused, unrated, bill, steps, reached)
	for _, id := range []string{"paused", "unrated", "bill", "steps", "reached"} {
		if got, err := area.Trial(t.Context(), id); err != nil || got.Stops != nil {
			t.Errorf("%s: %+v, %v", id, got, err)
		}
	}
	if _, err := area.Trial(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestStops(t *testing.T) {
	goal := func(code string, lacks int64, part, byDay *money.Money) goalplan.Goal {
		return goalplan.Goal{Goal: domain.Goal{TargetAmount: money.New(lacks, code)}, ToGo: money.New(lacks, code), Part: part, ByDay: byDay}
	}
	for name, c := range map[string]struct {
		goal        goalplan.Goal
		first, last int64
		count       int
	}{
		"in dollars":          {goal("USD", 120000, some(21250), some(21250)), 1000, 43000, 45},
		"without a part":      {goal("USD", 120000, nil, nil), 500, 20000, 41},
		"less than its day":   {goal("USD", 1000000, some(5000), some(50000)), 2000, 100000, 52},
		"all of it is needed": {goal("USD", 120050, some(120050), nil), 5000, 120050, 26},
		"in yen":              {goal("JPY", 50, nil, nil), 1, 10, 11},
		"less than a dollar":  {goal("USD", 40, nil, nil), 40, 40, 2},
		"the most there is":   {goal("USD", 1<<63-1, some(1<<63-1), nil), 200000000000000000, 1<<63 - 1, 48},
	} {
		got, err := stops(c.goal, nil)
		if err != nil || got[0] != 0 || got[1] != c.first || got[len(got)-1] != c.last || len(got) != c.count {
			t.Errorf("%s: %d amounts, %v, %v", name, len(got), got, err)
		}
	}
}

// Several goals that want the same money are one concern, not one each.
func TestGoalsThatWantTheSameMoney(t *testing.T) {
	june := on(2026, 6, 30)
	first, second, third := wish("first", june), wish("second", june), wish("third", june)
	first.TargetAmount, first.FundingOrder, second.FundingOrder, third.FundingOrder = usd(320000), 1, 2, 3
	third.OwnerID, third.Scope = "ann", domain.ScopeIndividual
	_, area := household(t, first, second, third)
	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	same(t, "one for both", page.Concerns, []Concern{{Kind: ConcernShared, Count: 2, Amount: usd(140000), Free: usd(100000)}})
	got, err := area.Goal(t.Context(), "third")
	ok(t, err)
	same(t, "its own", got.Concern.Kind, ConcernBehind)
	// Without the shared goals, only one is behind in the view.
	first.OwnerID, second.OwnerID = "ben", "ben"
	_, area = household(t, first, second, third)
	page, err = area.Page(t.Context(), View{MemberID: "ann"})
	ok(t, err)
	if len(page.Concerns) != 1 || page.Concerns[0].Kind != ConcernBehind {
		t.Errorf("got %+v", page.Concerns)
	}
}
