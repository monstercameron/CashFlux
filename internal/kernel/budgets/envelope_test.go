// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// lefts returns what the budgets of a month have left, by their name.
func lefts(t *testing.T, api budgets.API, month time.Month) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, l := range page(t, api, monthOf(month)).Budgets {
		out[l.ID] = l.Left.Amount
	}
	return out
}

// Envelopes begin with the money of the month they are chosen in. What was left or overspent in the years
// before does not come back (#910).
func TestEnvelopesBeginWhenTheyAreChosen(t *testing.T) {
	f, api := small(t, limit("food", 10000), limit("fun", 5000))
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("old", "food", date(time.January, 5).AddDate(-3, 0, 0), 100),
		spend("much", "fun", date(time.January, 5), 90000),
		spend("now", "food", date(time.March, 2), 3000), spend("fun", "fun", date(time.March, 2), 1000))
	before := lefts(t, api, time.March)
	receipt, err := api.SetMethod(t.Context(), budgets.Envelope)
	if err != nil {
		t.Fatal(err)
	}
	if got := lefts(t, api, time.March); got["food"] != 7000 || got["fun"] != 4000 {
		t.Errorf("in the month they begin the envelopes hold %v", got)
	}
	if got := lefts(t, api, time.April); got["food"] != 17000 || got["fun"] != 9000 {
		t.Errorf("a month later the envelopes hold %v, not what stayed in them", got)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := lefts(t, api, time.March); got["food"] != before["food"] || !stored(t, f, "food").RolloverStart.IsZero() {
		t.Errorf("undoing the change leaves %v", got)
	}
}

// A budget that carried money over before keeps what is in it.
func TestAnEnvelopeKeepsWhatWasCarried(t *testing.T) {
	carries := limit("food", 10000)
	carries.Rollover, carries.RolloverStart = true, date(time.February, 1)
	_, api := small(t, carries)
	if _, err := api.SetMethod(t.Context(), budgets.Envelope); err != nil {
		t.Fatal(err)
	}
	if got := lefts(t, api, time.March); got["food"] != 20000 {
		t.Errorf("the envelope holds %v", got)
	}
}

// One budget can be an envelope in a household with another method, and the other way round.
func TestOneEnvelope(t *testing.T) {
	f, api := small(t, limit("food", 10000), limit("fun", 5000))
	kerneltest.Seed(t, f, kernel.Transactions, spend("feb", "food", date(time.February, 2), 1000))
	choose := func(method budgets.Method) {
		t.Helper()
		form := form(t, api, "food", date(time.March, 10))
		form.Method = method
		if _, err := api.Edit(t.Context(), budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}); err != nil {
			t.Fatal(err)
		}
	}
	choose(budgets.Envelope)
	if got := lefts(t, api, time.April); got["food"] != 20000 || got["fun"] != 5000 {
		t.Errorf("in April there is %v left", got)
	}
	if _, err := api.SetMethod(t.Context(), budgets.Envelope); err != nil {
		t.Fatal(err)
	}
	choose(budgets.Simple)
	if got := lefts(t, api, time.April); got["food"] != 10000 || got["fun"] != 10000 {
		t.Errorf("with one limit among envelopes there is %v left in April", got)
	}
}

// Every other reader of budgets sees the same amounts, and an envelope cannot borrow from its next month,
// which gets what is missing anyway.
func TestEnvelopesAreTheSameEverywhere(t *testing.T) {
	f, api := small(t, limit("food", 10000))
	if _, err := api.SetMethod(t.Context(), budgets.Envelope); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(kerneltest.Now.AddDate(0, 1, 0))
	kerneltest.Seed(t, f, kernel.Transactions, spend("apr", "food", date(time.April, 2), 25000))
	if got := lefts(t, api, time.April); got["food"] != -5000 {
		t.Fatalf("the envelope holds %v", got)
	}
	elsewhere, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (budgeting.ViewInput, error) { return kernelread.Budgets(r, f.Clock.Now()) })
	if err != nil {
		t.Fatal(err)
	}
	if got := budgeting.EvaluateViewBudget(stored(t, f, "food"), elsewhere).Status.Remaining; got != usd(-5000) {
		t.Errorf("other pages see %v", got)
	}
	_, err = api.CoverOffer(t.Context(), budgets.CoverAsk{Day: date(time.April, 10), FromNext: true})
	if !slices.Contains(codes(err), budgets.ProblemFromNext) {
		t.Errorf("borrowing from the next month: %v", err)
	}
}

// A budget lets what is left go, or a household leaves its envelopes, or takes them again. The months before keep what they had,
// this one follows the change, and Undo takes it back whole.
func TestTheMonthsBeforeKeepWhatWasCarried(t *testing.T) {
	carryOver := func(on bool) func(*testing.T, budgets.API) (kernel.Receipt, error) {
		return func(t *testing.T, api budgets.API) (kernel.Receipt, error) {
			f := form(t, api, "food", date(time.March, 18))
			f.Draft.CarryOver = on
			return api.Edit(t.Context(), budgets.Edit{Draft: f.Draft, Stamp: f.Stamp})
		}
	}
	method := func(m budgets.Method) func(*testing.T, budgets.API) (kernel.Receipt, error) {
		return func(t *testing.T, api budgets.API) (kernel.Receipt, error) { return api.SetMethod(t.Context(), m) }
	}
	own := func(m budgets.Method) func(*testing.T, budgets.API) (kernel.Receipt, error) {
		return func(t *testing.T, api budgets.API) (kernel.Receipt, error) {
			f := form(t, api, "food", date(time.March, 18))
			f.Draft.Method = m
			return api.Edit(t.Context(), budgets.Edit{Draft: f.Draft, Stamp: f.Stamp})
		}
	}
	for name, tt := range map[string]struct {
		household budgets.Method
		carries   bool
		off, on   func(*testing.T, budgets.API) (kernel.Receipt, error)
	}{
		"carry over":           {budgets.Simple, true, carryOver(false), carryOver(true)},
		"household":            {budgets.Envelope, false, method(budgets.Simple), method(budgets.Envelope)},
		"the budget's own way": {budgets.Envelope, false, own(budgets.Simple), own("")},
	} {
		t.Run(name, func(t *testing.T) {
			food := limit("food", 10000)
			food.Rollover, food.RolloverStart = tt.carries, date(time.January, 1)
			f, api := small(t, food)
			if _, err := api.SetMethod(t.Context(), tt.household); err != nil {
				t.Fatal(err)
			}
			food = stored(t, f, "food")
			food.RolloverStart = date(time.January, 1)
			kerneltest.Seed(t, f, kernel.Budgets, food)
			kerneltest.Seed(t, f, kernel.Transactions, spend("jan", "food", date(time.January, 5), 4000), spend("feb", "food", date(time.February, 5), 13000), spend("mar", "food", date(time.March, 5), 1000))
			want := func(when string, months ...int64) {
				t.Helper()
				for i, left := range months {
					if got := lefts(t, api, time.January+time.Month(i))["food"]; got != left {
						t.Errorf("%s: %s has %d left, want %d", when, time.January+time.Month(i), got, left)
					}
				}
			}
			want("before", 6000, 3000, 12000, 22000)
			receipt, err := tt.off(t, api)
			if err != nil {
				t.Fatal(err)
			}
			want("when it stops", 6000, 3000, 9000, 10000)
			if _, err = f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(stored(t, f, "food"), food) {
				t.Errorf("after Undo it is %+v (%v), want %+v", stored(t, f, "food"), err, food)
			}
			want("after Undo", 6000, 3000, 12000, 22000)
			for _, change := range []func(*testing.T, budgets.API) (kernel.Receipt, error){tt.off, tt.on} {
				if _, err = change(t, api); err != nil {
					t.Fatal(err)
				}
			}
			want("off and on again", 6000, 3000, 12000, 22000)
		})
	}
}

// A budget in yen, for which there is no exchange rate, began or stopped to carry over in March. What each month before hands on
// lacks the yen or not as it was then, whichever month asks.
func TestWhatAMonthHandsOnLacksIsTheSameInTheNext(t *testing.T) {
	for name, tt := range map[string]struct {
		carried bool
		lacks   []int // of what January, February, March and April hand on
	}{
		"it begins to carry over": {false, []int{1, 1, 0, 0}},
		"it stops":                {true, []int{0, 0, 1, 1}},
	} {
		t.Run(name, func(t *testing.T) {
			food := domain.Budget{ID: "food", Limit: money.New(10000, "JPY"), Rollover: tt.carried, RolloverStart: date(time.January, 1)}
			_, api := small(t, food)
			if _, err := api.SetPoolLeftover(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			f := form(t, api, "food", date(time.March, 18))
			f.Draft.CarryOver = !tt.carried
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: f.Draft, Stamp: f.Stamp}); err != nil {
				t.Fatal(err)
			}
			for i, lacks := range tt.lacks {
				month := date(time.January+time.Month(i), 1)
				closing, err := api.Closing(t.Context(), month, "")
				if err != nil {
					t.Fatal(err)
				}
				next, err := api.Page(t.Context(), budgets.View{From: month.AddDate(0, 1, 0), To: month.AddDate(0, 2, -1)})
				if err != nil {
					t.Fatal(err)
				}
				wantCarried := closing.Goes.Missing
				if tt.carried && month.Month() == time.February {
					// Food stops carrying in March, so its unrated February balance is released into March's CarriedIn.
					wantCarried = closing.Stays.Missing
				}
				if len(closing.Goes.Missing) != lacks || !slices.Equal(next.CarriedIn.Missing, wantCarried) {
					t.Errorf("%s hands on without %v (stays %v), and the next month has it without %v, want %d", month.Month(), closing.Goes.Missing, closing.Stays.Missing, next.CarriedIn.Missing, lacks)
				}
			}
		})
	}
}

// What is left stays in a budget for one month at most from March on, and not for good. The months before keep what they had,
// March takes over no more than one month has, and it is as before when that is undone or changed back.
func TestTheMonthsBeforeKeepForHowLongTheyCarried(t *testing.T) {
	food := limit("food", 10000)
	food.Rollover, food.RolloverStart, food.EffectiveFrom = true, date(time.January, 1).AddDate(-1, 0, 0), date(time.January, 1).AddDate(-1, 0, 0)
	f, api := small(t, food)
	kerneltest.Seed(t, f, kernel.Transactions, spend("jan", "food", date(time.January, 5), 4000), spend("mar", "food", date(time.March, 5), 1000))
	change := func(periods int) kernel.Receipt {
		t.Helper()
		form := form(t, api, "food", date(time.March, 18))
		form.Draft.CarryPeriods = periods
		receipt, err := api.Edit(t.Context(), budgets.Edit{Draft: form.Draft, Stamp: form.Stamp})
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	want := func(when string, months ...int64) {
		t.Helper()
		for i, left := range months {
			if got := lefts(t, api, time.January+time.Month(i))["food"]; got != left {
				t.Errorf("%s: %s has %d left, want %d", when, time.January+time.Month(i), got, left)
			}
		}
	}
	forGood := []int64{126000, 136000, 145000, 155000}
	want("before", forGood...)
	was := stored(t, f, "food")
	receipt := change(1)
	want("for one month", 126000, 136000, 19000, 20000)
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(stored(t, f, "food"), was) {
		t.Errorf("after Undo it is %+v (%v), want %+v", stored(t, f, "food"), err, was)
	}
	change(1)
	change(2)
	want("for two months", 126000, 136000, 29000, 30000)
	change(0)
	want("for good again", forGood...)
	if now := stored(t, f, "food"); now.CarriedUntil != nil {
		t.Errorf("it is written down that it changed: %v", now.CarriedUntil)
	}
}
