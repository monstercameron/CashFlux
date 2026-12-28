// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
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
			"Your bills are covered until Mar 31, but $38 is missing for goals and planned transfers."},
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

// R7-S8-1: on Dec 27 with $1,850 and rent of $900 due Friday Jan 1 (no income before), Home keeps
// the amount and period and names the rent in the answer.
func TestRentDueRightAfterMonthEnd(t *testing.T) {
	h := empty(t)
	dec27 := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	jan1 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	h.Clock.Set(dec27)
	acct := checking(185000)
	acct.BalanceAsOf = dec27
	rent := bill(90000)
	rent.ID, rent.Label, rent.NextDue = "rent", "Rent", jan1
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, acct)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rent)
	s := h.open(t, "/")
	s.WaitFor("the spendable answer", has(s, "You can spend $1,850 until Thursday."))
	s.WaitFor("the rent due Friday", has(s, "Rent of $900 is due Friday."))
}

func TestOneMember(t *testing.T) {
	h := household(t)
	own := checking(200000)
	own.OwnerID = "ana"
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, own)
	s := h.open(t, "/?member=ana")
	s.WaitFor("the answer", has(s, "Ana can spend up to $2,366 until Mar 31, including shared accounts."))
	leads(t, s, "Record payment: Electricity of $96 is due tomorrow.", "/recurring?pay=recurring%3Apower&due=2026-03-19&member=ana")
	leads(t, s, "All budgets", "/budgets?member=ana")

	s = h.open(t, "/?member=gone")
	s.WaitFor("everyone's answer", has(s, "You can spend $2,366 until Mar 31."))
}

func TestWhatNeedsAttention(t *testing.T) {
	h := household(t)
	s := h.open(t, "/")
	s.WaitFor("the budget", has(s, "Groceries is $38 over, with 13 days left."))
	s.WaitFor("the bill", has(s, "Electricity of $96 is due tomorrow."))
	s.WaitFor("the to-do", has(s, "“Call the insurer” was due Mar 16."))
	leads(t, s, "Move money: Groceries is $38 over, with 13 days left.", "/budgets?cover=groceries")
	leads(t, s, "Record payment: Electricity of $96 is due tomorrow.", "/recurring?pay=recurring%3Apower&due=2026-03-19")
	s.Press("button", "Mark as done: “Call the insurer” was due Mar 16.")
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
	s.Press("button", "Not now: unconfirmed balances")
	s.WaitFor("the balances to go", lacks(s, "1 balance has not been confirmed"))

	s.Press("switch", "Late and important to-dos")
	s.WaitFor("the chores to go", lacks(s, "“Buy paint”"))
	s.WaitFor("the message", has(s, "List changed"))
	s.Press("button", "Undo")
	s.WaitFor("the chores to return", has(s, "“Buy paint” is marked as important."))
}

func TestTickingAToDo(t *testing.T) {
	s := household(t).open(t, "/")
	s.Press("checkbox", "Mark Buy paint as done")
	s.WaitFor("one to-do less", has(s, "1 late, 1 open."))
}

func TestStart(t *testing.T) {
	h := empty(t)
	s := h.open(t, "/")
	s.WaitFor("the welcome", has(s, "See what you can spend"))
	leads(t, s, "Set up in a few minutes", "/setup")
	for _, text := range []string{"How this adds up", "Budgets", "$0", "Add transaction", "Look around"} {
		if strings.Contains(s.Text(), text) {
			t.Errorf("%q is on an empty Home, where it leads nowhere", text)
		}
	}

	kerneltest.Seed(t, h.Fixture, kernel.Accounts, checking(200000))
	s = h.open(t, "/")
	s.WaitFor("the other steps", has(s, "Getting started"))
	leads(t, s, "Set a budget", "/budgets?open=new")
	for _, link := range s.QueryAll("a") {
		if text := link.Text(); text == "Add budget" {
			t.Errorf("%q stands beside the first steps, which ask for the same", text)
		}
	}
	s.Press("button", "Hide")
	s.WaitFor("the steps to go", lacks(s, "Getting started"))
	s.Press("button", "Undo")
	s.WaitFor("the steps to return", has(s, "Getting started"))

	h = empty(t)
	h.Identity.Become(domain.RoleViewer)
	s = h.open(t, "/")
	s.WaitFor("the welcome", has(s, "See what you can spend"))
	if text := s.Text(); strings.Contains(text, "Set up in a few minutes") || strings.Contains(text, "Getting started") {
		t.Errorf("a viewer is asked to add something:\n%s", text)
	}
}

// An archived account is still an account: the household is not empty, and is not asked to begin anew
// (#738).
func TestEveryAccountIsArchived(t *testing.T) {
	h := household(t)
	old := checking(200000)
	old.Archived = true
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, old)
	s := h.open(t, "/")
	s.WaitFor("the answer", has(s, "Every account is archived."))
	leads(t, s, "Bring one back", "/accounts?archived=1")
	leads(t, s, "Add an account", "/accounts?open=new")
	if strings.Contains(s.Text(), "Add an account to see it here.") {
		t.Errorf("a tile says that there is no account:\n%s", s.Text())
	}

	h.Identity.Become(domain.RoleViewer)
	s = h.open(t, "/")
	s.WaitFor("the answer", has(s, "Every account is archived."))
	if strings.Contains(s.Text(), "Bring one back") {
		t.Error("a viewer is asked to bring an account back")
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

type refusing struct{}

func (refusing) Complete(context.Context, ...string) (tasks.Outcome, error) {
	return tasks.Outcome{}, kernel.ErrConflict
}

// A to-do can be deleted by somebody else between reading and pressing.
func TestARefusedChange(t *testing.T) {
	h := household(t)
	s := h.Open(t, "/", "/", page.New(h.api, page.Commands{Tasks: refusing{}}), page.Copy)
	s.Press("button", "Mark as done: “Call the insurer” was due Mar 16.")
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

// R7B-6-9: Home attention items give each action a distinct accessible name naming the item it acts on.
func TestAttentionActionsHaveDistinctAccessibleNames(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, domain.Account{
		ID: "over", Name: "Joint checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(-5000, "USD"), BalanceAsOf: on(3, 17),
	})
	s := h.open(t, "/")
	s.WaitFor("both move money notices", has(s, "Joint checking is $50 overdrawn.", "Groceries is $38 over, with 13 days left."))
	var labels []string
	for _, el := range s.QueryAll("a, button") {
		if strings.TrimSpace(el.Text()) == "Move money" {
			label, _ := el.Attr("aria-label")
			if label == "" {
				t.Errorf("Move money control missing distinct aria-label")
			}
			labels = append(labels, label)
		}
	}
	if len(labels) < 2 {
		t.Fatalf("expected at least 2 Move money attention actions, got %v", labels)
	}
	if labels[0] == labels[1] {
		t.Errorf("duplicate accessible names on Home attention actions: %v", labels)
	}
}

// In the flex method the everyday amount is the budget, whatever budgets there are from before. Without it the
// tile leads to where it is set.
func TestWithoutAnEverydayAmount(t *testing.T) {
	h := household(t)
	if _, err := h.Do(t.Context(), kernel.Command{Name: "test.flex", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		now, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		now.BudgetMethodology = "flex"
		return errors.Join(kernel.PutSettings(tx, now), kernel.SetValue(tx, kernel.SettingValues, "cashflux:onboard-dismissed", "1"))
	}}); err != nil {
		t.Fatal(err)
	}
	s := h.open(t, "/")
	s.WaitFor("what is missing", has(s, "Decide what a month may cost, and see here how it goes."))
	leads(t, s, "Set the amount", "/budgets?open=everyday")
	if strings.Contains(s.Text(), "Groceries is") {
		t.Error("Home speaks of a budget that does not count")
	}
}
