// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/lookback"
)

var wednesday = known{today: day(3, 18), weekStart: time.Monday, base: "USD"}

func TestUnderstanding(t *testing.T) {
	days := func(a, b time.Time) lookback.Period { return lookback.Period{From: a, To: b} }
	for text, want := range map[string]struct {
		topic topic
		words []string
		days  lookback.Period
	}{
		"How much did we spend on dining out last month?": {onSpent, []string{"dining"}, days(day(2, 1), day(2, 28))},
		"What did I spend yesterday":                      {onSpent, nil, days(day(3, 17), day(3, 17))},
		"What did I spend this week":                      {onSpent, nil, days(day(3, 16), day(3, 22))},
		"spending in January":                             {onSpent, nil, days(day(1, 1), day(1, 31))},
		"How much can I safely spend?":                    {topic: onSpendable},
		"What is left to spend":                           {topic: onSpendable},
		"Which bills are coming up this month?":           {onBills, nil, days(day(3, 1), day(3, 31))},
		"What's our net worth":                            {topic: onWorth},
		"how is the vacation goal going":                  {onGoals, []string{"vacation"}, lookback.Period{}},
		"what are my subscriptions":                       {topic: onSubscriptions},
		"what's on my to-do list?":                        {topic: onTasks},
		"which bills are due today":                       {onBills, nil, days(day(3, 18), day(3, 18))},
		"how much is left for groceries":                  {onSpendable, []string{"groceries"}, lookback.Period{}},
		"how much is left of the food budget":             {onBudgets, []string{"food"}, lookback.Period{}},
		"how much cash do we have left":                   {onSpendable, []string{"cash"}, lookback.Period{}},
		"is anything unusual?":                            {topic: onFindings},
		"balance of the savings account":                  {onAccounts, []string{"savings"}, lookback.Period{}},
		"What was our largest purchase last month?":       {onLargest, nil, days(day(2, 1), day(2, 28))},
		"the most expensive purchase this year":           {onLargest, nil, days(day(1, 1), day(12, 31))},
		"our biggest expense for groceries":               {onLargest, []string{"groceries"}, lookback.Period{}},
		"show me the last few transactions":               {topic: onLatest},
		"what have we bought lately":                      {topic: onBought},
		"my latest payments and income":                   {onBought, []string{"and", "income"}, lookback.Period{}},
		"how is our financial health":                     {topic: onHealth},
		"how much did we spend on health":                 {onSpent, []string{"health"}, lookback.Period{}},
		"how much did the biggest spending category get":  {onSpent, []string{"biggest", "category"}, lookback.Period{}},
		// Nobody knows what these ask for.
		"hello there": {}, "tell me a joke": {}, "": {},
	} {
		got := understand(text, wednesday)
		if got.topic != want.topic || !slices.Equal(got.words, want.words) || got.days != want.days || got.timed != (want.days != lookback.Period{}) {
			t.Errorf("%q: %+v", text, got)
		}
	}
}

func TestTwoTimesAreNoTime(t *testing.T) {
	if got := understand("what did we spend yesterday and last month", wednesday); got.topic != "" {
		t.Errorf("%+v", got)
	}
}

func TestUnderstandingAPrice(t *testing.T) {
	for text, want := range map[string]struct {
		price int64
		month time.Time
	}{
		"can we afford a $300 bike by December":  {30000, day(12, 1)},
		"Can I afford $1,250.50?":                {125050, time.Time{}},
		"can we afford 300 dollars next month":   {30000, day(4, 1)},
		"can we afford a $300 bike in January":   {30000, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
		"could we afford a new sofa for $900":    {90000, time.Time{}},
		"can we afford it":                       {},
		"can we afford $300 a month":             {},
		"can we afford $300 and $400":            {},
		"can we afford a loan of $300":           {},
		"can we afford $300 without the bills":   {},
		"can we afford 30% of $300":              {},
		"can we afford $300 in May or in June":   {},
		"can we afford one big shiny red $5 bus": {},
	} {
		got := understand(text, wednesday)
		if (got.topic == onAfford) != (want.price > 0) || got.price.Amount != want.price || !got.month.Equal(want.month) {
			t.Errorf("%q: %+v", text, got)
		}
	}
}

func TestSuggestionsThatNeedTheService(t *testing.T) {
	for _, kind := range []FactKind{StartBudget, StartFinding, StartCredit, SayWorth} {
		if got := means(Fact{Kind: kind, Name: "x"}, wednesday); got.topic != "" {
			t.Errorf("%s: %+v", kind, got)
		}
	}
	if got := means(Fact{Kind: StartAfford, Amount: usd(5), Day: day(3, 1)}, wednesday); !got.month.IsZero() {
		t.Errorf("%+v", got)
	}
}
