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

// What others bring to a debt comes whatever is left in the month, and only the rest is asked of that (#780).
func TestPathsWithBills(t *testing.T) {
	left := &Left{First: 0, Amount: 10,
		Value: func(_ int, amount int64) (int64, error) { return amount, nil },
		Part:  func(_ int, value int64) (int64, error) { return value, nil }}
	got, err := Paths([]Saver{{Target: 500, Due: 50, Bills: 100, First: 20, Monthly: 40}, {Target: 20, First: 20, Monthly: 20}}, left)
	// The bills alone end the first in the sixth month; the 10 a month end it in the fifth, and then the second starts.
	if err != nil || !reflect.DeepEqual(got, [][]int64{{50, 160, 270, 380, 490, 500}, {0, 0, 0, 0, 0, 10, 20}}) {
		t.Errorf("got %v, %v", got, err)
	}
	if got, reached, err := Path(Saver{Have: 5, Target: 250, Bills: 100}); err != nil || !reached || !reflect.DeepEqual(got, []int64{5, 105, 205, 250}) {
		t.Errorf("bills alone: %v, %v, %v", got, reached, err)
	}
	for _, s := range []Saver{{Target: 5, Due: -1}, {Target: 5, Bills: -1}} {
		if _, _, err := Path(s); !errors.Is(err, goalinterest.ErrInvalid) {
			t.Errorf("%+v: %v", s, err)
		}
	}
}

// Two goals pay off one loan. The second has what the first gets and no more than that: nothing while there
// is nothing left, and it takes over when the first has what it wanted (#780).
func TestPathsOfGoalsForOneDebt(t *testing.T) {
	same := func(_ int, amount int64) (int64, error) { return amount, nil }
	savers := []Saver{{Target: 200, First: 100, Monthly: 100}, {Target: 500, First: 120, Monthly: 120, With: []int{0}}}
	for there, want := range map[int64][][]int64{
		1000: {{100, 200}, {120, 240, 360, 480, 500}},
		50:   {{50, 100, 150, 200}, {50, 100, 150, 200, 250, 300, 350, 400, 450, 500}},
		0:    {nil, nil},
	} {
		got, err := Paths(savers, &Left{First: there, Amount: there, Value: same, Part: same})
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("with %d a month: %v, %v; want %v", there, got, err, want)
		}
	}
}

// While a goal is paused only the bills pay, and then it gets its amount as well (#780).
func TestAPathThatWaits(t *testing.T) {
	got, reached, err := Path(Saver{Target: 500, Due: 50, Bills: 100, First: 70, Monthly: 80, Wait: 2})
	if err != nil || !reached || !reflect.DeepEqual(got, []int64{50, 150, 330, 500}) {
		t.Errorf("got %v, %v, %v", got, reached, err)
	}
}

// Two goals for the same loan in different currencies convert what the first wants and gets (#855).
func TestPathsOfGoalsForOneDebtAcrossCurrencies(t *testing.T) {
	// Saver 0 is USD (worth 1.00 USD), saver 1 is EUR (worth 1.25 USD -> 1 USD = 0.80 EUR).
	usdToEur := func(_ int, amount int64) (int64, error) { return amount * 4 / 5, nil }
	savers := []Saver{
		{Target: 1200, Due: 100, Bills: 100, First: 200, Monthly: 200},
		{Target: 960, Due: 80, Bills: 80, First: 200, Monthly: 200, With: []int{0}, Convert: usdToEur},
	}
	// Saver 0 wants 200 USD (= 160 EUR), so saver 1 asks only for 40 EUR more each month -> 80+160+40 = 280 EUR/month.
	got, err := Paths(savers, nil)
	if err != nil || !reflect.DeepEqual(got, [][]int64{{300, 600, 900, 1200}, {280, 560, 840, 960}}) {
		t.Errorf("got %v, %v", got, err)
	}
	broken := errors.New("no rate")
	savers[1].Convert = func(int, int64) (int64, error) { return 0, broken }
	if _, err := Paths(savers, nil); !errors.Is(err, broken) {
		t.Errorf("convert error: got %v", err)
	}
}
