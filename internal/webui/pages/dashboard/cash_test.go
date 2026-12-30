// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"context"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	node "github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
)

func TestHowItAddsUp(t *testing.T) {
	s := household(t).open(t, "/")
	for _, line := range []string{"How this adds up", "In your accounts", "$2,562.00", "1 bill still to come", "−$96.00", "Still to set aside this month", "−$100.00", "Left to spend", "$2,366.00"} {
		s.WaitFor(line, has(s, line))
	}
}

// R7-14-1: an overdrawn account appears as its own line ("Overdrawn accounts") in "How this adds up"
// and is taken off "You can spend", so chart and headline agree.
func TestOverdrawnAccountInSumAndAnswer(t *testing.T) {
	h := household(t)
	over := checking(-50000)
	over.ID, over.Name = "over", "Old checking"
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, over)
	s := h.open(t, "/")
	for _, line := range []string{"You can spend $1,866 until Mar 31.", "In your accounts", "$2,562.00", "Overdrawn accounts", "−$500.00", "$1,866.00", "Cash after bills: $1,966 left until Mar 31."} {
		s.WaitFor(line, has(s, line))
	}
	// When an overdraft makes the household short, the headline names the overdraft so the figures add up.
	over.OpeningBalance = usd(-300000)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, over)
	s = h.open(t, "/")
	s.WaitFor("short with overdraft", has(s, "You are $534 short until Mar 31. Overdrawn accounts are $3,000, bills come to $96 and you have $2,562."))
}

// Money that is set aside for goals, and what was shared out and is not transferred yet, have rows of
// their own, so that the sum adds up (#584).
func TestWhatIsSetAsideInTheSum(t *testing.T) {
	h := household(t)
	car := trip(90000)
	car.ID, car.Name, car.TargetDate = "car", "Car", time.Time{}
	car.Allocations = []domain.GoalAllocation{{AccountID: "checking", Amount: usd(50000)}}
	kerneltest.Seed(t, h.Fixture, kernel.Goals, car)
	boat := trip(90000)
	boat.ID, boat.Name, boat.TargetDate, boat.AccountID, boat.CurrentAmount = "boat", "Boat", time.Time{}, "checking", usd(30000)
	kerneltest.Seed(t, h.Fixture, kernel.Goals, boat)
	fund := checking(0)
	fund.ID, fund.Type = "fund", domain.TypeInvestment
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, fund)
	kerneltest.Seed(t, h.Fixture, kernel.Earmarks, domain.Earmark{ID: "later", FromID: "checking", DestinationID: "fund", DestinationKind: domain.EarmarkKindAccount, Amount: usd(4000), Currency: "USD"})
	s := h.open(t, "/")
	for _, line := range []string{"You can spend $1,826 until Mar 31.", "Set aside for goals", "−$500.00", "−$100.00", "Still to transfer", "−$40.00", "$1,826.00",
		"$300 for goals has no account yet, so it isn't taken off. Choose its account on Goals.",
		"The amount at the top also takes off $640 for goals and planned transfers."} {
		s.WaitFor(line, has(s, line))
	}
	leads(t, s, "Choose its account on Goals", "/goals?group=account")
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, bill(210000))
	s = h.open(t, "/")
	s.WaitFor("the bills need it", has(s, "Your bills until Mar 31 need $38 of the money you set aside for goals."))
}

// Growth is an estimate, so the sum says when goals count on it, and what they would ask for without.
func TestGoalsThatCountOnGrowth(t *testing.T) {
	h := household(t)
	s := h.open(t, "/")
	s.WaitFor("the sum", has(s, "How this adds up"))
	if strings.Contains(s.Text(), "counts on growth") {
		t.Errorf("nothing grows, and the page speaks of it:\n%s", s.Text())
	}
	house := trip(8000000)
	house.ID, house.CurrentAmount, house.TargetDate, house.ExpectedReturnBips = "house", usd(750000), on(3, 1).AddDate(3, 0, 0), 500
	kerneltest.Seed(t, h.Fixture, kernel.Goals, house)
	answer, err := h.api.Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	flat := answer.Spendable.GoalsFlat
	if flat == nil {
		t.Fatal("the kernel names no amount without growth")
	}
	s = h.open(t, "/")
	s.WaitFor("the estimate", has(s, "Some of it counts on growth. Without growth it would be "+design.FullAmount(*flat)+"."))
}

// Whatever the kernel takes off is on the page, also what it learns to take off later. Otherwise the
// sum would not add up.
func TestEveryPartOfTheSumIsShown(t *testing.T) {
	h := household(t)
	rent, car, fund := bill(20050), trip(90000), checking(0)
	rent.ID, rent.Label, rent.NextDue = "rent", "Rent", on(3, 10)
	car.ID, car.Name, car.TargetDate, car.AccountID, car.CurrentAmount = "car", "Car", time.Time{}, "checking", usd(30000)
	car.Allocations = []domain.GoalAllocation{{AccountID: "checking", Amount: usd(50000)}}
	fund.ID, fund.Type = "fund", domain.TypeInvestment
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	kerneltest.Seed(t, h.Fixture, kernel.Goals, car)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, fund)
	kerneltest.Seed(t, h.Fixture, kernel.Earmarks, domain.Earmark{ID: "later", FromID: "checking", DestinationID: "fund", DestinationKind: domain.EarmarkKindAccount, Amount: usd(4000), Currency: "USD"})
	if _, err := recurring.New(h.Kernel).SetKeep(t.Context(), usd(15000)); err != nil {
		t.Fatal(err)
	}
	answer, err := h.api.Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	s := h.open(t, "/")
	s.WaitFor("the sum", has(s, "How this adds up"))
	parts, shown := reflect.ValueOf(answer.Spendable), 0
	for i := range parts.NumField() {
		var amount money.Money
		switch part := parts.Field(i).Interface().(type) {
		case kernel.Total:
			amount = part.Amount
		case money.Money:
			amount = part
		}
		if amount.IsZero() {
			continue
		}
		if parts.Type().Field(i).Name == "BillsTotal" && answer.Spendable.State != dashboard.Short {
			// BillsTotal combines Late and Bills for the Short verdict sentence;
			// when not short, Late and Bills are shown on their own lines.
			continue
		}
		shown++
		if text := s.Text(); !strings.Contains(text, design.FullAmount(amount)) && !strings.Contains(text, design.AmountText(amount)) {
			t.Errorf("%s of %s is not on the page:\n%s", parts.Type().Field(i).Name, design.FullAmount(amount), text)
		}
	}
	if shown < 9 {
		t.Errorf("the household has only %d of the parts", shown)
	}
	s.WaitFor("what is kept back", has(s, "Kept back, as you asked"))
}

// The picture says in words what it shows, reads out its lowest day at rest, and names each payment
// in its numbers.
func TestTheCashDayByDay(t *testing.T) {
	h := household(t)
	var at *router.Context
	s := h.Open(t, "/", "/", func(ctx context.Context, rc *router.Context) node.Node {
		at = rc
		return page.Page(h.api)(ctx, rc)
	}, page.Copy)
	s.WaitFor("the end", has(s, "Cash after bills: $2,466 left until Mar 31."))
	s.WaitFor("the lowest day", has(s, "Lowest: $2,466"))
	s.WaitFor("the bill of that day", has(s, "Electricity −$96.00"))
	s.WaitFor("what is not in it", has(s, "This line takes off bills only. The amount at the top also takes off $100 for goals and planned transfers."))
	line := s.QueryAll(`[role="slider"]`)[0]
	line.KeyDown("Home")
	s.WaitFor("the first of the month", has(s, "Sun, Mar 1$3,000.00"))
	line.KeyDown("Escape")
	s.WaitFor("the lowest day again", has(s, "Thu, Mar 19$2,466.00"))
	s.Press("button", "Open this day")
	s.WaitFor("the calendar", func() bool {
		now := at.Location(rx.Untracked())
		return now.Path == "/recurring" && now.RawQuery == "view=calendar&day=2026-03-19"
	})

	rent := bill(300000)
	rent.ID, rent.Label, rent.NextDue = "rent", "Rent", on(3, 24)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	s = h.open(t, "/")
	s.WaitFor("the day it runs out", has(s, "Cash after bills: runs out Tuesday."))

	if _, err := recurring.New(h.Kernel).SetKeep(t.Context(), usd(240000)); err != nil {
		t.Fatal(err)
	}
	rent.Amount = usd(-10000)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	s = h.open(t, "/")
	s.WaitFor("what is missing", has(s, "Your bills and goals are covered until Mar 31, but $134 is missing from what you want to keep."))
	s.WaitFor("too little to keep", has(s, "Cash after bills: less than the $2,400 you want to keep, from Tuesday on."))
	s.WaitFor("the amount on the picture", has(s, "Keep $2,400"))

	s = empty(t).open(t, "/")
	s.WaitFor("the welcome", has(s, "See what you can spend"))
	if strings.Contains(s.Text(), "How this adds up") {
		t.Error("a sum without accounts")
	}
}

func TestCashAfterBillsWithoutBills(t *testing.T) {
	h := empty(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, checking(100000))
	s := h.open(t, "/")
	s.WaitFor("no bills", has(s, "Cash after bills: no bills due until Mar 31."))
}

func TestCardBalanceQualifier(t *testing.T) {
	h := household(t)
	s := h.open(t, "/")
	s.WaitFor("the answer", has(s, "You can spend $2,366 until Mar 31."))
	if text := s.Text(); strings.Contains(text, "Card balances are separate.") || strings.Contains(text, "Not taken off:") {
		t.Errorf("unexpected card qualifier without a card balance:\n%s", text)
	}

	kerneltest.Seed(t, h.Fixture, kernel.Accounts, domain.Account{
		ID: "card", Name: "Sample card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: usd(-50000),
	})
	s = h.open(t, "/")
	s.WaitFor("card qualifier", has(s, "Card balances are separate.", "Not taken off: $500 owed on cards.", "Cash after bills: $2,466 left until Mar 31."))
	text := s.Text()
	if strings.Count(text, "Card balances are separate.") != 1 {
		t.Errorf("expected card qualifier once, got:\n%s", text)
	}
	if strings.Count(text, "Not taken off:") != 1 {
		t.Errorf("expected sum card note once, got:\n%s", text)
	}
	if !(strings.Index(text, "Card balances are separate.") < strings.Index(text, "Cash after bills:")) {
		t.Errorf("expected card qualifier in spendable cash headline before chart:\n%s", text)
	}
	if links := s.QueryAll(`a[href="/debt?view=credit"]`); len(links) != 1 {
		t.Errorf("expected 1 credit card debt link, got %d", len(links))
	}

	// Without a spendable account, the card qualifier is omitted.
	cardOnly := empty(t)
	kerneltest.Seed(t, cardOnly.Fixture, kernel.Accounts, domain.Account{
		ID: "card", Name: "Sample card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: usd(-50000),
	})
	s = cardOnly.open(t, "/")
	s.WaitFor("unknown answer", has(s, "Add a checking, savings or cash account to see what you can spend."))
	if strings.Contains(s.Text(), "Card balances are separate.") {
		t.Errorf("unexpected card qualifier when spendable state is unknown:\n%s", s.Text())
	}
}

// A late bill has a line of its own, and is part of the bills that are more than there is.
func TestALowerDayThatIsOver(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "sofa", AccountID: "checking", Date: on(3, 5), Payee: "Sofas", Amount: usd(-280000)},
		domain.Transaction{ID: "back", AccountID: "checking", Date: on(3, 9), Payee: "Sofas", Amount: usd(280000)})
	s := h.open(t, "/")
	s.WaitFor("the lowest day to come", has(s, "Lowest ahead: $2,466"))
}

func TestLateBillsInTheSum(t *testing.T) {
	h := household(t)
	rent := bill(120050)
	rent.ID, rent.Label, rent.NextDue = "rent", "Rent", on(3, 10)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	s := h.open(t, "/")
	for _, line := range []string{"1 late bill", "−$1,200.50", "1 bill still to come", "−$96.00", "$1,165.50"} {
		s.WaitFor(line, has(s, line))
	}
	s.QueryAll(`[role="slider"]`)[0].KeyDown("ArrowLeft")
	s.WaitFor("the late bill, taken off today", has(s, "Rent (late) −$1,200.50"))
	rent.Amount = usd(-300000)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	s = h.open(t, "/")
	s.WaitFor("the bills in all", has(s, "You are $534 short until Mar 31. Bills come to $3,096 and you have $2,562."))
}

func TestLatePayments(t *testing.T) {
	h := household(t)
	rent, water := bill(120050), bill(4000)
	rent.ID, rent.Label, rent.NextDue = "rent", "Rent", on(3, 10)
	water.ID, water.Label, water.NextDue = "water", "Water", on(3, 12)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, water)
	s := h.open(t, "/")
	if _, err := h.api.SetHidden(t.Context(), []string{dashboard.TileBills}, false); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("a single one", has(s, "Water of $40 was due Mar 12."))

	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	s = h.open(t, "/")
	for _, text := range []string{"2 payments are late", "$1,200.50", "was due Mar 10", "$40.00", "was due Mar 12",
		"After the late ones: 1 bill, $96, until Mar 31.", "Groceries is $38 over, with 13 days left."} {
		s.WaitFor(text, has(s, text))
	}
	if strings.Contains(s.Text(), "Water of $40") {
		t.Error("a late payment is on the page twice")
	}
	if links := s.QueryAll(`a[href="/recurring?pay=recurring%3Arent&due=2026-03-10"]`); len(links) != 1 {
		t.Errorf("%d links record the rent", len(links))
	}

	for _, id := range []string{"gas", "phone", "school"} {
		more := bill(1000)
		more.ID, more.Label, more.NextDue = id, id, on(3, 14)
		kerneltest.Seed(t, h.Fixture, kernel.Recurring, more)
	}
	s = h.open(t, "/")
	s.WaitFor("how many there are", has(s, "5 payments are late"))
	s.WaitFor("what they come to", has(s, "$1,270.50"))
	s.Press("button", "Show 2 more late payments")
	s.WaitFor("all of them", has(s, "school"))
}

func TestSumDeepLinks(t *testing.T) {
	h := household(t)
	rent := bill(120050)
	rent.ID, rent.Label, rent.NextDue = "rent", "Rent", on(3, 10)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, domain.Account{
		ID: "card", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: usd(-50000),
	})
	kerneltest.Seed(t, h.Fixture, kernel.Goals, domain.Goal{
		ID: "trip", Name: "Trip", TargetAmount: usd(120000),
		TargetDate: on(6, 1), AccountID: "checking",
	})
	s := h.open(t, "/")
	s.WaitFor("sum", has(s, "How this adds up"))
	leads(t, s, "1 late bill", "/recurring?pay=recurring%3Arent&due=2026-03-10")
	leads(t, s, "Still to set aside this month", "/goals?open=aside")
	if links := s.QueryAll(`a[href="/debt?view=credit"]`); len(links) != 1 {
		t.Errorf("expected 1 credit card debt link, got %d", len(links))
	}

	h.Identity.Become(domain.RoleViewer)
	s = h.open(t, "/")
	s.WaitFor("sum", has(s, "How this adds up"))
	leads(t, s, "Still to set aside this month", "/goals")
}

// The needs can be told to leave bills out. The link of the sum still has to name the day that is paid, or
// going back after paying offers the payment of the next month.
func TestLateBillLinkNamesItsDayWithoutBillNeeds(t *testing.T) {
	h := household(t)
	rent := bill(120050)
	rent.ID, rent.Label, rent.NextDue = "rent", "Rent", on(3, 10)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	options := dashboard.NeedOptions{Budgets: true, Balances: true, Tasks: true, Unfinished: true, BillDays: 7}
	if _, err := h.api.Configure(t.Context(), dashboard.TileAttention, options.Settings()); err != nil {
		t.Fatal(err)
	}
	s := h.open(t, "/")
	s.WaitFor("sum", has(s, "How this adds up"))
	leads(t, s, "1 late bill", "/recurring?pay=recurring%3Arent&due=2026-03-10")
}

// A part of the spending opens all of it: the categories below it, and what has no category.
func TestAPartOfTheSpendingOpensItsTransactions(t *testing.T) {
	h := household(t)
	if _, err := h.api.SetHidden(t.Context(), []string{dashboard.TileBreakdown}, false); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "bread", Name: "Bread", ParentID: "food", Kind: domain.KindExpense})
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, domain.Transaction{ID: "cash", AccountID: "checking", Date: on(3, 10), Payee: "Market", Amount: usd(-2000)})
	for part, want := range map[string][]string{"Groceries": {"bread,food"}, "Without a category": {"none"}} {
		var at *router.Context
		s := h.Open(t, "/", "/", func(ctx context.Context, rc *router.Context) node.Node {
			at = rc
			return page.Page(h.api)(ctx, rc)
		}, page.Copy)
		s.WaitFor("the parts", has(s, part))
		for _, button := range s.QueryAll("button") {
			if strings.HasPrefix(strings.TrimSpace(button.Text()), part) {
				s.User.Click(button)
				break
			}
		}
		s.WaitFor("the transactions", func() bool { return at.Location(rx.Untracked()).Path == "/transactions" })
		words, err := url.ParseQuery(at.Location(rx.Untracked()).RawQuery)
		if err != nil || !slices.Equal(words["category"], want) {
			t.Errorf("%s opens the categories %q, want %q", part, words["category"], want)
		}
	}
}
