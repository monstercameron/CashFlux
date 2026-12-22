// SPDX-License-Identifier: MIT

package networth_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
)

func between(t *testing.T, api networth.API, from, to time.Time) networth.Change {
	t.Helper()
	out, err := api.Between(t.Context(), networth.Stretch{From: from, To: to, Adjustment: corrected})
	if err != nil {
		t.Fatalf("from %v to %v: %v", from, to, err)
	}
	return out
}

// follow checks stretches of a page's history: between neighbours, from its start and over all of it.
func follow(t *testing.T, api networth.API, p networth.Page) {
	t.Helper()
	last := len(p.Points) - 1
	if last < 1 {
		return
	}
	if all := between(t, api, p.Points[0].Day, p.Points[last].Day); all.Start != p.Start || all.End != p.Net.Amount || !reflect.DeepEqual(all.Steps, p.Steps) || !reflect.DeepEqual(all.Movers, p.Movers) {
		t.Errorf("the whole window is %+v and the page %v, %+v, %+v", all, p.Start, p.Steps, p.Movers)
	}
	for i := 1; i <= last; i += 1 + last/6 {
		for _, from := range []int{0, i - 1} {
			c := between(t, api, p.Points[from].Day, p.Points[i].Day)
			steps, moves := c.Start.Amount, c.Start.Amount
			for _, step := range c.Steps {
				steps += step.Amount.Amount
			}
			for _, account := range c.Movers {
				moves += account.Move.Amount
				if account.Held.IsNegative() || account.Owed != account.End.IsNegative() && !account.End.IsZero() || account.Worth.Amount != max(account.End.Amount, -account.End.Amount) {
					t.Errorf("%s at the end of the stretch: %+v", account.ID, account)
				}
			}
			if c.Start != p.Points[from].Net || c.End != p.Points[i].Net || steps != c.End.Amount || moves != c.End.Amount {
				t.Errorf("from %+v to %+v: %+v", p.Points[from], p.Points[i], c)
			}
		}
	}
}

func TestAStretchOfTheHistory(t *testing.T) {
	_, api := household(t)
	c := between(t, api, on(3, 1), on(3, 5)) // Pay, the shoes, a loan payment and its interest, and not yet the value of the home.
	if !c.LastDay.Equal(on(3, 4)) || c.Way != networth.Up || c.Start != usd(338000) || c.End != usd(338000+89000+10000-1000) || !slices.Equal(names(c.Movers), []string{"checking", "loan"}) {
		t.Errorf("%+v", c)
	}
	if loan := c.Movers[1]; loan.Held != usd(191000) || !loan.Owed || loan.Percent != 98 {
		t.Errorf("the loan at that time: %+v", loan)
	}
	if c = between(t, api, on(2, 1), on(3, 1)); c.Way != networth.Down || len(c.Steps) != 1 || c.Steps[0].Kind != networth.Kept || c.Steps[0].Amount != usd(-39000) {
		t.Errorf("February: %+v", c)
	}
	if c = between(t, api, on(3, 9), on(3, 18)); !c.LastDay.Equal(on(3, 18)) || c.Way != networth.Same || len(c.Steps)+len(c.Movers) != 0 || c.Start != c.End {
		t.Errorf("a quiet week: %+v", c)
	}
	for name, s := range map[string]networth.Stretch{
		"none":            {},
		"reversed":        {From: on(3, 5), To: on(3, 1)},
		"nothing between": {From: on(3, 5), To: on(3, 5)},
		"tomorrow":        {From: on(3, 5), To: on(3, 19)},
		"before records":  {From: on(1, 1), To: on(3, 1)},
	} {
		if _, err := api.Between(t.Context(), s); !hasProblem(err, networth.ProblemStretch) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, nobody := empty(t)
	if _, err := nobody.Between(t.Context(), networth.Stretch{From: on(3, 1), To: on(3, 5)}); !hasProblem(err, networth.ProblemStretch) {
		t.Errorf("without accounts: %v", err)
	}
}

func hasProblem(err error, code string) bool {
	var invalid *kernel.InvalidError
	return errors.As(err, &invalid) && len(invalid.Problems) == 1 && invalid.Problems[0].Code == code
}

func TestWhatStandsOutInTheHistory(t *testing.T) {
	f, api := grown(t)
	if got := show(t, api, 12).Marks; got != nil {
		t.Errorf("every month is like the others: %+v", got)
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		entry("gift", "a", on(1, 20), usd(500000)), entry("roof", "a", time.Date(2025, 9, 9, 0, 0, 0, 0, time.UTC), usd(-900000)),
		entry("small", "a", time.Date(2025, 7, 9, 0, 0, 0, 0, time.UTC), usd(30000)))
	want := []networth.Mark{
		{Day: time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC), Way: networth.Down, Reason: networth.Reason{Kind: networth.Kept, Amount: usd(860000)}},
		{Day: on(2, 1), Way: networth.Up, Reason: networth.Reason{Kind: networth.Kept, Amount: usd(540000)}},
	}
	if got := show(t, api, 12).Marks; !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
	for i, d := range []int{1, 2, 3, 4} {
		kerneltest.Seed(t, f, kernel.Transactions, entry("day"+string(rune('a'+i)), "a", on(3, d*3), usd(int64(d)*100000)))
	}
	var marked []int
	for _, mark := range show(t, api, 1).Marks {
		marked = append(marked, mark.Day.Day())
	}
	if !slices.Equal(marked, []int{7, 10, 13}) {
		t.Errorf("the three largest of the month begin the days %v", marked)
	}
}

// An account that neither moved nor holds anything is in no list but Accounts.
func TestEveryAccountIsListed(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, owned("an empty one", domain.TypeSavings, "USD", 0))
	p := show(t, api, 1)
	if got := names(p.Accounts); !slices.Equal(got, []string{"an empty one", "card", "checking", "euros", "home", "loan", "pocket", "yen"}) || len(got) != p.InUse {
		t.Errorf("got %v", got)
	}
	percent := map[string]int64{}
	for _, side := range []networth.Side{p.Own, p.Owe} {
		for _, part := range side.Parts {
			for _, account := range part.Accounts {
				percent[account.ID] = account.Percent
			}
		}
	}
	for _, account := range slices.Concat(p.Accounts, p.Movers) {
		if account.Percent != percent[account.ID] {
			t.Errorf("%s is %d%% here and %d%% on its side", account.ID, account.Percent, percent[account.ID])
		}
	}
}

// Nine in the evening in New York is already the next day in UTC.
func TestABalanceConfirmedInTheEvening(t *testing.T) {
	f, api := empty(t)
	home := time.FixedZone("home", -5*60*60)
	f.Clock.Set(time.Date(2026, 3, 18, 21, 0, 0, 0, home))
	account := owned("a", domain.TypeChecking, "USD", 100)
	account.BalanceAsOf = time.Date(2026, 3, 18, 1, 0, 0, 0, time.UTC) // The evening of the 17th.
	kerneltest.Seed(t, f, kernel.Accounts, account)
	p := show(t, api, 1)
	if !p.Accounts[0].Checked.Equal(on(3, 17)) || !p.Window.From.Equal(on(3, 17)) || !p.Today.Equal(on(3, 18)) {
		t.Errorf("confirmed on %v, window %+v, today %v", p.Accounts[0].Checked, p.Window, p.Today)
	}
	account.BalanceAsOf = time.Time{}
	kerneltest.Seed(t, f, kernel.Accounts, account)
	if p = show(t, api, 1); !p.Accounts[0].Checked.IsZero() {
		t.Errorf("never confirmed: %v", p.Accounts[0].Checked)
	}
}
