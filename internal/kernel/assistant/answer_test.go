// SPDX-License-Identifier: MIT

package assistant

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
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
		"what is our net worth":               {{Kind: SayWorth, Amount: usd(1370000)}, {Kind: SayMadeOf, Amount: usd(1400000), Than: usd(30000)}},
		"Show me my total assets":             {{Kind: SayWorth, Amount: usd(1370000)}, {Kind: SayMadeOf, Amount: usd(1400000), Than: usd(30000)}},
		"What did I spend the most on?":       {{Kind: SayMost, Name: "Rent", Amount: usd(100000), Day: day(3, 1), Until: day(3, 18)}, {Kind: SayOutOf, Amount: usd(140000), Day: day(3, 1), Until: day(3, 18)}},
		"what is the balance of everyday":     {{Kind: SayAccount, Name: "Everyday", Amount: usd(1200000)}},
		"what is the balance of blue card":    {{Kind: SayDebt, Name: "Blue card", Amount: usd(30000)}},
		"How much do I owe?":                  {{Kind: SayDebt, Amount: usd(30000)}},
		"¿Cuánto debo?":                       {{Kind: SayDebt, Amount: usd(30000)}},
		"¿Cuánto debemos en total?":           {{Kind: SayDebt, Amount: usd(30000)}},
		"How much do we owe on blue card?":    {{Kind: SayDebt, Name: "Blue card", Amount: usd(30000)}},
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
		"what were the budgets last month":    {{Kind: SayBudgetWas, Name: "Food", Amount: usd(30000), Day: day(2, 28)}},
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
	for text, want := range map[string][]Fact{
		"what is our net worth":           {{Kind: SayOwed, Amount: usd(645000)}, {Kind: SayMadeOf, Amount: usd(200000), Than: usd(845000)}},
		"what is the balance of everyday": {{Kind: SayOverdrawn, Name: "Everyday", Amount: usd(815000)}},
		"how is the food budget":          {{Kind: SayBudgetOver, Name: "Food", Amount: usd(5000), Until: day(3, 31)}},
	} {
		if got, _ := h.put(t, "c-"+text, "q-"+text, text); !sameFacts(got.Says, want) {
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

func TestWhatCanBeSpentAddsUpWithOverdrawnAccount(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, domain.Account{
		ID: "over", Name: "Side checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: usd(-15000),
	})
	got, _ := h.put(t, "c-over", "q-over", "what can we spend")
	// Cash is $14,000, overdrawn is $150, Power bill is $80 -> $13,770 left to spend.
	if got.Says[0].Kind != SaySpendable || got.Says[0].Amount != usd(1377000) {
		t.Fatalf("got %+v, want SaySpendable $13,770", got.Says)
	}
	figures := must(h.Explain(t.Context(), "q-over-a"))(t).Figures
	var sum int64
	overdrawnFound := false
	for _, f := range figures {
		if f.Says.Kind == FigureCash {
			sum += f.Total.Amount.Amount
		} else {
			sum -= f.Total.Amount.Amount
		}
		if f.Says.Kind == FigureOverdrawn {
			overdrawnFound = true
			if f.Total.Amount != usd(15000) || f.Says.Count != 1 {
				t.Errorf("FigureOverdrawn = %+v, want $150 count 1", f)
			}
		}
	}
	if !overdrawnFound || sum != got.Says[0].Amount.Amount {
		t.Fatalf("overdrawnFound=%v breakdown sums to %d, want %d (figures=%+v)", overdrawnFound, sum, got.Says[0].Amount.Amount, figures)
	}
	// The Totals payload sent to a service also names overdrawn accounts so its totals add up.
	h.put(t, "c-send", "q-send", unknownQuestion)
	h.send(t, "q-send-a", Totals)
	if payload := sentText(h.service.asked[0]); !strings.Contains(payload, "overdrawn accounts") {
		t.Fatalf("Totals payload omitted overdrawn accounts:\n%s", payload)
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
		"what is our net worth":               {{Kind: SayWorth, Amount: usd(1370000)}, {Kind: SayMadeOf, Amount: usd(1400000), Than: usd(30000)}, {Kind: SayMissing, Currencies: missing}},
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

// What is left within the budgets is another figure than what is left to spend.
func TestQuestionsThatGetNoFigure(t *testing.T) {
	h := household(t)
	for _, text := range []string{"Am I over budget in 2027-03?", "how are the budgets this year", "How much can I spend without going over budget?", "How much have I spent on groceries this quarter?", "Check my balance, how much did I spend on rent?"} {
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
		if got := must(h.Answer(t.Context(), text))(t); len(got) == 0 || got[0].Amount != money.New(want, "EUR") {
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

// A question about a month is answered with the figures of that month, or with none (#179).
func TestBudgetsOfAMonth(t *testing.T) {
	h := household(t)
	limit := func(id, name, category string, period domain.Period, amount int64) domain.Budget {
		return domain.Budget{ID: id, Name: name, CategoryID: category, Period: period, Limit: usd(amount), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID}
	}
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "nest", Name: "Nest egg", Kind: domain.KindExpense})
	saving := limit("b-nest", "Nest egg", "nest", domain.PeriodMonthly, 10000)
	saving.Direction = domain.DirectionSave
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, saving, limit("b-rent", "Home", "rent", domain.PeriodYearly, 250000))
	// The week of the last day of February can end on March 1. What was paid then came after that day.
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, limit("b-fun", "Treats", "fun", domain.PeriodWeekly, 5000))
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("fair", day(2, 24), "Fair", "fun", -7000), pay("late", day(3, 1), "Fair", "fun", -900))
	// A budget for saving counts what is moved to another account, and not what is spent.
	save := func(id string, on time.Time, minor int64) {
		h.Broken("saving budget test seeds category on transfer", integrity.CheckTransferExtras)
		out, in := pay(id, on, "Nest", "nest", -minor), pay(id+"-in", on, "Nest", "nest", minor)
		out.TransferAccountID, in.AccountID, in.TransferAccountID = "sav", "sav", "chk"
		kerneltest.Seed(t, h.Fixture, kernel.Transactions, out, in)
	}
	save("saved", day(2, 10), 12000)
	save("little", day(3, 10), 4000)
	h.answers(t, map[string][]Fact{
		"What's my food budget status for February 2026?": {{Kind: SayBudgetWas, Name: "Food", Amount: usd(30000), Day: day(2, 28)}},
		"How was the food budget in March 2026?":          {{Kind: SayBudget, Name: "Food", Amount: usd(10000), Until: day(3, 31)}},
		"How was the home budget in February?":            {{Kind: SayBudgetWas, Name: "Home", Amount: usd(50000), Day: day(2, 28)}},
		"How is the home budget?":                         {{Kind: SayBudgetOver, Name: "Home", Amount: usd(50000), Until: day(12, 31)}},
		"How was the treats budget last month?":           {{Kind: SayBudgetWasOver, Name: "Treats", Amount: usd(2000), Day: day(2, 28)}},
		"How is the nest egg budget?":                     {{Kind: SayBudgetShort, Name: "Nest egg", Amount: usd(6000), Until: day(3, 31)}},
		"How was the nest egg budget last month?":         {{Kind: SayBudgetWasMet, Name: "Nest egg", Amount: usd(12000), Day: day(2, 28)}},
		"How was the nest egg budget in January?":         {{Kind: SayBudgetWasShort, Name: "Nest egg", Amount: usd(10000), Day: day(1, 31)}},
		"How are my budgets for November 2026?":           {{Kind: SayNoFigures, Day: day(11, 1)}},
		"How are my budgets for January 2040?":            {{Kind: SayNoFigures, Day: time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC)}},
		"How were my budgets in July 2025?":               {{Kind: SayNoFigures, Day: time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)}},
	})
	save("rest", day(3, 11), 6000)
	h.answers(t, map[string][]Fact{"How is the nest egg budget?": {{Kind: SayBudgetMet, Name: "Nest egg", Amount: usd(10000)}}})
}

// A month is measured with the limit it had, and not with the one of today. Before a budget began it had
// no limit, and is not over by everything that was spent.
func TestBudgetsWithTheLimitOfTheirMonth(t *testing.T) {
	h := household(t)
	budget := func(id, name, category string, amount int64) domain.Budget {
		return domain.Budget{ID: id, Name: name, CategoryID: category, Period: domain.PeriodMonthly, Limit: usd(amount), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID}
	}
	raised := budget("b-food", "Food", "food", 40000)
	raised.LimitHistory = map[string]int64{"2026-01-01": 15000, "2026-02-01": 30000, "2026-03-01": 40000}
	begun, later := budget("b-rent", "Home", "rent", 90000), budget("b-fun", "Treats", "fun", 5000)
	begun.EffectiveFrom, begun.LimitHistory = day(3, 1), map[string]int64{"2026-03-01": 90000}
	later.EffectiveFrom, later.LimitHistory = day(4, 1), map[string]int64{"2026-04-01": 5000}
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, raised, begun, later)
	h.answers(t, map[string][]Fact{
		"How were my budgets in January?":     {{Kind: SayBudgetWasOver, Name: "Food", Amount: usd(5000), Day: day(1, 31)}},
		"How were my budgets in February?":    {{Kind: SayBudgetWas, Name: "Food", Amount: usd(10000), Day: day(2, 28)}},
		"How was the home budget last month?": {{Kind: SayNoFigures, Day: day(2, 1)}},
		"How are my budgets?":                 {{Kind: SayBudgetOver, Name: "Home", Amount: usd(10000), Until: day(3, 31)}, {Kind: SayBudget, Name: "Food", Amount: usd(0), Until: day(3, 31)}},
		"How is the treats budget?":           {{Kind: CannotSay}},
	})
}

// A late bill is not the next one: it is said first and by itself, and what is due leaves it out.
func TestLateBillsAreNotTheNextOnes(t *testing.T) {
	bill := func(id, name string, amount money.Money, month time.Month, due int) domain.Recurring {
		return domain.Recurring{ID: id, Label: name, Amount: amount, Cadence: domain.CadenceMonthly, NextDue: day(month, due), AccountID: "chk"}
	}
	water, gym := bill("water", "Water", usd(-4000), 3, 12), bill("gym", "Gym", usd(-5000), 3, 3)
	next := []Fact{{Kind: SayBills, Count: 1, Amount: usd(8000), Until: day(3, 31)}, {Kind: SayBill, Name: "Power", Amount: usd(8000), Day: day(3, 25)}}
	oneLate := Fact{Kind: SayLate, Name: "Gym", Count: 1, Amount: usd(5000), Day: day(3, 3)}
	twoLate := Fact{Kind: SayLate, Name: "Gym", Count: 2, Amount: usd(9000), Day: day(3, 3)}
	latePounds := oneLate
	latePounds.Amount = money.New(5000, "GBP")
	missing := Fact{Kind: SayMissing, Currencies: []string{"GBP"}}
	for name, c := range map[string]struct {
		seed         []domain.Recurring
		month, today []Fact
	}{
		"none": {nil, next, []Fact{{Kind: SayNoBills, Until: day(3, 18)}}},
		"one":  {[]domain.Recurring{gym}, append([]Fact{oneLate}, next...), []Fact{oneLate, {Kind: SayNoBills, Until: day(3, 18)}}},
		"two":  {[]domain.Recurring{water, gym}, append([]Fact{twoLate}, next...), []Fact{twoLate, {Kind: SayNoBills, Until: day(3, 18)}}},
		"one without a rate": {[]domain.Recurring{bill("gym", "Gym", money.New(-5000, "GBP"), 3, 3)}, append([]Fact{latePounds}, next...),
			[]Fact{latePounds, {Kind: SayNoBills, Until: day(3, 18)}}},
		"two, one without a rate": {[]domain.Recurring{gym, bill("trash", "Trash", money.New(-100, "GBP"), 3, 9)},
			append([]Fact{{Kind: SayLate, Name: "Gym", Count: 2, Amount: usd(5000), Day: day(3, 3)}, missing}, next...),
			[]Fact{{Kind: SayLate, Name: "Gym", Count: 2, Amount: usd(5000), Day: day(3, 3)}, missing, {Kind: SayNoBills, Until: day(3, 18)}}},
		"two without a rate": {[]domain.Recurring{bill("gym", "Gym", money.New(-5000, "GBP"), 3, 3), bill("trash", "Trash", money.New(-100, "GBP"), 3, 9)},
			append([]Fact{{Kind: SayUnknown, Currencies: []string{"GBP"}}}, next...), nil},
	} {
		t.Run(name, func(t *testing.T) {
			h := household(t)
			kerneltest.Seed(t, h.Fixture, kernel.Recurring, c.seed...)
			questions := map[string][]Fact{"which bills are due": c.month, "Which bills are late?": c.month, "which payments are overdue": c.month, "¿Qué pagos están atrasados?": c.month}
			if c.today != nil {
				questions["what bills are due today"] = c.today
			}
			h.answers(t, questions)
		})
	}
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, water, gym)
	h.put(t, "c", "q", "which bills are due")
	got := must(h.Explain(t.Context(), "q-a"))(t).Figures
	if len(got) != 2 || got[0].Says.Kind != FigureBills || got[0].Says.Count != 1 || got[0].Total.Amount != usd(8000) ||
		got[1].Says.Kind != FigureLate || got[1].Says.Count != 2 || got[1].Total.Amount != usd(9000) {
		t.Errorf("%+v", got)
	}
	// The sentence names a bill, so that it stays here when only totals may go.
	h.put(t, "c", "q2", unknownQuestion)
	h.send(t, "q2-a", Totals)
	if text := sentText(h.service.asked[0]); strings.Contains(text, "Gym") || strings.Contains(text, string(SayLate)) {
		t.Errorf("a late bill was sent with the totals: %s", text)
	}
}

// A budget that only keeps track has no limit, so that nothing is left of it and it is never over.
func TestABudgetThatOnlyKeepsTrack(t *testing.T) {
	h := household(t)
	h.Broken("a budget that only keeps track has no limit", integrity.CheckBudgetLimit)
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, domain.Budget{ID: "b-rent", Name: "Home", CategoryID: "rent", Period: domain.PeriodMonthly, Limit: usd(0), TrackingOnly: true, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID})
	h.answers(t, map[string][]Fact{"how is the home budget": {{Kind: SaySpent, Name: "Home", Amount: usd(100000), Day: day(3, 1), Until: day(3, 18)}}})
}

func TestAGoalWithoutATarget(t *testing.T) {
	h := household(t)
	h.Broken("a goal without a target", integrity.CheckGoalArithmetic)
	kerneltest.Seed(t, h.Fixture, kernel.Goals, domain.Goal{ID: "g-open", Name: "Rainy day", TargetAmount: usd(0), CurrentAmount: usd(2500), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})
	h.answers(t, map[string][]Fact{"how is the rainy day goal": {{Kind: SayGoalOpen, Name: "Rainy day", Amount: usd(2500)}}})
}

// The most can be spent on what has no category.
func TestTheMostWithoutACategory(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("cash", day(3, 17), "Cash", "", -150000))
	h.answers(t, map[string][]Fact{
		"what did we spend the most on":              {{Kind: SayMost, Amount: usd(150000), Day: day(3, 1), Until: day(3, 18)}, {Kind: SayOutOf, Amount: usd(290000), Day: day(3, 1), Until: day(3, 18)}},
		"what did we spend the most on next month":   {{Kind: CannotSay}},
		"what did we spend the most on for the pets": {{Kind: CannotSay}},
	})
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
	for text, want := range map[string]FactKind{"what can we spend": CannotSay, "how much cash do we have": CannotSay, "can we afford $5": CannotSay,
		"how are the budgets": SayNoBudgets, "how are my budgets for November 2026?": SayNoBudgets, "how are the goals": SayNoGoals, "how close am I to the trip goal": SayNoGoals} {
		if got, _ := h.put(t, "c-"+text, "q-"+text, text); len(got.Says) != 1 || got.Says[0].Kind != want {
			t.Errorf("%q: %+v", text, got.Says)
		}
	}
}

// Rent, loans, utilities, paused and cancelled items are not subscriptions, and the monthly total is
// rounded once at the end rather than per item (#573).
func TestSubscriptionsAnswer(t *testing.T) {
	item := func(id, label string, amount money.Money, cadence domain.RecurringCadence) domain.Recurring {
		return domain.Recurring{ID: id, Label: label, Amount: amount, Cadence: cadence, NextDue: day(4, 9), AccountID: "chk"}
	}
	t.Run("rounded once at the end", func(t *testing.T) {
		h := household(t)
		kerneltest.Seed(t, h.Fixture, kernel.Recurring,
			item("a", "Cloud Storage", usd(-1000), domain.CadenceYearly),
			item("b", "Music Plus", usd(-1000), domain.CadenceYearly),
			item("c", "News Pass", usd(-1000), domain.CadenceYearly),
		)
		h.answers(t, map[string][]Fact{
			"How many subscriptions do I have?": {{Kind: SaySubscriptions, Count: 3, Amount: usd(250)}},
		})
	})
	t.Run("excludes rent, loans, utilities, paused and cancelled", func(t *testing.T) {
		h := household(t)
		kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "subs", Name: "Subscriptions", Kind: domain.KindExpense})
		netflix := item("netflix", "Netflix", usd(-1549), domain.CadenceMonthly)
		netflix.CategoryID = "subs"
		paused := item("paused", "Spotify", usd(-1099), domain.CadenceMonthly)
		paused.CategoryID, paused.Paused = "subs", true
		hulu := item("hulu", "Hulu", usd(-1799), domain.CadenceMonthly)
		hulu.CategoryID = "subs"
		kerneltest.Seed(t, h.Fixture, kernel.Recurring,
			netflix,
			item("rent", "Rent", usd(-185000), domain.CadenceMonthly),
			item("car-loan", "Car loan", usd(-39000), domain.CadenceMonthly),
			paused,
			hulu,
		)
		kerneltest.Seed(t, h.Fixture, kernel.Cancellations, domain.SubscriptionCancellation{ID: "can-hulu", SubName: "Hulu", CancelledOn: day(2, 1)})
		h.answers(t, map[string][]Fact{
			"How many subscriptions do I have?": {{Kind: SaySubscriptions, Count: 1, Amount: usd(1549)}},
		})
	})
	t.Run("missing exchange rate is named", func(t *testing.T) {
		h := household(t)
		kerneltest.Seed(t, h.Fixture, kernel.Recurring,
			item("a", "Cloud Storage", usd(-1000), domain.CadenceYearly),
			item("b", "Music Plus", usd(-1000), domain.CadenceYearly),
			item("c", "News Pass", usd(-1000), domain.CadenceYearly),
			item("jp", "Tokyo Cloud", money.New(-1200, "JPY"), domain.CadenceMonthly),
		)
		h.answers(t, map[string][]Fact{
			"what are my subscriptions": {{Kind: SaySubscriptions, Count: 4, Amount: usd(250)}, {Kind: SayMissing, Currencies: []string{"JPY"}}},
		})
	})
}

// A household whose every account is overdrawn asks about its cash. It has none, and that is an answer.
func TestCashWhenEveryAccountIsOverdrawn(t *testing.T) {
	h := household(t)
	for _, a := range kerneltest.All(t, h.Fixture, kernel.Accounts) {
		if a.Class == domain.ClassAsset {
			a.OpeningBalance = usd(-1_000_000_00)
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, a)
		}
	}
	got, _ := h.put(t, "c-none", "q-none", "how much cash do we have")
	if len(got.Says) == 0 || got.Says[0].Kind != SayCash || !got.Says[0].Amount.IsZero() {
		t.Fatalf("got %+v, want no cash", got.Says)
	}
	figures := must(h.Explain(t.Context(), "q-none-a"))(t).Figures
	if len(figures) != 2 || figures[1].Says.Kind != FigureOverdrawn || figures[1].Says.Count == 0 || !figures[1].Total.Amount.IsPositive() {
		t.Errorf("the overdrawn accounts are not named: %+v", figures)
	}
}

// A recurring bill settled by an outgoing loan transfer reduces what is left of its budget in the
// assistant's answers and sheet, matching the Budgets page.
func TestBudgetsDeductPaidByTransferLikeThePage(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Categories,
		domain.Category{ID: "transport", Name: "Transportation", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts,
		domain.Account{ID: "car-loan", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: domain.GroupOwnerID},
	)
	kerneltest.Seed(t, h.Fixture, kernel.Budgets,
		domain.Budget{ID: "b-transport", Name: "Transportation", CategoryID: "transport", Period: domain.PeriodMonthly, Limit: usd(130000), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID},
	)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring,
		domain.Recurring{ID: "rec-car", Label: "Car payment", Amount: usd(-110000), Cadence: domain.CadenceMonthly, NextDue: day(3, 15), AccountID: "chk", CategoryID: "transport", Autopost: true},
	)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tx-car-out", AccountID: "chk", TransferAccountID: "car-loan", Date: day(3, 15), Desc: "Car payment", Amount: usd(-110000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-car-in", AccountID: "car-loan", TransferAccountID: "chk", Date: day(3, 15), Desc: "Car payment", Amount: usd(110000), Source: domain.TxnSourceRecurring},
	)
	h.answers(t, map[string][]Fact{
		"how is the transportation budget": {{Kind: SayBudget, Name: "Transportation", Amount: usd(20000), Until: day(3, 31)}},
	})
	// When transfer-paid bills plus expenses exceed the limit, the assistant reports it over.
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tx-gas", AccountID: "chk", CategoryID: "transport", Date: day(3, 16), Desc: "Fuel", Amount: usd(-30000)},
	)
	h.answers(t, map[string][]Fact{
		"how is the transportation budget": {{Kind: SayBudgetOver, Name: "Transportation", Amount: usd(10000), Until: day(3, 31)}},
	})
	// What the assistant works with says so too: the budget is over, all that is gone is spent, and spent
	// and left add up to the limit.
	at, err := kernel.Query(t.Context(), h.Fixture.Kernel, func(r kernel.Reader) (budgeting.Status, error) {
		b, err := readBooks(r, h.Fixture.Now())
		if err != nil {
			return budgeting.Status{}, err
		}
		now, err := b.budgetsNow()
		if err != nil {
			return budgeting.Status{}, err
		}
		return now.statuses[slices.IndexFunc(now.statuses, func(s budgeting.Status) bool { return s.Budget.ID == "b-transport" })], nil
	})
	if err != nil || at.State != budgeting.StateOver || at.Percent != 107 || at.Spent != usd(140000) || at.Remaining != usd(-10000) {
		t.Errorf("the budget is %s at %d%%, %v spent and %v left, %v", at.State, at.Percent, at.Spent, at.Remaining, err)
	}
}
