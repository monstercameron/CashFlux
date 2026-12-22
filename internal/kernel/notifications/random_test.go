// SPDX-License-Identifier: MIT

package notifications_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"
	_ "time/tzdata" // the browser and some servers have no time zones of their own

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
)

// dice is a small repeatable source of numbers: a failing seed fails again.
type dice struct{ state uint64 }

func (d *dice) roll(sides int) int {
	d.state = d.state*6364136223846793005 + 1442695040888963407
	return int((d.state >> 33) % uint64(sides))
}

// anyHousehold has accounts, payments, bills and to-dos as the seed has them, written in the order
// the seed has them or in the opposite one.
func anyHousehold(t *testing.T, seed uint64, backwards bool) (*kerneltest.Fixture, notifications.API) {
	t.Helper()
	random := &dice{seed + 1}
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions, c.Invariants = notifications.Reactions(), notifications.Invariants()
	})
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	var accounts []domain.Account
	for i := range 3 {
		accounts = append(accounts, domain.Account{ID: fmt.Sprint("a", i), Name: fmt.Sprint("Account ", i), Type: domain.TypeChecking, Class: domain.ClassAsset,
			Currency: "USD", OpeningBalance: usd(int64(random.roll(3)) * 50_000), BalanceAsOf: day(time.March, 18-random.roll(60))})
	}
	var payments []domain.Transaction
	for i := range 12 {
		payments = append(payments, domain.Transaction{ID: fmt.Sprint("t", i), AccountID: accounts[random.roll(3)].ID, Payee: fmt.Sprint("Shop ", random.roll(4)),
			Date: day(time.March, 1+random.roll(18)), Amount: usd(int64(random.roll(9)-6) * 20_000)})
	}
	var bills []domain.Recurring
	var todo []domain.Task
	for i := range 4 {
		bills = append(bills, domain.Recurring{ID: fmt.Sprint("r", i), Label: fmt.Sprint("Bill ", i), AccountID: accounts[random.roll(3)].ID, Amount: usd(-9_000),
			Cadence: domain.CadenceMonthly, NextDue: day(time.March, 14+random.roll(12))})
		todo = append(todo, domain.Task{ID: fmt.Sprint("d", i), Title: fmt.Sprint("Do ", i), Status: domain.StatusOpen,
			Due: day(time.March, 14+random.roll(12)), ReminderLeadDays: 1 + random.roll(3), MemberID: []string{"", "ana", "ben"}[random.roll(3)]})
	}
	if backwards {
		slices.Reverse(accounts)
		slices.Reverse(payments)
		slices.Reverse(bills)
		slices.Reverse(todo)
	}
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	kerneltest.Seed(t, f, kernel.Transactions, payments...)
	kerneltest.Seed(t, f, kernel.Recurring, bills...)
	kerneltest.Seed(t, f, kernel.Tasks, todo...)
	return f, notifications.New(f.Kernel)
}

// checkBell compares the number at the menu with the list a person finds there.
func checkBell(t *testing.T, n notifications.API, about string) {
	t.Helper()
	bell, err := n.Bell(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := page(t, n, notifications.Lens{})
	listed := ids(p)
	slices.Sort(listed)
	if got := alertIDs(bell.NeedsYou); !slices.Equal(got, listed) || p.NeedsYou != len(got) || p.InTab != len(got) || p.Shown != len(got) {
		t.Errorf("%s: the menu has %v, the list %v and says %d", about, got, listed, p.NeedsYou)
	}
	unread, critical := 0, 0
	for _, alert := range bell.NeedsYou {
		if !alert.Read {
			unread++
		}
		if alert.Severity == notifications.Critical {
			critical++
		}
	}
	if fresh := p.Counts.New; bell.Critical != critical || p.Counts.Critical != critical || p.Counts.Unread != unread || len(p.Unread) != unread ||
		p.LastVisit.IsZero() && bell.New != unread || !p.LastVisit.IsZero() && bell.New != fresh {
		t.Errorf("%s: the menu counts %d new and %d critical, the page %+v, and the list has %d unread and %d critical",
			about, bell.New, bell.Critical, p.Counts, unread, critical)
	}
}

// TestAnyHouseholdGetsTheSameAlerts gives two devices the same records, written in another order, and
// lets both do the same for a week: they show the same. What was dismissed stays away for as long as
// its cause is the same one, and the menu counts what the list shows after every step.
func TestAnyHouseholdGetsTheSameAlerts(t *testing.T) {
	dismissed := 0
	for seed := range uint64(40) {
		one, first := anyHousehold(t, seed, false)
		two, second := anyHousehold(t, seed, true)
		random := &dice{seed + 1_000}
		gone := map[string]bool{}
		for d := range 7 {
			about := fmt.Sprintf("seed %d, day %d", seed, d)
			for _, f := range []*kerneltest.Fixture{one, two} {
				f.Clock.Set(kerneltest.Now.AddDate(0, 0, d))
			}
			if a, b := check(t, first), check(t, second); !slices.Equal(alertIDs(a.New), alertIDs(b.New)) {
				t.Fatalf("%s: one device raises %v, the other %v", about, alertIDs(a.New), alertIDs(b.New))
			}
			if a, b := page(t, first, notifications.Lens{}), page(t, second, notifications.Lens{}); !reflect.DeepEqual(a, b) {
				t.Fatalf("%s: the devices show\n%+v\n%+v", about, a, b)
			}
			var shown []string
			for _, tab := range []notifications.Tab{notifications.NeedsYou, notifications.Watching} {
				shown = append(shown, ids(page(t, first, notifications.Lens{Tab: tab}))...)
			}
			for _, id := range shown {
				if gone[id] {
					t.Errorf("%s: %s was dismissed and is back", about, id)
				}
			}
			checkBell(t, first, about)
			if len(shown) == 0 {
				continue
			}
			id, other, visit := shown[random.roll(len(shown))], shown[random.roll(len(shown))], random.roll(3) == 0
			gone[id] = true
			dismissed++
			for _, n := range []notifications.API{first, second} {
				if _, err := n.SetRead(t.Context(), true, other); err != nil {
					t.Fatal(err)
				}
				if _, err := n.Dismiss(t.Context(), id); err != nil {
					t.Fatal(err)
				}
				if visit {
					if _, err := n.Visit(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
			}
			checkBell(t, first, about+", after dismissing "+id)
		}
		// Another day for a bill is another cause: it has something to say again.
		if _, err := first.DismissAll(t.Context()); err != nil {
			t.Fatal(err)
		}
		bill := kerneltest.All(t, one, kernel.Recurring)[0]
		bill.NextDue = day(time.March, 26)
		kerneltest.Seed(t, one, kernel.Recurring, bill)
		if got, want := alertIDs(check(t, first).New), "default-bill-due@recurring:"+bill.ID+"@2026-03-26"; !slices.Contains(got, want) {
			t.Errorf("seed %d: a dismissed bill that moved to another day raises %v, want %s", seed, got, want)
		}
		checkBell(t, first, fmt.Sprintf("seed %d, at the end", seed))
	}
	if dismissed < 100 {
		t.Errorf("only %d alerts were dismissed: this tests too little", dismissed)
	}
}

// TestSnoozeEndsWithTheDayChosen puts alerts off all over the world and all through the year, also
// over the nights in which the clocks change. They are hidden until the chosen day begins where they
// were put off, and no longer, whatever clock the person reads by then.
func TestSnoozeEndsWithTheDayChosen(t *testing.T) {
	// In Santiago the clocks go forward at midnight: the sixth of September starts at one o'clock.
	names := []string{"America/New_York", "Europe/Berlin", "America/Santiago", "Africa/Cairo", "Australia/Lord_Howe", "Pacific/Kiritimati"}
	for seed := range uint64(120) {
		random := &dice{seed + 1}
		home, err := time.LoadLocation(names[seed%uint64(len(names))])
		if err != nil {
			t.Fatal(err)
		}
		away, err := time.LoadLocation(names[random.roll(len(names))])
		if err != nil {
			t.Fatal(err)
		}
		f, n := checked(t)
		days, now := 1+random.roll(30), time.Date(2026, time.March, 18+random.roll(300), random.roll(24), random.roll(60), 0, 0, home)
		if seed == 2 {
			days, now = 1, time.Date(2026, time.September, 5, 12, 0, 0, 0, home)
		}
		f.Clock.Set(now)
		if _, err := n.Snooze(t.Context(), days, bill, low); err != nil {
			t.Fatal(err)
		}
		year, month, date := now.Date()
		until := time.Date(year, month, date+days, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		border := time.Date(year, month, date+days, 0, 0, 0, 0, home)
		moments := []time.Time{now, now.Add(time.Duration(random.roll(24*days)) * time.Hour), border.Add(30 * time.Hour)}
		for minutes := -120; minutes <= 120; minutes += 30 {
			moments = append(moments, border.Add(time.Duration(minutes)*time.Minute), border.Add(time.Duration(minutes)*time.Minute-time.Second))
		}
		for _, at := range moments {
			if at.Before(now) {
				continue
			}
			f.Clock.Set(at.In(away))
			want := 0
			if at.In(home).Format(time.DateOnly) < until {
				want = 2
			}
			if p := page(t, n, notifications.Lens{}); p.Snoozed != want || slices.Contains(ids(p), bill) != (want == 0) {
				t.Errorf("seed %d: put off for %d days at %v, %d alerts are hidden at %v, want %d", seed, days, now, p.Snoozed, at.In(home), want)
				break
			}
		}
		checkBell(t, n, fmt.Sprintf("seed %d, after the snooze", seed))
	}
}
