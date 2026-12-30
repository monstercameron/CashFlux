// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
)

var (
	exampleToday   = exampleDay(2026, 12, 22)
	exampleLimit   = usd(500)
	exampleService = assistant.Service{State: assistant.Ready, Name: "OpenAI", Limit: &exampleLimit}
)

const exampleReply = "Food rose in October and has stayed there. Two things stand out:\n\n" +
	"1. **Eating out** makes up a third of it, most of it on weekends.\n2. **Groceries** come in many small trips, which tend to cost more.\n\n" +
	"One planned trip a week and one evening less out would save about $90 a month."

// exampleAnswer answers a few questions; the others need the service.
func exampleAnswer(q assistant.Question) []assistant.Fact {
	kind := assistant.FactKind("")
	if q.Means != nil {
		kind = q.Means.Kind
	}
	switch text := strings.ToLower(q.Text); {
	case kind == assistant.StartAfford || strings.Contains(text, "afford"):
		return []assistant.Fact{{Kind: assistant.SayAfford, Amount: usd(90000), Than: usd(121450), Day: exampleDay(2027, 5, 1)}, {Kind: assistant.SayMissing, Currencies: []string{"CHF"}}}
	case kind == assistant.StartBills || strings.Contains(text, "bill"):
		return []assistant.Fact{{Kind: assistant.SayBills, Count: 3, Amount: usd(21840), Until: exampleDay(2026, 12, 31)}, {Kind: assistant.SayBill, Name: "Pacific Gas and Electric", Amount: usd(14210), Day: exampleDay(2026, 12, 24)}}
	case kind == assistant.StartSpendable || strings.Contains(text, "spend?"):
		return []assistant.Fact{{Kind: assistant.SaySpendable, Amount: usd(64250), Until: exampleDay(2026, 12, 31)}}
	}
	return []assistant.Fact{{Kind: assistant.CannotSay}}
}

func exampleItems(subject assistant.Subject, share assistant.Share) (sends, stays []assistant.Item, atMost assistant.Cost) {
	if subject == assistant.ForMessage {
		sends = []assistant.Item{{Kind: assistant.ItemQuestion}, {Kind: assistant.ItemTalk, Count: 2}}
	}
	sends = append(sends, assistant.Item{Kind: assistant.ItemTotals, Count: 6}, assistant.Item{Kind: assistant.ItemCategories, Count: 14}, assistant.Item{Kind: assistant.ItemBudgets, Count: 5})
	single := []assistant.Item{{Kind: assistant.ItemPayments, Count: 200}, {Kind: assistant.ItemBills, Count: 11}, {Kind: assistant.ItemAccounts, Count: 6}}
	private := assistant.Item{Kind: assistant.ItemPrivate}
	if share == assistant.Detail {
		return append(sends, single...), []assistant.Item{private}, assistant.Cost{Amount: usd(7), Known: true}
	}
	return sends, append(single, private), assistant.Cost{Amount: usd(2), Known: true}
}

func exampleTalks() []*assistant.Conversation {
	person := func(id, text string, at time.Time) assistant.Message {
		return assistant.Message{ID: id, By: assistant.ByPerson, Text: text, State: assistant.Done, At: at}
	}
	talk := func(id, title string, share assistant.Share, messages ...assistant.Message) *assistant.Conversation {
		return &assistant.Conversation{ID: id, Title: title, Today: exampleToday, Share: share, Service: exampleService, Messages: messages, CanEdit: true, Stamp: "1"}
	}
	day := exampleDay(2026, 12, 15)
	out := []*assistant.Conversation{
		talk("food", "How to save on food", assistant.Totals,
			person("food-1", "What did we spend on food in November?", exampleToday),
			assistant.Message{ID: "food-2", By: assistant.ByDevice, State: assistant.Done, At: exampleToday, Says: []assistant.Fact{
				{Kind: assistant.SaySpent, Name: "Food", Amount: usd(63820), Day: exampleDay(2026, 11, 1), Until: exampleDay(2026, 11, 30)},
				{Kind: assistant.SayMore, Amount: usd(8150), Day: exampleDay(2026, 10, 1), Until: exampleDay(2026, 10, 30)},
			}},
			person("food-3", "How could we spend less?", exampleToday),
			assistant.Message{ID: "food-4", By: assistant.ByService, Text: exampleReply, State: assistant.Done, Share: assistant.Totals, Needs: assistant.Detail, At: exampleToday}),
		talk("tidy", "Tidy up the payments without a category", assistant.Detail,
			person("tidy-1", "Which category belongs to the payments that have none?", day),
			assistant.Message{ID: "tidy-2", By: assistant.ByService, Text: "Four payments have a clear match. I have put them on a list for you to check.", State: assistant.Done, Share: assistant.Detail, At: day,
				Proposal: &assistant.ProposalLine{ID: "plan", State: assistant.Open, Count: 4}}),
		talk("car", "Car or train?", assistant.Nothing,
			person("car-1", "Would we be better off with the train than with the car?", exampleDay(2026, 12, 14)),
			assistant.Message{ID: "car-2", By: assistant.ByDevice, Says: []assistant.Fact{{Kind: assistant.CannotSay}}, State: assistant.Done, Needs: assistant.Totals, At: exampleDay(2026, 12, 14)}),
		talk("year", "What stood out this year, and what should we do differently in the next one?", assistant.Totals,
			person("year-1", "What stood out this year, and what should we do differently in the next one?", exampleDay(2026, 12, 2)),
			assistant.Message{ID: "year-2", By: assistant.ByService, Text: "The largest change was", State: assistant.Stopped, Service: "Example AI", Share: assistant.Totals, At: exampleDay(2026, 12, 2)}),
		talk("failed", "Is our insurance too expensive?", assistant.Totals,
			person("failed-1", "Is our insurance too expensive?", exampleDay(2026, 11, 28)),
			assistant.Message{ID: "failed-2", By: assistant.ByService, State: assistant.Failed, Share: assistant.Totals, Problem: &kernel.Problem{Code: assistant.ProblemAnswer}, At: exampleDay(2026, 11, 28)}),
	}
	out[slices.IndexFunc(out, func(c *assistant.Conversation) bool { return c.ID == "year" })].Moved = true // allowed for Example AI
	for i, title := range []string{"Kept answers", "Summer holidays", "The rent went up", "Which card for groceries?", "A new washing machine", "School fees"} {
		at := exampleDay(2026, 11, 20-2*i)
		id := "old-" + strconv.Itoa(i)
		out = append(out, talk(id, title, assistant.Nothing, person(id+"-1", title, at),
			assistant.Message{ID: id + "-2", By: assistant.ByDevice, State: assistant.Done, At: at, Says: []assistant.Fact{{Kind: assistant.SayCash, Amount: usd(1284055)}}}))
	}
	return out
}

func examplePlans() map[string]*assistant.Proposal {
	return map[string]*assistant.Proposal{"plan": {
		ProposalLine: assistant.ProposalLine{ID: "plan", State: assistant.Open, Count: 4}, Today: exampleToday, CanEdit: true, Stamp: "1",
		Changes: []assistant.Change{
			{ID: "aldi", Says: assistant.Fact{Kind: assistant.ChangeCategory, Name: "Aldi", Other: "Groceries", Amount: usd(6420), Day: exampleDay(2026, 12, 19)}},
			{ID: "costco", Says: assistant.Fact{Kind: assistant.ChangeCategory, Name: "Costco Wholesale, Mountain View", Other: "Groceries", Was: "Household", Amount: usd(28640), Day: exampleDay(2026, 12, 14)}},
			{ID: "rule", Says: assistant.Fact{Kind: assistant.ChangeRule, Name: "Aldi", Other: "Groceries"}},
			{ID: "corner", Says: assistant.Fact{Kind: assistant.ChangeCategory, Name: "Corner shop", Other: "Groceries", Was: "Eating out", Amount: usd(810), Day: exampleDay(2026, 12, 9)}, Problem: &kernel.Problem{Code: assistant.ProblemGone}},
		},
	}}
}

func exampleFigures() []assistant.Figure {
	from, to := exampleDay(2026, 11, 1), exampleDay(2026, 11, 30)
	return []assistant.Figure{
		{Says: assistant.Fact{Kind: assistant.FigureSpent, Name: "Groceries"}, Total: kernel.Total{Amount: usd(42110)}, Owner: assistant.OfTransactions, ID: "groceries", From: from, To: to},
		{Says: assistant.Fact{Kind: assistant.FigureSpent, Name: "Eating out"}, Total: kernel.Total{Amount: usd(21710), Missing: []string{"CHF"}}, Owner: assistant.OfTransactions, ID: "eating", From: from, To: to},
		{Says: assistant.Fact{Kind: assistant.FigureBudget, Name: "Food"}, Total: kernel.Total{Amount: usd(1180)}, Owner: assistant.OfBudgets, ID: "food"},
	}
}

func exampleInsights() assistant.Insights {
	day := exampleDay(2026, 12, 12)
	balance := func(id, name string, last time.Time) assistant.Finding {
		return assistant.Finding{ID: id, Says: assistant.Fact{Kind: assistant.FoundOldBalance, Name: name, Day: last}, Fix: assistant.FixConfirm, RecordID: id}
	}
	first := exampleDay(2026, 12, 1)
	shift := func(id, name string, spent int64, compared assistant.Comparison, by, usual int64, purchases int, missing ...string) assistant.Shift {
		return assistant.Shift{ID: id, CategoryID: id, Name: name, Spent: kernel.Total{Amount: usd(spent), Missing: missing}, Compared: compared, Difference: usd(by), Usual: usd(usual), Purchases: purchases, From: first, To: exampleToday}
	}
	return assistant.Insights{
		Today: exampleToday, CanEdit: true, Unchecked: []string{"CHF"},
		Month: assistant.Month{Spent: kernel.Total{Amount: usd(231047), Missing: []string{"CHF"}}, Before: exampleDay(2026, 11, 22), Compared: assistant.More, Difference: usd(14012), Mover: "Eating out", MoverCompared: assistant.More},
		Findings: []assistant.Finding{
			{ID: "netflix", Says: assistant.Fact{Kind: assistant.FoundDuplicate, Name: "Netflix", Amount: usd(1549), Count: 2, Day: day}, Fix: assistant.FixCompare, RecordID: "netflix"},
			{ID: "rent", Says: assistant.Fact{Kind: assistant.FoundUnpaid, Name: "Rent", Amount: usd(184500), Day: first}, Fix: assistant.FixPay, RecordID: "rent"},
			{ID: "power", Says: assistant.Fact{Kind: assistant.FoundDearer, Name: "Pacific Gas and Electric", Amount: usd(14210), Than: usd(11875)}, Fix: assistant.FixBill, RecordID: "power"},
			{ID: "hotel", Says: assistant.Fact{Kind: assistant.FoundLarge, Name: "Hotel Schweizerhof", Amount: money.New(124500, "CHF"), Day: exampleDay(2026, 12, 18)}, Fix: assistant.FixPayment, RecordID: "hotel"},
			{ID: "balances", Says: assistant.Fact{Kind: assistant.FoundOldBalance, Count: 3}, Each: []assistant.Finding{
				balance("isa", "Emergency savings", exampleDay(2026, 9, 2)), balance("cash", "Cash at home", exampleDay(2026, 10, 11)), balance("giro", "Checking in Zurich", exampleDay(2026, 10, 30)),
			}},
		},
		Shifts: []assistant.Shift{
			shift("eating", "Eating out", 41260, assistant.More, 12040, 29220, 2), shift("gifts", "Gifts", 23900, assistant.More, 9700, 14200, 1),
			shift("car", "Car", 6110, assistant.Less, 8425, 14535, 0, "CHF"),
		},
		Habits: []assistant.Fact{{Kind: assistant.HabitWeekend, Amount: usd(3150)}},
	}
}

func exampleRuns() assistant.Automations {
	cost := assistant.Cost{Amount: usd(2), Known: true}
	checks := func(owner assistant.Owner, kinds ...assistant.FactKind) assistant.CheckGroup {
		out := assistant.CheckGroup{Owner: owner, On: len(kinds)}
		for _, kind := range kinds {
			out.Checks = append(out.Checks, assistant.Check{Kind: kind, On: true})
		}
		return out
	}
	return assistant.Automations{
		Today: exampleToday, Service: exampleService, On: 1, Digest: assistant.Weekly, CanEdit: true,
		Senders: []assistant.Helper{
			{ID: "month", Kind: assistant.HelperMonth, Often: assistant.Monthly, Share: assistant.Totals, AtMost: cost,
				Last: &assistant.Run{At: exampleDay(2026, 12, 1).Add(9 * time.Hour), ConversationID: "year", AnswerID: "year-2"}},
			{ID: "week", Kind: assistant.HelperWeek, Often: assistant.Never, AtMost: cost},
			{ID: "bills", Kind: assistant.HelperBills, Often: assistant.Weekly, Share: assistant.Totals, AtMost: cost, Moved: true},
			{ID: "workflow", Kind: assistant.HelperWorkflow, Name: "Ask what to cook from what is left", Often: assistant.Never, AtMost: assistant.Cost{}},
		},
		Checks: []assistant.CheckGroup{
			checks(assistant.OfTransactions, assistant.FoundDuplicate, assistant.FoundLarge, assistant.FoundUnsorted),
			checks(assistant.OfBills, assistant.FoundUnpaid, assistant.FoundDearer, assistant.FoundNew),
			checks(assistant.OfAccounts, assistant.FoundOldBalance, assistant.FoundMoved, assistant.FoundFee, assistant.FoundOverdrawn, assistant.FoundShort, assistant.FoundOverLimit),
		},
		Cost: assistant.Spent{Total: usd(42), Unknown: 2, Uses: []assistant.Use{{Kind: assistant.UseQuestions, Amount: usd(31), Count: 12}, {Kind: assistant.UseHelpers, Amount: usd(11), Count: 5}}},
	}
}
