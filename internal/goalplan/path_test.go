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

// Partial debt goals charge monthly interest on the full remaining debt principal, not just on
// the goal's remaining target.
func TestPartialDebtGoalChargesInterestOnFullDebt(t *testing.T) {
	// $20,000 debt at 24% APR (2%/mo -> ~$400/mo interest) with a $5,000 goal paying $300/mo:
	// the debt grows every month and the goal is NEVER reached.
	balances, reached, err := Path(Saver{
		Target:      5000_00,
		DebtBalance: 20000_00,
		First:       300_00,
		Monthly:     300_00,
		DebtAPR:     24.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reached || balances != nil {
		t.Fatalf("partial debt goal with $300/mo on $20k@24%%: reached=%v len=%d, want never", reached, len(balances))
	}

	// Paying $800/mo exceeds the ~$400/mo interest and reaches the $5,000 goal, taking longer than
	// paying $800/mo on a $5,000 full debt at 24% APR.
	partialPath, reached, err := Path(Saver{
		Target:      5000_00,
		DebtBalance: 20000_00,
		First:       800_00,
		Monthly:     800_00,
		DebtAPR:     24.0,
	})
	if err != nil || !reached {
		t.Fatalf("partial debt goal at $800/mo: reached=%v, err=%v", reached, err)
	}
	fullPath, reached, err := Path(Saver{
		Target:      5000_00,
		DebtBalance: 5000_00,
		First:       800_00,
		Monthly:     800_00,
		DebtAPR:     24.0,
	})
	if err != nil || !reached {
		t.Fatalf("full debt goal at $800/mo: reached=%v, err=%v", reached, err)
	}
	if len(partialPath) <= len(fullPath) {
		t.Errorf("partial goal took %d months, expected strictly more than full $5k debt (%d months)", len(partialPath), len(fullPath))
	}
}

// Non-amortizing debts and int64 balance overflows must never be reported as reached with a fake date.
func TestNonAmortizingAndOverflowDebtNeverReaches(t *testing.T) {
	cases := []struct {
		name  string
		saver Saver
	}{
		{
			name: "$10k at 36% APR paying $100/mo",
			saver: Saver{
				Target: 10000_00, DebtBalance: 10000_00,
				First: 100_00, Monthly: 100_00, DebtAPR: 36.0,
			},
		},
		{
			name: "$50k at 29.99% APR paying $500/mo",
			saver: Saver{
				Target: 50000_00, DebtBalance: 50000_00,
				First: 500_00, Monthly: 500_00, DebtAPR: 29.99,
			},
		},
		{
			name: "overflow during long pause with extreme APR",
			saver: Saver{
				Target: 10000_00, DebtBalance: 10000_00,
				First: 0, Monthly: 100_00, DebtAPR: 10000.0, Wait: 1200,
			},
		},
	}
	for _, tc := range cases {
		balances, reached, err := Path(tc.saver)
		if err != nil {
			t.Fatalf("%s: unexpected error %v", tc.name, err)
		}
		if reached || balances != nil {
			t.Errorf("%s: got reached=%v (len=%d), want never reached", tc.name, reached, len(balances))
		}
	}

	// A hopeless debt goal ahead of a saving goal in Paths continues consuming its monthly share
	// of Left so the saving goal behind it does not falsely steal its payment.
	same := func(_ int, amount int64) (int64, error) { return amount, nil }
	savers := []Saver{
		{Target: 20000_00, DebtBalance: 20000_00, First: 300_00, Monthly: 300_00, DebtAPR: 24.0},
		{Target: 1200_00, First: 100_00, Monthly: 100_00},
	}
	got, err := Paths(savers, &Left{First: 350_00, Amount: 350_00, Value: same, Part: same})
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != nil {
		t.Errorf("non-amortizing debt goal should be nil, got len %d", len(got[0]))
	}
	if len(got[1]) != 24 {
		t.Errorf("saving goal behind hopeless debt took %d months, want 24 ($50/mo leftover)", len(got[1]))
	}
}

// LeastDebt agrees with Path to the exact minor unit for full and partial debt goals, including
// high-APR loans where payoff.LevelPayment overshoots by up to 2.5% and finishes 1 month early.
func TestLeastDebtAgreesWithPathToTheCent(t *testing.T) {
	cases := []struct {
		name    string
		owed    int64
		missing int64
		months  int64
		apr     float64
	}{
		{"$10k full @ 6% over 24m", 10000_00, 10000_00, 24, 6.0},
		{"$10k full @ 30% over 24m", 10000_00, 10000_00, 24, 30.0},
		{"$10k full @ 30% over 40m", 10000_00, 10000_00, 40, 30.0},
		{"$20k partial $5k @ 24% over 12m", 20000_00, 5000_00, 12, 24.0},
		{"$20k partial $5k @ 24% over 36m", 20000_00, 5000_00, 36, 24.0},
		{"$100k tiny $100 @ 24% over 12m", 100000_00, 100_00, 12, 24.0},
		{"1 month @ 30%", 10000_00, 10000_00, 1, 30.0},
		{"0% APR over 12m", 10000_00, 10000_00, 12, 0.0},
	}
	for _, tc := range cases {
		rate, err := DebtMonthlyRate(tc.apr)
		if err != nil {
			t.Fatal(err)
		}
		ask, err := LeastDebt(tc.owed, tc.missing, tc.months, rate)
		if err != nil {
			t.Fatalf("%s: LeastDebt err = %v", tc.name, err)
		}
		balances, reached, err := Path(Saver{
			Target:      tc.missing,
			DebtBalance: tc.owed,
			First:       ask,
			Monthly:     ask,
			DebtAPR:     tc.apr,
		})
		if err != nil || !reached || int64(len(balances)) > tc.months {
			t.Errorf("%s: ask=%d did not reach in %d months (reached=%v len=%d err=%v)", tc.name, ask, tc.months, reached, len(balances), err)
		}
		if ask > 0 {
			short, shortReached, err := Path(Saver{
				Target:      tc.missing,
				DebtBalance: tc.owed,
				First:       ask - 1,
				Monthly:     ask - 1,
				DebtAPR:     tc.apr,
			})
			if err != nil {
				t.Fatal(err)
			}
			if shortReached && int64(len(short)) <= tc.months {
				t.Errorf("%s: ask-1 (%d) also reached in %d <= %d months", tc.name, ask-1, len(short), tc.months)
			}
		}
	}
}
