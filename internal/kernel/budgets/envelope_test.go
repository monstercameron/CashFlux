// SPDX-License-Identifier: MIT

package budgets_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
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
