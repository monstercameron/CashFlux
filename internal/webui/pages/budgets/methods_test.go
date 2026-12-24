// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// before reports whether a page says one thing before another.
func before(text, first, second string) bool {
	a, b := strings.Index(text, first), strings.Index(text, second)
	return a >= 0 && b > a
}

// A plan for all the income opens with what still has no job, and is done when nothing is left.
func TestPlanEverythingLeadsToZero(t *testing.T) {
	app, api := household(t)
	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets")
	s.WaitFor("what is left to plan", has(s, "You still have $2,150 to plan for March 2026.", "Decide what gets it"))
	if !before(s.Text(), "You still have $2,150", "You have $428 left to spend") {
		t.Errorf("the money to plan does not come first: %s", s.Text())
	}
	s.Press("link", "Plan March 2026")
	s.WaitFor("who can get the rest", has(s, "Give the rest to", "Leave it unplanned"))
	s.Field("Give the rest to").Change("food")
	s.WaitFor("a plan for all of it", has(s, "This gives out $4,200, all your income.", "Gets the rest", "$2,750"))
	inDrawer(s, "Save the plan")
	s.WaitFor("nothing without a job", has(s, "March 2026 is planned, 1 budget changed", "All your income is planned."))
	if got := current(t, api); got.Unassigned == nil || !got.Unassigned.IsZero() || line(t, api, budgets.View{}, "food").Limit != usd(275000) {
		t.Errorf("%v is left, food gets %v", got.Unassigned, line(t, api, budgets.View{}, "food").Limit)
	}
}

func TestPlanEverythingNeedsAnIncome(t *testing.T) {
	app, api := household(t)
	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if _, err := app.Do(t.Context(), kernel.Command{Name: "test.unpaid", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Transactions, "pay"+string(rune('0'+i)))
			return err
		}}); err != nil {
			t.Fatal(err)
		}
	}
	s := open(t, app, api, "/budgets")
	s.WaitFor("what is missing", has(s, "Say what you earn, to see what is left to plan."))
	s.Press("link", "Set your income")
	s.WaitFor("the income", has(s, "How you budget", "Income you count on"))
}

// What is left stays in an envelope, on the page as in the envelope itself (#910).
func TestEnvelopesHoldWhatIsLeft(t *testing.T) {
	app, api := household(t)
	if _, err := api.SetMethod(t.Context(), budgets.Envelope); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets?open=food")
	s.WaitFor("this month", has(s, "Your envelopes hold $428 until", "$172.00 of $600.00"))
	s = open(t, app, api, "/budgets?month=2026-04")
	s.WaitFor("the month after", has(s, "Food", "$1,028.00", "left from March"))
	s = open(t, app, api, "/budgets?edit=food")
	s.WaitFor("the form", has(s, "At most this many periods"))
	if strings.Contains(s.Text(), "Carry over what is left") {
		t.Error("the form asks whether an envelope keeps what is left")
	}
}

// With one amount for everything, budgets that are not on the page have nothing to say.
func TestOneAmountDoesNotMindTheBudgets(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "feast", Date: date(time.March, 6), CategoryID: "food", AccountID: "checking", Amount: usd(-90000)})
	s := open(t, app, api, "/budgets")
	s.WaitFor("the budget that is over", has(s, "Move money", "Add budget"))
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	s = open(t, app, api, "/budgets")
	s.WaitFor("the method with one amount", has(s, "Set an amount for everyday spending to see what is left.", "Everyday spending"))
	for _, other := range []string{"Move money", "Add budget", "Change the amount"} {
		if strings.Contains(s.Text(), other) {
			t.Errorf("the page offers %q", other)
		}
	}
	s.Press("link", "Set the amount")
	s.Fill("Amount", "2000")
	s.Press("button", "Save amount")
	s.WaitFor("what is left", has(s, "left for everyday spending until", "Change the amount"))
}
