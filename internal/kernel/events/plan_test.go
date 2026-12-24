// SPDX-License-Identifier: MIT

package events_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// rates replaces the exchange rates of the household.
func rates(t *testing.T, f *kerneltest.Fixture, of string) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		known := settings.Settings{BaseCurrency: "USD"}
		if err := json.Unmarshal([]byte(of), &known.FXRates); err != nil {
			return err
		}
		return kernel.PutSettings(tx, known)
	}}); err != nil {
		t.Fatal(err)
	}
}

func planned(amount int64, currency string) *money.Money {
	out := money.New(amount, currency)
	return &out
}

// The trip costs 30.00 dollars, and a euro is 1.25 of them.
func TestWhatIsLeftOfThePlan(t *testing.T) {
	for name, test := range map[string]struct {
		plan *money.Money
		left int64
		used int
	}{
		"nothing planned": {}, "less": {planned(5000, "USD"), 2000, 60}, "all but a little": {planned(3001, "USD"), 1, 99},
		"more": {planned(2000, "USD"), -1000, 150}, "it was to cost nothing": {planned(0, "USD"), -3000, 100}, "in euros": {planned(4000, "EUR"), 2000, 60},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			rates(t, f, `{"EUR": 1.25}`)
			draft := trip()
			draft.Planned = test.plan
			if _, err := api.Add(t.Context(), draft); err != nil {
				t.Fatal(err)
			}
			p := page(t, api)
			row, focus, whole := p.Events[0], p.Focus, course(t, api, "trip").Planned
			if row.Used != test.used || p.Currency != "USD" {
				t.Errorf("%d percent, in %q", row.Used, p.Currency)
			}
			if test.plan == nil {
				if whole != nil || row.Planned != nil || row.Left != nil || focus.Planned != nil || focus.Left != nil {
					t.Errorf("got %+v and %+v", row, focus)
				}
				return
			}
			if *row.Planned != *test.plan || row.Left == nil || row.Left.Amount != money.New(test.left, "USD") || !row.Left.Complete() || *focus.Planned != *test.plan || focus.Left.Amount != row.Left.Amount || whole == nil || *whole != money.New(3000+test.left, "USD") {
				t.Errorf("got %+v and %+v", row, focus)
			}
		})
	}
}

func TestWhatIsLeftNamesWhatIsNotCounted(t *testing.T) {
	f, api := household(t)
	rates(t, f, `{"EUR": 1.25}`)
	kerneltest.Seed(t, f, kernel.Transactions, spend("yen", 7, 5000, "JPY"))
	draft := trip()
	draft.Planned = planned(4000, "EUR")
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	if left := page(t, api).Events[0].Left; left == nil || left.Amount != money.New(2000, "USD") || !slices.Equal(left.Missing, []string{"JPY"}) {
		t.Errorf("got %+v", left)
	}
	// Without a rate for the plan nobody can say what is left of it, but it is still there, and the
	// event can be edited.
	rates(t, f, `{}`)
	row := page(t, api).Events[0]
	if row.Used != 0 || course(t, api, "trip").Planned != nil {
		t.Errorf("without a rate %d percent are used", row.Used)
	}
	if row.Left != nil || row.Planned == nil || *row.Planned != money.New(4000, "EUR") {
		t.Errorf("without a rate %+v", row)
	}
	row.Name = "Lisbon"
	if _, err := api.Edit(t.Context(), events.Edit{Draft: row.Draft, Stamp: row.Stamp}); err != nil {
		t.Errorf("editing the name: %v", err)
	}
	if row = page(t, api).Events[0]; row.Name != "Lisbon" || row.Planned == nil || *row.Planned != money.New(4000, "EUR") {
		t.Errorf("after the edit %+v", row)
	}
	row.Planned = nil
	receipt, err := api.Edit(t.Context(), events.Edit{Draft: row.Draft, Stamp: row.Stamp})
	if err != nil {
		t.Fatal(err)
	}
	if row = page(t, api).Events[0]; row.Planned != nil {
		t.Errorf("the plan was taken away: %+v", row)
	}
	if _, err := f.Undo(t.Context(), receipt.Receipt); err != nil {
		t.Fatal(err)
	}
	if row = page(t, api).Events[0]; row.Planned == nil {
		t.Error("undo does not bring the plan back")
	}
}

// Who gets more back than the event cost has used nothing of the plan.
func TestAnEventThatBroughtMoney(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, spend("back", 8, -9000, "USD"))
	draft := trip()
	draft.Planned = planned(1000, "USD")
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	if row := page(t, api).Events[0]; row.Used != 0 || row.Left.Amount != money.New(7000, "USD") {
		t.Errorf("got %+v", row)
	}
}

func TestPlansThatAreRefused(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()["events"]
	for code, plan := range map[string]*money.Money{events.ProblemPlanned: planned(-1, "USD"), events.ProblemPlannedCurrency: planned(1, "JPY"), events.ProblemPlannedCurrency + " ": planned(1, "")} {
		draft := trip()
		draft.Planned = plan
		_, err := api.Add(t.Context(), draft)
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Field != "planned" || invalid.Problems[0].Code != code && invalid.Problems[0].Code+" " != code {
			t.Errorf("%v: %v", plan, err)
		}
	}
	if len(f.Store.Dump()["events"]) != len(before) {
		t.Error("a refused event is there")
	}
}
