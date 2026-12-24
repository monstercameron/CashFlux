// SPDX-License-Identifier: MIT

package assistant

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// answers asks each question and compares what the device says.
func (h *home) answers(t *testing.T, all map[string][]Fact) {
	t.Helper()
	for text, want := range all {
		if got := must(h.Answer(t.Context(), text))(t); !sameFacts(got, want) {
			t.Errorf("%q:\n%+v, not\n%+v", text, got, want)
		}
	}
}

func TestTheLargestPayment(t *testing.T) {
	h := household(t)
	h.answers(t, map[string][]Fact{
		"what is my largest purchase":              {{Kind: SayLargest, Name: "Landlord", Amount: usd(100000), Day: day(3, 2)}, {Kind: SayOutOf, Amount: usd(140000), Day: day(3, 1), Until: day(3, 18)}},
		"what was our biggest expense last month?": {{Kind: SayLargest, Name: "Landlord", Amount: usd(100000), Day: day(2, 2)}, {Kind: SayOutOf, Amount: usd(120000), Day: day(2, 1), Until: day(2, 28)}},
		"what was the biggest expense yesterday":   {{Kind: SaySpentNothing, Day: day(3, 17), Until: day(3, 17)}},
		"what is the largest payment next month":   {{Kind: CannotSay}},
		"our largest purchase at the fishmonger":   {{Kind: CannotSay}},
	})
	h.put(t, "c", "q", "what is my largest purchase")
	got := must(h.Explain(t.Context(), "q-a"))(t).Figures
	if len(got) != 2 || got[0].Says.Kind != FigurePayment || got[0].ID != "rent-2603" || got[0].Owner != OfTransactions || !got[0].Says.Day.Equal(day(3, 2)) ||
		got[0].Total.Amount != usd(100000) || got[1].Total.Amount != usd(140000) || !got[1].To.Equal(day(3, 18)) {
		t.Errorf("%+v", got)
	}
}

// A payment that is planned for a later day has not happened: it is neither the largest nor one of the
// latest (#573). Moving money between own accounts is no payment.
func TestTheLatestPayments(t *testing.T) {
	h := household(t)
	move := pay("move", day(3, 17), "To savings", "", -900000)
	saved := pay("saved", day(3, 17), "From everyday", "", 900000)
	move.TransferAccountID, saved.AccountID, saved.TransferAccountID = "sav", "sav", "chk"
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("later", day(3, 19), "Roofer", "fun", -500000), move, saved,
		pay("unnamed", day(3, 16), "", "fun", -700), pay("gift", day(3, 18), "Aunt", "pay", 2500))
	shop, fish := Fact{Kind: SayPaid, Name: "Corner shop", Amount: usd(20000), Day: day(3, 5)}, Fact{Kind: SayPaid, Name: "Fishmonger", Amount: usd(20000), Day: day(3, 14)}
	fun := Fact{Kind: SayPaid, Name: "Fun", Amount: usd(700), Day: day(3, 16)}
	h.answers(t, map[string][]Fact{
		"what are my most recent transactions": {{Kind: SayReceived, Name: "Aunt", Amount: usd(2500), Day: day(3, 18)}, fun, fish},
		"show my recent spending":              {fun, fish, shop},
		"what did I buy recently":              {fun, fish, shop},
		"what is our largest expense":          {{Kind: SayLargest, Name: "Landlord", Amount: usd(100000), Day: day(3, 2)}, {Kind: SayOutOf, Amount: usd(140700), Day: day(3, 1), Until: day(3, 18)}},
		"what did we buy yesterday":            {{Kind: CannotSay}},
		"recent payments to the fishmonger":    {{Kind: CannotSay}},
	})
	// On the same day, entries are ordered deterministically by ID like ledger.Recent, so income
	// with an earlier ID appears before an expense on that day.
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		pay("a-refund", day(3, 18), "Work Bonus", "pay", 1000),
		pay("z-coffee", day(3, 18), "Cafe", "food", -500),
	)
	h.answers(t, map[string][]Fact{
		"what are my most recent transactions": {
			{Kind: SayReceived, Name: "Work Bonus", Amount: usd(1000), Day: day(3, 18)},
			{Kind: SayReceived, Name: "Aunt", Amount: usd(2500), Day: day(3, 18)},
			{Kind: SayPaid, Name: "Cafe", Amount: usd(500), Day: day(3, 18)},
		},
	})
}

func TestPaymentsOfAnEmptyHousehold(t *testing.T) {
	f := kerneltest.New(t)
	h := &home{Fixture: f, API: New(f.Kernel)}
	nothing := []Fact{{Kind: SaySpentNothing, Day: day(3, 1), Until: day(3, 18)}}
	h.answers(t, map[string][]Fact{"what is the largest expense": nothing, "recent transactions": nothing, "recent purchases": nothing, "what did I spend the most on": nothing, "what is my health score": {{Kind: CannotSay}}})
}

// An amount that nobody can compare is named.
func TestTheLargestPaymentWithoutARate(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("uk", "London", domain.TypeChecking, money.New(5000, "GBP")))
	tea := pay("tea", day(3, 17), "Tea house", "fun", 0)
	tea.AccountID, tea.Amount = "uk", money.New(-9900000, "GBP")
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, tea)
	missing := []string{"GBP"}
	h.answers(t, map[string][]Fact{
		"what is the largest expense": {{Kind: SayLargest, Name: "Landlord", Amount: usd(100000), Day: day(3, 2)}, {Kind: SayOutOf, Amount: usd(140000), Day: day(3, 1), Until: day(3, 18)},
			{Kind: SayMissing, Currencies: missing}},
		"what was the largest expense yesterday": {{Kind: SayUnknown, Currencies: missing}},
	})
}

func TestTheHealthScore(t *testing.T) {
	h := household(t)
	for text, c := range map[string]struct {
		says Health
		want []Fact
	}{
		"what is our financial health score?":  {Health{Points: 72, Band: "good"}, []Fact{{Kind: SayHealth, Count: 72, Other: "good"}}},
		"how am I doing financially":           {Health{Ready: day(4, 1)}, []Fact{{Kind: SayNoHealth, Day: day(4, 1)}}},
		"how healthy are our finances":         {Health{Band: "critical", Missing: []string{"GBP"}}, []Fact{{Kind: SayHealth, Other: "critical"}, {Kind: SayMissing, Currencies: []string{"GBP"}}}},
		"what was our health score last month": {Health{Points: 72, Band: "good"}, []Fact{{Kind: CannotSay}}},
	} {
		h.health = c.says
		if got := must(h.Answer(t.Context(), text))(t); !sameFacts(got, c.want) || got[0].Other != c.want[0].Other {
			t.Errorf("%q: %+v, not %+v", text, got, c.want)
		}
	}
}

// Single payments that the device named are only sent on when the person lets the service see them.
func TestNamedPaymentsAreDetails(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q1", "what are my recent transactions")
	h.put(t, "c", "q2", "what is my largest expense")
	for i, share := range []Share{Totals, Detail} {
		id := []string{"q3", "q4"}[i]
		h.put(t, "c", id, unknownQuestion)
		h.send(t, id+"-a", share)
		said := ""
		for _, turn := range h.service.asked[len(h.service.asked)-1].Turns {
			said += turn.Text
		}
		if strings.Contains(said, "Fishmonger") != (share == Detail) || strings.Contains(said, "Landlord") != (share == Detail) {
			t.Errorf("with %s the service was told %s", share, said)
		}
	}
}
