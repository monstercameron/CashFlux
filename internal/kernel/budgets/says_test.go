// SPDX-License-Identifier: MIT

package budgets

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func dollars(cents int64) money.Money { return money.New(cents, "USD") }

func inDollars(cents int64) kernel.Total { return kernel.Total{Amount: dollars(cents)} }

func TestByHowMuchAllBudgetsAreOver(t *testing.T) {
	for name, c := range map[string]struct {
		whole Whole
		want  int64
	}{
		"something left":          {Whole{Left: inDollars(500)}, 0},
		"nothing left":            {Whole{Left: inDollars(0), PaidByTransfer: dollars(0)}, 0},
		"spent too much":          {Whole{Left: inDollars(-700), Standing: OverLimit, By: dollars(700)}, 700},
		"a transfer went over":    {Whole{Left: inDollars(500), PaidByTransfer: dollars(800)}, 300},
		"what the standing knows": {Whole{Left: inDollars(-700), Standing: OverLimit, By: dollars(900)}, 900},
	} {
		if c.whole.PaidByTransfer.Currency == "" {
			c.whole.PaidByTransfer = dollars(0)
		}
		if got := c.whole.Over(); got != dollars(c.want) {
			t.Errorf("%s: %v, want %d", name, got, c.want)
		}
	}
}

func TestWhatThePlanStillAllows(t *testing.T) {
	whole := func(left int64, standing Standing) *Whole {
		return &Whole{Left: inDollars(left), PaidByTransfer: dollars(0), Standing: standing}
	}
	for name, c := range map[string]struct {
		page Page
		want int64 // 0 for nothing to say
	}{
		"all budgets":        {Page{Whole: whole(500, Fine), Opening: Opening{Case: AllFine, Left: inDollars(900)}}, 500},
		"all of it gone":     {Page{Whole: whole(0, Fine)}, 0},
		"over":               {Page{Whole: whole(500, OverLimit)}, 0},
		"each is fine":       {Page{Opening: Opening{Case: AllFine, Left: inDollars(900)}}, 900},
		"one amount for all": {Page{Opening: Opening{Case: FlexLeft, Amount: inDollars(400)}}, 400},
		"another answer":     {Page{Opening: Opening{Case: OneOver, Amount: inDollars(400)}}, 0},
	} {
		got := c.page.PlanLeft()
		if (got != nil) != (c.want != 0) || got != nil && *got != dollars(c.want) {
			t.Errorf("%s: %v, want %d", name, got, c.want)
		}
	}
}

func TestIncomeWithoutAJobAndNoIncome(t *testing.T) {
	free, none := dollars(500), dollars(0)
	spare := Page{Phase: Current, Unassigned: &free}
	past, flex, planned := spare, spare, spare
	past.Phase, flex.Pool, planned.Unassigned = Past, &Pool{}, &none
	if !spare.Spare() || past.Spare() || flex.Spare() || planned.Spare() || (Page{Phase: Current}).Spare() {
		t.Error("what can still get a job is said wrongly")
	}
	poor := Page{Phase: Current, Method: ZeroBased, Income: inDollars(0)}
	earns, one, other, unknown := poor, poor, poor, poor
	earns.Income, one.MemberID, other.Method, unknown.Income.Missing = inDollars(1), "sam", Envelope, []string{"CHF"}
	if !poor.EarnsNothing() || earns.EarnsNothing() || one.EarnsNothing() || other.EarnsNothing() || unknown.EarnsNothing() {
		t.Error("that there is no income to plan with is said wrongly")
	}
}
