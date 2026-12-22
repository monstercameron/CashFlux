// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
)

func TestAnswers(t *testing.T) {
	for _, c := range []struct {
		name    string
		prepare func(*testing.T, home)
		want    string
	}{
		{"fine", func(*testing.T, home) {}, "You can spend $2,366 until Mar 31."},
		{"spent", func(t *testing.T, h home) { kerneltest.Seed(t, h.Fixture, kernel.Recurring, bill(246200)) },
			"Everything you have is spoken for until Mar 31."},
		{"the goals fall short", func(t *testing.T, h home) { kerneltest.Seed(t, h.Fixture, kernel.Recurring, bill(250000)) },
			"Your bills are covered until Mar 31, but your goals ask for $38 more than you have."},
		{"the bills fall short", func(t *testing.T, h home) { kerneltest.Seed(t, h.Fixture, kernel.Recurring, bill(260050)) },
			"You are $38.50 short until Mar 31. Bills come to $2,600.50 and you have $2,562."},
		{"one old balance", func(t *testing.T, h home) {
			old := checking(200000)
			old.BalanceAsOf = on(1, 5)
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, old)
		}, "Everyday checking was last confirmed Jan 5, so this may be off."},
		{"nothing to spend from", func(t *testing.T, h home) {
			house := checking(200000)
			house.Type = domain.TypeProperty
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, house)
		}, "Add a checking, savings or cash account to see what you can spend."},
		{"the last day", func(_ *testing.T, h home) { h.Clock.Set(on(3, 31).Add(20 * time.Hour)) }, "until the end of today."},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := household(t)
			c.prepare(t, h)
			s := h.open(t, "/")
			s.WaitFor("the answer", has(s, c.want))
		})
	}
}

func TestOneMember(t *testing.T) {
	h := household(t)
	own := checking(200000)
	own.OwnerID = "ana"
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, own)
	s := h.open(t, "/?member=ana")
	s.WaitFor("the answer", has(s, "Ana can spend $2,366 until Mar 31."))
	leads(t, s, "Record payment", "/recurring?pay=recurring%3Apower&member=ana")
	leads(t, s, "All budgets", "/budgets?member=ana")

	s = h.open(t, "/?member=gone")
	s.WaitFor("everyone's answer", has(s, "You can spend $2,366 until Mar 31."))
}

func TestHowItAddsUp(t *testing.T) {
	s := household(t).open(t, "/")
	s.Press("link", "How this adds up")
	for _, line := range []string{"In your accounts", "$2,562", "1 bill still to come", "−$96", "Set aside for goals", "−$100", "Left to spend"} {
		s.WaitFor(line, has(s, line))
	}
	s.Press("button", "Close")
	s.WaitFor("the drawer to close", lacks(s, "Left to spend"))
}

// A late bill has a line of its own, and is part of the bills that are more than there is.
func TestLateBillsInTheSum(t *testing.T) {
	h := household(t)
	rent := bill(120050)
	rent.ID, rent.Label, rent.NextDue = "rent", "Rent", on(3, 10)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	s := h.open(t, "/?open=sum")
	for _, line := range []string{"1 late bill", "−$1,200.50", "1 bill still to come", "−$96", "$1,165.50"} {
		s.WaitFor(line, has(s, line))
	}
	rent.Amount = usd(-300000)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	s = h.open(t, "/")
	s.WaitFor("the bills in all", has(s, "You are $534 short until Mar 31. Bills come to $3,096 and you have $2,562."))
}

// A budget for saving that is behind needs money; it is not over.
func TestABudgetForSavingThatIsBehind(t *testing.T) {
	h := household(t)
	save := func(id, name string, target int64) domain.Budget {
		return domain.Budget{ID: id, Name: name, CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(target), Direction: domain.DirectionSave}
	}
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, save("groceries", "Rainy days", 100000))
	s := h.open(t, "/")
	s.WaitFor("one", has(s, "Rainy days still needs $1,000."))
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, save("holidays", "Holidays", 90000))
	s = h.open(t, "/")
	s.WaitFor("two", has(s, "2 budgets for saving still need money."))
}

func TestWhatNeedsAttention(t *testing.T) {
	h := household(t)
	s := h.open(t, "/")
	s.WaitFor("the budget", has(s, "Groceries is $38 over, with 13 days left."))
	s.WaitFor("the bill", has(s, "Electricity of $96 is due tomorrow."))
	s.WaitFor("the to-do", has(s, "“Call the insurer” was due Mar 16."))
	leads(t, s, "Move money", "/budgets?cover=groceries")
	leads(t, s, "Record payment", "/recurring?pay=recurring%3Apower")
	s.Press("button", "Mark as done")
	s.WaitFor("the to-do to go", lacks(s, "“Call the insurer”"))
	s.WaitFor("the message", has(s, "To-do done"))
	s.Press("button", "Undo")
	s.WaitFor("the to-do to return", has(s, "“Call the insurer” was due Mar 16."))
}

func TestWorthALook(t *testing.T) {
	h := household(t)
	old := checking(200000)
	old.BalanceAsOf = on(1, 5)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, old)
	s := h.open(t, "/")
	s.Press("link", "3 more things to look at")
	s.WaitFor("the chores", has(s, "“Buy paint” is marked as important."))
	s.WaitFor("the balances", has(s, "1 balance has not been confirmed for a while."))
	s.Press("button", "Not now")
	s.WaitFor("the balances to go", lacks(s, "1 balance has not been confirmed"))

	s.Press("switch", "Late and important to-dos")
	s.WaitFor("the chores to go", lacks(s, "“Buy paint”"))
	s.WaitFor("the message", has(s, "List changed"))
	s.Press("button", "Undo")
	s.WaitFor("the chores to return", has(s, "“Buy paint” is marked as important."))
}

func TestTiles(t *testing.T) {
	h := household(t)
	s := h.open(t, "/")
	for _, text := range []string{
		"1 bill, $96, until Mar 31.",
		"Groceries is $38 over.", "$438 of $400",
		"March so far", "You have spent $438.", "56% of what came in",
		"Trader Joe’s", "−$438.00", "+$1,000.00", "Without a category",
		"1 late, 2 open.", "was due Mar 16",
		"Your net worth is $2,562, $562 more than at the start of March.",
	} {
		s.WaitFor(text, has(s, text))
	}
	leads(t, s, "Electricity", "/recurring?open=recurring%3Apower")
	leads(t, s, "Went out", "/transactions?flow=out&from=2026-03-01&to=2026-03-18")
	leads(t, s, "Trader Joe’s", "/transactions?open=shop")
}

func TestTilesToAdd(t *testing.T) {
	h := household(t)
	if _, err := h.api.SetHidden(t.Context(), []string{dashboard.TileAccounts, dashboard.TileBreakdown, dashboard.TileGoals, dashboard.TileForecast}, false); err != nil {
		t.Fatal(err)
	}
	s := h.open(t, "/")
	for _, text := range []string{
		"Everyday checking", "Groceries took 100% of what you spent in March.", "1 of 1 goal is on track.", "$0 of $600", "by September 2026",
		"You will have about $2,466 in 30 days.",
	} {
		s.WaitFor(text, has(s, text))
	}
}

func TestTickingAToDo(t *testing.T) {
	s := household(t).open(t, "/")
	s.Press("checkbox", "Mark Buy paint as done")
	s.WaitFor("one to-do less", has(s, "1 late, 1 open."))
}

func TestWhatChanged(t *testing.T) {
	h := household(t)
	if _, err := h.api.Visit(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.Clock.Set(kerneltest.Now.AddDate(0, 0, 2))
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "bonus", AccountID: "checking", Date: on(3, 20), Payee: "Acme", Amount: usd(64000)})
	s := h.open(t, "/")
	s.WaitFor("the title", has(s, "Since Mar 18"))
	s.WaitFor("net worth", has(s, "Your net worth is up $640."))
	s.WaitFor("the account", has(s, "Everyday checking moved the most"))
	s.WaitFor("the reasons", has(s, "$640 from money in and out, $0 from balance updates"))
	s.Press("button", "Got it")
	s.WaitFor("the tile to go", lacks(s, "Your net worth is up $640."))
	s.WaitFor("the message", has(s, "Changes marked as seen"))
	s.Press("button", "Undo")
	s.WaitFor("the tile to return", has(s, "Your net worth is up $640."))
}

func TestStart(t *testing.T) {
	h := empty(t)
	s := h.open(t, "/")
	s.WaitFor("the welcome", has(s, "See what you can spend"))
	leads(t, s, "Add your first account", "/accounts?open=new")
	leads(t, s, "Set a budget", "/budgets?open=new")
	s.Press("button", "Hide")
	s.WaitFor("the steps to go", lacks(s, "Getting started"))
	s.Press("button", "Undo")
	s.WaitFor("the steps to return", has(s, "Getting started"))

	h.Identity.Become(domain.RoleViewer)
	s = h.open(t, "/")
	s.WaitFor("the welcome", has(s, "See what you can spend"))
	if text := s.Text(); strings.Contains(text, "Add your first account") || strings.Contains(text, "Getting started") {
		t.Errorf("a viewer is asked to add something:\n%s", text)
	}
}

func TestViewersOnlyLook(t *testing.T) {
	h := household(t)
	h.Identity.Become(domain.RoleViewer)
	s := h.open(t, "/")
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	s.WaitFor("the bill", has(s, "Electricity of $96 is due tomorrow."))
	for _, text := range []string{"Record payment", "Move money", "Mark as done", "Add transaction"} {
		if strings.Contains(s.Text(), text) {
			t.Errorf("a viewer is offered %q", text)
		}
	}
	if boxes := s.QueryAll(`[role="checkbox"], input[type="checkbox"]`); len(boxes) > 0 {
		t.Errorf("a viewer can tick %d to-dos", len(boxes))
	}
}

// A to-do can be deleted by somebody else between reading and pressing.
func TestARefusedChange(t *testing.T) {
	h := household(t)
	refuse := func(context.Context, ...string) (tasks.Outcome, error) { return tasks.Outcome{}, kernel.ErrConflict }
	s := h.Open(t, "/", "/", page.New(h.api, page.Commands{CompleteTask: refuse}), page.Copy)
	s.Press("button", "Mark as done")
	s.WaitFor("the reason", has(s, "Someone changed this while you were editing."))
	s.WaitFor("the to-do to stay", has(s, "“Call the insurer” was due Mar 16."))
}

func TestAMissingRate(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, domain.Account{ID: "swiss", Name: "Swiss savings", Class: domain.ClassAsset,
		Type: domain.TypeSavings, Currency: "CHF", OpeningBalance: money.New(50000, "CHF"), BalanceAsOf: on(3, 17)})
	s := h.open(t, "/")
	s.WaitFor("the answer", has(s, "You can spend $2,366 until Mar 31. That leaves out amounts in CHF, which have no exchange rate."))
	s.WaitFor("net worth", has(s, "Swiss savings is left out, because it has no exchange rate."))
}

func TestAddressesOfNothing(t *testing.T) {
	for _, address := range []string{"/?open=nothing", "/?edit=nothing"} {
		s := household(t).open(t, address)
		s.WaitFor("the explanation", has(s, "This no longer exists"))
		s.Press("button", "Close")
		s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
	}
}
