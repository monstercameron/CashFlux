// SPDX-License-Identifier: MIT

package goalplan

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

var rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}

func usd(amount int64) money.Money { return money.New(amount, "USD") }
func eur(amount int64) money.Money { return money.New(amount, "EUR") }

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func of(t *testing.T, goal domain.Goal, today time.Time) Goal {
	t.Helper()
	g, err := Of(goal, rates, today)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func aside(goal domain.Goal, day time.Time, amount int64) domain.Goal {
	goal.Allocations = []domain.GoalAllocation{{AccountID: "a", Amount: usd(goal.Allocations[0].Amount.Amount + amount)}}
	return goal.RecordContribution(domain.GoalContribution{AccountID: "a", Amount: usd(amount), At: day})
}

func lines(t *testing.T, name string) [][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", name))
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for line := range strings.Lines(string(raw)) {
		out = append(out, strings.Split(strings.TrimRight(line, "\r\n"), "\t"))
	}
	if len(out) < 1000 {
		t.Fatalf("%s has only %d lines", name, len(out))
	}
	return out
}

func numbers(t *testing.T, fields ...string) []int64 {
	t.Helper()
	out := make([]int64, len(fields))
	for i, text := range fields {
		var err error
		if out[i], err = strconv.ParseInt(text, 10, 64); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// TestPartsMatchTheProvedModel reads what formal/lean/generate/Goals.lean wrote from the definitions
// that "the part reaches the target in time" and "a part that is done is not asked for again" are
// proved about.
func TestPartsMatchTheProvedModel(t *testing.T) {
	today := date(2026, time.March, 18)
	for _, line := range lines(t, "goal-parts.tsv") {
		n := numbers(t, line...)
		target, now, set, months, wantPart, wantNeeds := n[0], n[1], n[2], n[3], n[4], n[5]
		goal := domain.Goal{TargetAmount: usd(target), CurrentAmount: usd(now),
			TargetDate:    date(2026, time.March, 1).AddDate(0, int(months), 0),
			Contributions: []domain.GoalContribution{{Amount: usd(set), At: today}}}
		g := of(t, goal, today)
		if g.Part == nil || g.Part.Amount != wantPart || g.Needs.Amount != wantNeeds {
			t.Fatalf("%v: the part is %v and %d is asked for", line, g.Part, g.Needs.Amount)
		}
	}
}

func TestGiveMatchesTheProvedModel(t *testing.T) {
	for _, line := range lines(t, "fund-spending.tsv") {
		there := numbers(t, line[0])[0]
		wants, want := numbers(t, strings.Split(line[1], ",")...), numbers(t, strings.Split(line[2], ",")...)
		if got := Give(nil, there, wants); !reflect.DeepEqual(got, want) {
			t.Fatalf("%d for %v gives %v, want %v", there, wants, got, want)
		}
	}
	if got := Give(nil, -5, []int64{3}); got[0] != 0 {
		t.Errorf("less than nothing gave %d", got[0])
	}
}

// The example of #591: $400 by the end of March, looked at from December.
func TestAPartThatIsDoneIsNotAskedForAgain(t *testing.T) {
	goal := domain.Goal{TargetAmount: usd(40000), TargetDate: date(2027, time.March, 31),
		Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: usd(0)}}}
	december := date(2026, time.December, 22)
	expect := func(day time.Time, part, needs int64) {
		t.Helper()
		if g := of(t, goal, day); *g.Part != usd(part) || g.Needs != usd(needs) {
			t.Errorf("%s: the part is %v and %v is asked for, want %d and %d", day.Format(time.DateOnly), g.Part, g.Needs, part, needs)
		}
	}
	expect(december, 10000, 10000)
	goal = aside(goal, december, 4000)
	expect(december, 10000, 6000)
	goal = aside(goal, december, 6000)
	expect(december, 10000, 0)
	expect(date(2027, time.January, 1), 10000, 10000)
	goal = aside(goal, date(2027, time.January, 2), 25000)
	expect(date(2027, time.January, 31), 10000, 0)
	expect(date(2027, time.February, 1), 2500, 2500)
	// Its day has passed: everything that is missing is asked for at once.
	expect(date(2027, time.May, 1), 5000, 5000)
}

func TestWhatMovesThePart(t *testing.T) {
	today := date(2026, time.March, 18)
	base := domain.Goal{TargetAmount: usd(120000), TargetDate: date(2027, time.March, 1),
		Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: usd(0)}}}
	with := func(moves ...domain.GoalMove) domain.Goal {
		goal := aside(base, today, 30000)
		goal.Moves = moves
		return goal
	}
	for name, tt := range map[string]struct {
		goal              domain.Goal
		part, aside, need int64
	}{
		"nothing yet":         {base, 10000, 0, 10000},
		"more than the part":  {with(), 10000, 30000, 0},
		"an amount a month":   {func() domain.Goal { g := base; g.MonthlyContribution = usd(7000); return g }(), 7000, 0, 7000},
		"more than is needed": {func() domain.Goal { g := base; g.MonthlyContribution = usd(999999); return g }(), 120000, 0, 120000},
		"opened with money": {func() domain.Goal {
			g := aside(base, today, 60000)
			g.Contributions[0].Opening = true
			return g
		}(), 5000, 0, 5000},
		"last month": {aside(base, date(2026, time.February, 28), 60000), 5000, 0, 5000},
		// 30000 came in and 25000 went out again, so 5000 of the part is there.
		"taken out": {func() domain.Goal {
			g := with(domain.GoalMove{Kind: domain.GoalMoveOut, Day: today, Amount: usd(25000)})
			g.Allocations[0].Amount = usd(5000)
			return g
		}(), 10000, 5000, 5000},
		// It had 60000 when the month began and a purchase took 40000: the part stays what it was.
		"spent": {func() domain.Goal {
			g := aside(base, date(2026, time.February, 1), 60000)
			g.Allocations[0].Amount = usd(20000)
			g.Moves = []domain.GoalMove{{Kind: domain.GoalMoveSpent, Day: today, Amount: usd(50000)},
				{Kind: domain.GoalMoveBack, Day: today, Amount: usd(10000)}}
			return g
		}(), 5000, 0, 5000},
		"found in an account": {with(domain.GoalMove{Kind: domain.GoalMoveLocated, Day: today, Amount: usd(500)}), 10000, 30000, 0},
		"moves of last month": {with(domain.GoalMove{Kind: domain.GoalMoveOut, Day: date(2026, time.February, 2), Amount: usd(500)}), 10000, 30000, 0},
		// A refund brought the goal close to its target: Needs is capped at ToGo, not Part.
		"refund caps needs at what is left": {func() domain.Goal {
			g := domain.Goal{
				TargetAmount:        usd(10000),
				MonthlyContribution: usd(2000),
				Allocations:         []domain.GoalAllocation{{AccountID: "a", Amount: usd(9500)}},
				Moves:               []domain.GoalMove{{Kind: domain.GoalMoveBack, Day: today, Amount: usd(2000)}},
			}
			return g
		}(), 2000, 0, 500},
	} {
		t.Run(name, func(t *testing.T) {
			g := of(t, tt.goal, today)
			if *g.Part != usd(tt.part) || g.Aside != usd(tt.aside) || g.Needs != usd(tt.need) {
				t.Errorf("part %v, set aside %v, asked for %v", g.Part, g.Aside, g.Needs)
			}
		})
	}
}

func TestStates(t *testing.T) {
	today := date(2026, time.March, 18)
	goal := domain.Goal{TargetAmount: usd(100000), CurrentAmount: usd(40000)}
	if g := of(t, goal, today); g.Part != nil || !g.Needs.IsZero() || g.ToGo != usd(60000) || !g.Active() {
		t.Errorf("without a day and an amount a month it has no part: %+v", g)
	}
	goal.TargetDate, goal.PausedUntil = date(2026, time.July, 1), date(2026, time.May, 20)
	// After the pause May and June are left.
	if g := of(t, goal, today); !g.Paused || g.Active() || *g.Part != usd(30000) || !g.Needs.IsZero() {
		t.Errorf("paused: %+v", g)
	}
	if g := of(t, goal, date(2026, time.May, 20)); g.Paused || g.Needs != usd(30000) {
		t.Errorf("on the day the pause ends it asks again: %+v", g)
	}
	goal.PausedUntil, goal.CurrentAmount = time.Time{}, usd(100000)
	if g := of(t, goal, today); !g.Reached() || g.Active() || !g.ToGo.IsZero() || !g.Needs.IsZero() {
		t.Errorf("reached: %+v", g)
	}
	goal.CurrentAmount, goal.Archived = usd(0), true
	if g := of(t, goal, today); g.Active() || !g.Needs.IsZero() {
		t.Errorf("finished: %+v", g)
	}
}

func TestCurrencies(t *testing.T) {
	today := date(2026, time.March, 18)
	goal := domain.Goal{TargetAmount: eur(100000), CurrentAmount: money.Money{}, MonthlyContribution: eur(5000),
		Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: usd(11000)}, {AccountID: "b", Amount: eur(500)}}}
	if g := of(t, goal, today); g.Have != eur(10500) || g.ToGo != eur(89500) || *g.Part != eur(5000) {
		t.Errorf("it has %v, lacks %v, and the part is %v", g.Have, g.ToGo, g.Part)
	}
	goal.Allocations = append(goal.Allocations, domain.GoalAllocation{AccountID: "c", Amount: money.New(5, "JPY")})
	goal.Contributions = []domain.GoalContribution{{Amount: money.New(5, "JPY"), At: today}}
	goal.Moves = []domain.GoalMove{{Kind: domain.GoalMoveSpent, Day: today, Amount: money.New(5, "CHF")}}
	g := of(t, goal, today)
	if !reflect.DeepEqual(g.Missing, []string{"CHF", "JPY"}) || g.Known() || g.Reached() || !g.Have.IsZero() || g.Part != nil {
		t.Errorf("without a rate nothing is known: %+v", g)
	}
	// A target in a currency without a rate blames only that currency, not the base currency or one with a rate (#740).
	trip := domain.Goal{TargetAmount: money.New(300000, "JPY"), CurrentAmount: usd(50000),
		Allocations: []domain.GoalAllocation{{AccountID: "b", Amount: eur(1000)}}}
	if g := of(t, trip, today); !reflect.DeepEqual(g.Missing, []string{"JPY"}) || g.Known() {
		t.Errorf("target without a rate blamed %v", g.Missing)
	}
	goal = domain.Goal{TargetAmount: eur(10000), MonthlyContribution: usd(5), ExpectedReturnBips: -1, TargetDate: today.AddDate(0, 5, 0)}
	plain := goal
	plain.MonthlyContribution, plain.ExpectedReturnBips = money.Money{}, 0
	if got, want := of(t, goal, today), of(t, plain, today); !reflect.DeepEqual(got, want) || got.Part == nil {
		t.Errorf("an amount a month in another currency or a negative return counts: %+v, want %+v", got, want)
	}
	if got, err := PartFrom(goal, eur(0), today); err != nil || got == nil || got.Currency != "EUR" {
		t.Errorf("the part of a month is %v, %v", got, err)
	}
	if _, fine := Usable(goal); fine {
		t.Error("nobody is told")
	}
	if got, fine := Usable(plain); !fine || !reflect.DeepEqual(got, plain) {
		t.Errorf("a goal that is fine became %+v", got)
	}
	goal = domain.Goal{TargetAmount: usd(1), CurrentAmount: usd(math.MaxInt64), Allocations: []domain.GoalAllocation{{Amount: usd(1)}}}
	if _, err := Of(goal, rates, today); err == nil {
		t.Error("more than fits was added up")
	}
	if _, err := All([]domain.Goal{goal}, rates, today); err == nil {
		t.Error("more than fits was added up")
	}
}

func TestMonthsLeft(t *testing.T) {
	today := date(2026, time.December, 22)
	for day, want := range map[time.Time]int64{
		date(2027, time.March, 31): 4, date(2027, time.March, 2): 4, date(2027, time.March, 1): 3,
		date(2027, time.January, 1): 1, date(2026, time.December, 31): 1, date(2026, time.December, 1): 1, date(2025, time.March, 1): 1,
	} {
		if got := MonthsLeft(today, day); got != want {
			t.Errorf("%s: %d months, want %d", day.Format(time.DateOnly), got, want)
		}
	}
}

func TestOrder(t *testing.T) {
	soon, late := date(2026, time.May, 1), date(2026, time.June, 1)
	all := []domain.Goal{
		{ID: "z", Name: "Same"}, {ID: "a", Name: "Same"}, {ID: "late", TargetDate: late}, {ID: "soon", TargetDate: soon},
		{ID: "high", Priority: 1}, {ID: "low", Priority: 3}, {ID: "second", FundingOrder: 2}, {ID: "first", FundingOrder: 1},
		{ID: "walk", Kind: domain.GoalKindHabit, Name: "Walk"},
	}
	var ids []string
	for _, g := range Ordered(all) {
		ids = append(ids, g.ID)
	}
	if want := "first second high low soon late a z walk"; strings.Join(ids, " ") != want {
		t.Errorf("got %v, want %s", ids, want)
	}
	if all[0].ID != "z" {
		t.Error("the goals passed in were moved")
	}
	about, err := All(all, rates, soon)
	if err != nil || len(about) != len(all)-1 || about[0].ID != "first" {
		t.Errorf("%d goals about money: %v", len(about), err)
	}
}

func TestRoom(t *testing.T) {
	account := domain.Account{ID: "a", Type: domain.TypeSavings, Currency: "USD"}
	goals := []domain.Goal{
		{Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: usd(20000)}, {AccountID: "b", Amount: usd(7)}}},
		{Archived: true, Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: eur(10000)}, {AccountID: "a", Amount: money.New(100, "")}}},
	}
	room := func(balance, going int64, goals []domain.Goal) Room {
		t.Helper()
		r, err := NewRoom(account, usd(balance), usd(going), goals, rates)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	expect := func(r Room, unclaimed, free int64) {
		t.Helper()
		if got, err := r.Unclaimed(); err != nil || got != usd(unclaimed) {
			t.Errorf("unclaimed %v, %v; want %d", got, err, unclaimed)
		}
		if got, err := r.Free(); err != nil || got != usd(free) {
			t.Errorf("free %v, %v; want %d", got, err, free)
		}
	}
	// 20000 + 100 + 10000 euros at 1.10 are set aside.
	expect(room(100000, 5000, goals), 68900, 63900)
	expect(room(100000, 70000, goals), 68900, 0)
	expect(room(30000, 0, goals), -1100, 0)
	unrated := []domain.Goal{{Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: money.New(1, "JPY")}}}}
	if r := room(100, 0, unrated); !reflect.DeepEqual(r.Missing, []string{"JPY"}) {
		t.Errorf("missing %v", r.Missing)
	}
	expect(room(100, 0, unrated), 100, 0)
	if !Holds(account) || Holds(domain.Account{Type: domain.TypeMortgage}) {
		t.Error("savings can hold money for goals and a mortgage cannot")
	}
	big := []domain.Goal{{Allocations: []domain.GoalAllocation{{AccountID: "a", Amount: usd(math.MaxInt64)}, {AccountID: "a", Amount: usd(1)}}}}
	if _, err := NewRoom(account, usd(0), usd(0), big, rates); err == nil {
		t.Error("more than fits was added up")
	}
	if _, err := (Room{Balance: usd(math.MinInt64), Aside: usd(1)}).Free(); err == nil {
		t.Error("more than fits was taken off")
	}
}
