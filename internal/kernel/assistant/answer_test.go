// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// The household of these tests: 12,000 in "Everyday", 2,000 in savings, 300 owed on the card.
func TestAnswers(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Tasks, domain.Task{ID: "a", Title: "Call", Status: domain.StatusOpen}, domain.Task{ID: "b", Title: "Done", Status: domain.StatusDone})
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, domain.Recurring{ID: "tv", Label: "Stream TV", Amount: usd(-1500), Cadence: domain.CadenceMonthly, NextDue: day(4, 9), AccountID: "chk"})
	for text, want := range map[string][]Fact{
		"what did we spend on groceries this month": {{Kind: SaySpent, Name: "Groceries", Amount: usd(40000), Day: day(3, 1), Until: day(3, 18)},
			{Kind: SayMore, Amount: usd(20000), Day: day(2, 1), Until: day(2, 18)}},
		"what did we spend on groceries last month": {{Kind: SaySpent, Name: "Groceries", Amount: usd(20000), Day: day(2, 1), Until: day(2, 28)},
			{Kind: SaySame, Amount: usd(0), Day: day(1, 1), Until: day(1, 31)}},
		"what did we spend on fun last month": {{Kind: SaySpentNothing, Name: "Fun", Day: day(2, 1), Until: day(2, 28)}},
		"what bills are due":                  {{Kind: SayBills, Count: 1, Amount: usd(8000), Until: day(3, 31)}, {Kind: SayBill, Name: "Power", Amount: usd(8000), Day: day(3, 25)}},
		"what bills are due today":            {{Kind: SayNoBills, Until: day(3, 18)}},
		"how are the budgets":                 {{Kind: SayBudget, Name: "Food", Amount: usd(10000), Until: day(3, 31)}},
		"how is the food budget":              {{Kind: SayBudget, Name: "Food", Amount: usd(10000), Until: day(3, 31)}},
		"how much is left for groceries":      {{Kind: SayBudget, Name: "Food", Amount: usd(10000), Until: day(3, 31)}},
		"how is the trip goal":                {{Kind: SayGoal, Name: "Trip", Amount: usd(0), Than: usd(120000)}},
		"what are my subscriptions":           {{Kind: SaySubscriptions, Count: 1, Amount: usd(1500)}},
		"what is our net worth":               {{Kind: SayWorth, Amount: usd(1370000)}},
		"what is the balance of everyday":     {{Kind: SayAccount, Name: "Everyday", Amount: usd(1200000)}},
		"what is the balance of blue card":    {{Kind: SayDebt, Name: "Blue card", Amount: usd(30000)}},
		"how much cash do we have":            {{Kind: SayCash, Amount: usd(1400000)}},
		"what are my tasks":                   {{Kind: SayTasks, Count: 1}},
		// The cash less the bill for power, as on Home (#537).
		"what can we spend":                   {{Kind: SaySpendable, Amount: usd(1392000), Until: day(3, 31)}},
		"is anything unusual":                 {{Kind: SayFindings, Count: 0}},
		"what is the balance of pink card":    {{Kind: CannotSay}},
		"what did we spend at the fishmonger": {{Kind: CannotSay}},
		"what did we spend next month":        {{Kind: CannotSay}},
		"what were the budgets last month":    {{Kind: CannotSay}},
		"what was our net worth last month":   {{Kind: CannotSay}},
	} {
		got, asked := h.put(t, "c-"+text, "q-"+text, text)
		if !sameFacts(got.Says, want) || (asked.Needs == Nothing) != (want[0].Kind != CannotSay) {
			t.Errorf("%q:\n%+v, needs %q, not\n%+v", text, got.Says, asked.Needs, want)
		}
	}
}

func sameFacts(x, y []Fact) bool {
	return slices.EqualFunc(x, y, func(a, b Fact) bool {
		return a.Kind == b.Kind && a.Name == b.Name && a.Amount.Amount == b.Amount.Amount && a.Than.Amount == b.Than.Amount &&
			a.Count == b.Count && a.Day.Equal(b.Day) && a.Until.Equal(b.Until) && slices.Equal(a.Currencies, b.Currencies)
	})
}

func TestAnswersThatAreBelowZero(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("car", day(3, 16), "Dealer", "fun", -2000000), pay("more", day(3, 17), "Corner shop", "food", -15000))
	for text, want := range map[string]Fact{
		"what is our net worth":           {Kind: SayOwed, Amount: usd(645000)},
		"what is the balance of everyday": {Kind: SayDebt, Name: "Everyday", Amount: usd(815000)},
		"how is the food budget":          {Kind: SayBudgetOver, Name: "Food", Amount: usd(5000), Until: day(3, 31)},
	} {
		if got, _ := h.put(t, "c-"+text, "q-"+text, text); !sameFacts(got.Says, []Fact{want}) {
			t.Errorf("%q:\n%+v, not\n%+v", text, got.Says, want)
		}
	}
	// There is nothing to spend on an overdrawn account, so only the savings are left for the roof.
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, domain.Recurring{ID: "roof", Label: "Roof", Amount: usd(-300000), Cadence: domain.CadenceYearly, NextDue: day(3, 28), AccountID: "sav"})
	if got, _ := h.put(t, "c", "q", "what can we spend"); got.Says[0].Kind != SayShort || !got.Says[0].Amount.IsPositive() {
		t.Errorf("%+v", got.Says)
	}
}

// The figures behind "what can we spend" come to the answer, also with an amount that is kept back.
func TestWhatCanBeSpentAddsUp(t *testing.T) {
	for stored, short := range map[string]bool{"": false, `{"Amount":100000,"Currency":"USD"}`: false, `{"Amount":9000000,"Currency":"USD"}`: true} {
		h := household(t)
		if stored != "" {
			h.value(t, kernel.Values, bills.KeepKey, stored)
		}
		got, _ := h.put(t, "c", "q", "what can we spend")
		sum := int64(0)
		kept := false
		for _, f := range must(h.Explain(t.Context(), "q-a"))(t).Figures {
			if f.Says.Kind == FigureCash {
				sum += f.Total.Amount.Amount
			} else {
				sum -= f.Total.Amount.Amount
			}
			kept = kept || f.Says.Kind == FigureKept
		}
		if got.Says[0].Kind != SaySpendable || got.Says[0].Amount.Amount != sum || kept != (stored != "") || (len(got.Says) == 2 && got.Says[1].Kind == SayKeepShort) != short {
			t.Errorf("%s: %+v, and the figures come to %d", stored, got.Says, sum)
		}
	}
}

// What has no exchange rate is named and never hidden in a sum.
func TestAnswersWithoutARate(t *testing.T) {
	h := household(t)
	pounds := func(minor int64) money.Money { return money.New(minor, "GBP") }
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("uk", "London", domain.TypeChecking, pounds(5000)))
	tea := pay("tea", day(3, 10), "Tea house", "fun", 0)
	tea.AccountID, tea.Amount = "uk", pounds(-700)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, tea)
	missing := []string{"GBP"}
	for text, want := range map[string][]Fact{
		"what did we spend this month":        {{Kind: SaySpent, Amount: usd(140000), Day: day(3, 1), Until: day(3, 18)}, {Kind: SayMissing, Currencies: missing}},
		"what did we spend on fun this month": {{Kind: SayUnknown, Name: "Fun", Currencies: missing}},
		"what is our net worth":               {{Kind: SayWorth, Amount: usd(1370000)}, {Kind: SayMissing, Currencies: missing}},
		"what is the balance of london":       {{Kind: SayAccount, Name: "London", Amount: pounds(4300)}},
	} {
		if got, _ := h.put(t, "c-"+text, "q-"+text, text); !sameFacts(got.Says, want) {
			t.Errorf("%q:\n%+v, not\n%+v", text, got.Says, want)
		}
	}
	if got := must(h.Page(t.Context(), View{}))(t); !slices.Equal(got.Unchecked, missing) {
		t.Errorf("%+v", got.Unchecked)
	}
	h.set(t, func(s *settings.Settings) { s.FXRates["GBP"] = currency.Quotes(map[string]float64{"GBP": 1.5})["GBP"] })
	if got, _ := h.put(t, "rated", "rated-q", "what did we spend on fun this month"); !sameFacts(got.Says, []Fact{{Kind: SaySpent, Name: "Fun", Amount: usd(1050), Day: day(3, 1), Until: day(3, 18)}}) {
		t.Errorf("%+v", got.Says)
	}
}

func TestAnswersOfAnEmptyHousehold(t *testing.T) {
	h := &home{Fixture: kerneltest.New(t)}
	h.API = New(h.Kernel)
	page := must(h.Page(t.Context(), View{}))(t)
	if !page.Empty || page.Findings != 0 || page.First != nil || page.Service.State != NoService || page.Total != 0 {
		t.Errorf("%+v", page)
	}
	if got := must(h.Insights(t.Context()))(t); !got.Empty || len(got.Findings)+len(got.Shifts)+len(got.Habits) != 0 || got.Month.Compared != NotCompared {
		t.Errorf("%+v", got)
	}
	for _, text := range []string{"what can we spend", "how much cash do we have", "how are the budgets", "how are the goals", "can we afford $5"} {
		if got, _ := h.put(t, "c-"+text, "q-"+text, text); got.Says[0].Kind != CannotSay {
			t.Errorf("%q: %+v", text, got.Says)
		}
	}
}
