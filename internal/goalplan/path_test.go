// SPDX-License-Identifier: MIT

package goalplan

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalinterest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func growth(t *testing.T, percent int64) money.Rate {
	t.Helper()
	rate, err := money.NewRate(percent, 100)
	if err != nil {
		t.Fatal(err)
	}
	return rate
}

func TestPath(t *testing.T) {
	for name, c := range map[string]struct {
		saver Saver
		want  []int64
	}{
		"the last one is only what is missing": {Saver{Have: 100, Target: 1000, First: 400, Monthly: 400}, []int64{500, 900, 1000}},
		"the first month has begun":            {Saver{Target: 1000, First: 0, Monthly: 500}, []int64{0, 500, 1000}},
		"reached already":                      {Saver{Have: 1000, Target: 1000, First: 5, Monthly: 5}, []int64{1000}},
		"interest from the second month on":    {Saver{Have: 1000, Target: 1210, Growth: growth(t, 10)}, []int64{1000, 1100, 1210}},
		"interest passes the target":           {Saver{Have: 1000, Target: 1050, Growth: growth(t, 10)}, []int64{1000, 1100}},
		"nothing a month":                      {Saver{Have: 100, Target: 1000}, nil},
		"more than a hundred years":            {Saver{Target: 1 << 40, First: 1, Monthly: 1}, nil},
	} {
		got, reached, err := Path(c.saver)
		if err != nil || reached != (c.want != nil) || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, %v, %v", name, got, reached, err)
		}
	}
	if _, _, err := Path(Saver{Target: 5, Monthly: -1}); !errors.Is(err, goalinterest.ErrInvalid) {
		t.Errorf("got %v", err)
	}
}

// TestPathsShareWhatIsLeft gives two goals 300 a month together, one of them in a currency worth two of
// the household's. What the first no longer needs goes to the second.
func TestPathsShareWhatIsLeft(t *testing.T) {
	left := &Left{First: 100, Amount: 300,
		Value: func(i int, amount int64) (int64, error) { return amount * int64(i+1), nil },
		Part:  func(i int, value int64) (int64, error) { return value / int64(i+1), nil }}
	got, err := Paths([]Saver{{Target: 500, First: 200, Monthly: 200}, {Target: 200, First: 100, Monthly: 100}}, left)
	if err != nil || !reflect.DeepEqual(got, [][]int64{{100, 300, 500}, {0, 50, 100, 200}}) {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := left.Give(-5, []int64{10, 10}); err != nil || !reflect.DeepEqual(got, []int64{0, 0}) {
		t.Errorf("less than nothing gives %v, %v", got, err)
	}
	broken := errors.New("no rate")
	left.Value = func(int, int64) (int64, error) { return 0, broken }
	if _, err := Paths([]Saver{{Target: 5, First: 1, Monthly: 1}}, left); !errors.Is(err, broken) {
		t.Errorf("got %v", err)
	}
	left.Value = func(_ int, amount int64) (int64, error) { return amount * 1000, nil }
	left.Part = func(int, int64) (int64, error) { return 0, broken }
	if _, err := left.Give(10, []int64{5}); !errors.Is(err, broken) {
		t.Errorf("got %v", err)
	}
}

func TestHowAGoalGoesOn(t *testing.T) {
	today := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
	stored := domain.Goal{TargetAmount: money.New(120000, "USD"), CurrentAmount: money.New(30000, "USD"), TargetDate: time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC),
		Contributions: []domain.GoalContribution{{Amount: money.New(10000, "USD"), At: today}}}
	rates := currency.Rates{Base: "USD"}
	goal, err := Of(stored, rates, today)
	if err != nil {
		t.Fatal(err)
	}
	// It had $200 when March began, so four months of $250, and $100 of March is done.
	saver, err := goal.Saver(goal.Part.Amount)
	if err != nil || goal.Part.Amount != 25000 || saver.First != 15000 || saver.Monthly != 25000 || saver.Have != 30000 {
		t.Errorf("got %+v, %v", saver, err)
	}
	if path, _, err := Path(saver); err != nil || len(path) != 4 || path[3] != 120000 {
		t.Errorf("it is there in June: %v, %v", path, err)
	}
	if got := goal.StartsOn(today); !got.Equal(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("got %v", got)
	}
	stored.PausedUntil = time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	if goal, err = Of(stored, rates, today); err != nil {
		t.Fatal(err)
	}
	if saver, err = goal.Saver(100); err != nil || saver.First != 100 || !goal.StartsOn(today).Equal(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("paused: %+v, %v", saver, err)
	}
	part, err := PartFrom(stored, money.New(20000, "USD"), time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || *part != money.New(20000, "USD") {
		t.Errorf("$1,000 in five months: %v, %v", part, err)
	}
	stored.TargetDate = time.Time{}
	if part, err = PartFrom(stored, money.New(0, "USD"), today); err != nil || part != nil {
		t.Errorf("without a day: %v, %v", part, err)
	}
}
