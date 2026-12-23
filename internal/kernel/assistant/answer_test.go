// SPDX-License-Identifier: MIT

package assistant

import (
	"math"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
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
		"What's in my account today?":         {{Kind: SayCash, Amount: usd(1400000)}},
		"How are my budgets for March 2026?":  {{Kind: SayBudget, Name: "Food", Amount: usd(10000), Until: day(3, 31)}},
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

// A budget is measured now. A question about another month is never answered with the figures of this
// one (#179), and what is left within the budgets is another figure than what is left to spend.
func TestQuestionsThatGetNoFigure(t *testing.T) {
	h := household(t)
	for _, text := range []string{"How are my budgets for November 2026?", "How are my budgets for January 2040?", "What's my budget status for February 2026?", "Am I over budget in 2027-03?",
		"How much can I spend without going over budget?", "How much have I spent on groceries this quarter?", "Check my balance, how much did I spend on rent?"} {
		if got := must(h.Answer(t.Context(), text))(t); !sameFacts(got, []Fact{{Kind: CannotSay}}) {
			t.Errorf("%q: %+v", text, got)
		}
	}
}

// Money that came back is taken off, a payment for two things counts for each with its own part, and
// what is kept out of reports is kept out here.
func TestWhatWasSpentIsCountedAsInReports(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "pets", Name: "Cats & Dogs", Kind: domain.KindExpense}, domain.Category{ID: "home", Name: "Household", Kind: domain.KindExpense})
	both, hidden := pay("both", day(3, 13), "Store", "", -6000), pay("hidden", day(3, 14), "Vet", "pets", -9000)
	both.Splits = []domain.CategorySplit{{CategoryID: "pets", Amount: usd(-4000)}, {CategoryID: "home", Amount: usd(-2000)}}
	hidden.ExcludeFromReports = true
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("bought", day(3, 10), "Vet", "pets", -10000), pay("back", day(3, 12), "Vet", "pets", 3000), both, hidden)
	kerneltest.Seed(t, h.Fixture, kernel.TxnLinks, domain.TxnLink{ID: "pair", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"bought", "back"}, Amount: usd(3000)})
	h.answers(t, map[string][]Fact{
		"How much did I spend on cats and dogs this month?": {{Kind: SaySpent, Name: "Cats & Dogs", Amount: usd(11000), Day: day(3, 1), Until: day(3, 18)}},
		"How much did I spend on household this month?":     {{Kind: SaySpent, Name: "Household", Amount: usd(2000), Day: day(3, 1), Until: day(3, 18)}},
	})
}

// A sum that is too large for the app is an error and never a figure.
func TestASumThatIsTooLargeIsNoAnswer(t *testing.T) {
	h := household(t)
	h.Broken("a balance beyond counting", integrity.CheckBalance)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("huge", day(3, 17), "Work", "pay", math.MaxInt64))
	for _, text := range []string{"What is my balance?", "what is the balance of everyday", "what is our net worth", "what can we spend"} {
		if got, err := h.Answer(t.Context(), text); err == nil {
			t.Errorf("%q: %+v", text, got)
		}
	}
}

// The next answer is in the currency the household has chosen meanwhile, with its rates.
func TestAnswersFollowTheSettings(t *testing.T) {
	h := household(t)
	h.set(t, func(s *settings.Settings) {
		s.BaseCurrency, s.FXRates = "EUR", currency.Quotes(map[string]float64{"USD": 0.5})
	})
	for text, want := range map[string]int64{"What is my balance?": 700000, "what is our net worth": 685000} {
		if got := must(h.Answer(t.Context(), text))(t); len(got) != 1 || got[0].Amount != money.New(want, "EUR") {
			t.Errorf("%q: %+v", text, got)
		}
	}
}

// A budget that cannot be worked out names the currency that has no rate, also when it is that of a
// payment. When something else is wrong nobody is sent to the exchange rates.
func TestBudgetsThatCannotBeWorkedOut(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, domain.Budget{ID: "b-fun", Name: "Treats", CategoryID: "fun", Period: domain.PeriodYearly, Limit: usd(120000), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID})
	h.answers(t, map[string][]Fact{"how is the treats budget": {{Kind: SayBudget, Name: "Treats", Amount: usd(120000), Until: day(12, 31)}}})
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("uk", "London", domain.TypeChecking, money.New(5000, "GBP")))
	tea := pay("tea", day(3, 10), "Tea house", "fun", 0)
	tea.AccountID, tea.Amount = "uk", money.New(-700, "GBP")
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, tea)
	h.answers(t, map[string][]Fact{"how is the treats budget": {{Kind: SayUnknown, Name: "Treats", Currencies: []string{"GBP"}}}})
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("huge", day(3, 11), "Corner shop", "food", -math.MaxInt64))
	if got, err := h.Answer(t.Context(), "how are the budgets"); err == nil {
		t.Errorf("%+v", got)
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
