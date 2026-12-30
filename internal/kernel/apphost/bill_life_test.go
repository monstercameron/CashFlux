// SPDX-License-Identifier: MIT

//go:build !js || !wasm

// Package apphost_test, file bill_life: lives of bills with their figures worked out by hand.
//
// Everything goes through the kernel's API (apphost.Host) or a saved file; nothing here knows how a bill keeps its past.
// Three things are asked of every life:
//
//	over   no step changes what a month that is over counts (checked by itself after every step, in every budget)
//	split  what each month counts, by hand, by the rule of docs/port/DECISIONS.md ("Money put aside for a bill")
//	whole  when the bill is gone, all months together count exactly what was paid for it
package apphost_test

import (
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	lifeYearly    = domain.CadenceYearly
	lifeQuarterly = domain.CadenceQuarterly
	lifeMonthly   = domain.CadenceMonthly
)

func lifeUSD(minor int64) money.Money { return money.New(minor, "USD") }

// on2026 is a day; months above 12 are in 2027.
func on2026(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

// gone is what a budget counts in a period: spent, put aside, paid by transfer.
type gone struct{ spent, aside, transfer int64 }

func (g gone) sum() int64 { return g.spent + g.aside + g.transfer }

// billLife is a household with the budgets Home and Food of $5,000.00 a month, and the steps of its bills.
type billLife struct {
	t       *testing.T
	app     *appstate.App
	host    *apphost.Host
	dev     *household.Memory
	now     time.Time
	budgets []string
	calm    bool // steps are not checked against the months that are over
}

func openLife(t *testing.T, at time.Time, method budgets.Method, period budgets.Period) *billLife {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	l := &billLife{t: t, app: app, now: at.Add(12 * time.Hour), dev: new(household.Memory), calm: true}
	app.SetClock(func() time.Time { return l.now })
	if l.host, err = apphost.New(app, apphost.Options{Device: l.dev}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	l.ok(l.host.Household.AddPerson(ctx, household.PersonDraft{ID: "ann", Name: "Ann", Role: domain.RoleOwner}))
	_ = l.dev.Choose("ann")
	l.account("chk", domain.TypeChecking, 90000_00)
	l.account("loan", domain.TypeLoan, -10000_00) // owed
	l.ok(l.host.Budgets.SetMethod(ctx, method))
	l.ok(l.host.Budgets.SetIncome(ctx, budgets.Income{Kind: budgets.FixedIncome, Fixed: lifeUSD(20000_00)}))
	for _, id := range []string{"Home", "Food"} {
		l.category(id)
		added, err := l.host.Budgets.Add(ctx, budgets.Draft{ID: id, Name: id, OwnerID: budgets.Shared, CategoryIDs: []string{id}, Period: period, Amount: lifeUSD(5000_00), Day: on2026(1, 1)})
		l.ok(added.Receipt, err)
		l.budgets = append(l.budgets, id)
	}
	l.calm = false
	return l
}

func (l *billLife) ok(receipt kernel.Receipt, err error) kernel.Receipt {
	l.t.Helper()
	if err != nil {
		l.t.Fatal(err)
	}
	return receipt
}

func (l *billLife) account(id string, kind domain.AccountType, minor int64) {
	l.t.Helper()
	l.ok(l.host.Accounts.Add(l.t.Context(), accounts.Draft{ID: id, Start: &accounts.Start{Amount: lifeUSD(minor)},
		Details: accountedit.Details{Name: "Account " + id, Type: kind, Currency: "USD", OwnerID: domain.GroupOwnerID}}))
}

func (l *billLife) category(id string) {
	l.t.Helper()
	l.ok(l.host.Categories.Add(l.t.Context(), categories.Draft{ID: id, Name: id, Kind: categories.Spending}))
}

// counts is what a budget counts from the first day to the last.
func (l *billLife) counts(budget string, from, to time.Time) gone {
	l.t.Helper()
	page, err := l.host.Budgets.Page(l.t.Context(), budgets.View{From: from, To: to})
	l.ok(kernel.Receipt{}, err)
	for _, line := range page.Budgets {
		if line.ID == budget {
			return gone{line.Spent.Amount, line.SetAside.Amount, line.PaidByTransfer.Amount}
		}
	}
	return gone{}
}

func (l *billLife) month(budget string, m time.Month) gone {
	l.t.Helper()
	return l.counts(budget, on2026(m, 1), on2026(m+1, 0))
}

// over is what every budget counts in every month that is over on a day.
func (l *billLife) over(day time.Time) map[string]gone {
	l.t.Helper()
	out := map[string]gone{}
	for m := time.January; on2026(m+1, 1).Compare(day) <= 0; m++ {
		for _, budget := range l.budgets {
			out[fmt.Sprintf("%s, %s", budget, on2026(m, 1).Format("January 2006"))] = l.month(budget, m)
		}
	}
	return out
}

// step does something and checks that no month that is over counts anything else afterwards.
func (l *billLife) step(what string, do func()) {
	l.t.Helper()
	if l.calm {
		do()
		return
	}
	day := l.now
	before := l.over(day)
	do()
	for at, was := range before {
		if is := l.over(day)[at]; is != was {
			l.t.Errorf("over: %s on %s changes %s: %s, before %s", what, day.Format("Jan 2"), at, is, was)
		}
	}
}

func (g gone) String() string {
	return fmt.Sprintf("%.2f spent + %.2f aside + %.2f by transfer", float64(g.spent)/100, float64(g.aside)/100, float64(g.transfer)/100)
}

// on lets time pass. What is over stays as it is.
func (l *billLife) on(m time.Month, d int) {
	l.t.Helper()
	l.step("waiting until "+on2026(m, d).Format("Jan 2"), func() { l.now = on2026(m, d).Add(12 * time.Hour) })
}

func (l *billLife) add(d recurring.Draft) {
	l.t.Helper()
	if d.AccountID == "" {
		d.AccountID = "chk"
	}
	if d.CategoryID == "" {
		d.CategoryID = "Home"
	}
	l.step("adding "+d.Name, func() { l.ok(l.host.Recurring.Add(l.t.Context(), d)) })
}

// spread adds a bill that is set aside month by month.
func (l *billLife) spread(name string, minor int64, c domain.RecurringCadence, due time.Time) {
	l.t.Helper()
	l.add(recurring.Draft{ID: name, Name: name, Amount: lifeUSD(-minor), Cadence: c, NextDue: due, SetAside: true})
}

func (l *billLife) loanBill(id, category string, minor int64, c domain.RecurringCadence, due time.Time, spread bool) {
	l.t.Helper()
	l.add(recurring.Draft{ID: id, Name: "Car payment", Amount: lifeUSD(-minor), Cadence: c, NextDue: due, CategoryID: category, PaysAccountID: "loan", SetAside: spread})
}

func (l *billLife) pay(id string, due time.Time, minor int64) {
	l.t.Helper()
	l.payment(recurring.Payment{ID: id, Due: due, Amount: lifeUSD(minor)})
}

func (l *billLife) payment(p recurring.Payment) {
	l.t.Helper()
	l.step("paying", func() {
		paid, err := l.host.Recurring.Pay(l.t.Context(), p)
		l.ok(paid.Receipt, err)
	})
}

// toLoan moves money to the loan without saying which bill it is.
func (l *billLife) toLoan(id string, minor int64) {
	l.t.Helper()
	l.step("a transfer to the loan", func() {
		moved, err := l.host.Accounts.Transfer(l.t.Context(), accounts.Transfer{ID: id, FromAccountID: "chk", ToAccountID: "loan", Amount: lifeUSD(minor), Source: accounts.ByHand})
		l.ok(moved.Receipt, err)
	})
}

// buys enters a payment by hand.
func (l *billLife) buys(id, payee, category string, minor int64) {
	l.t.Helper()
	amount := lifeUSD(minor)
	day := time.Date(l.now.Year(), l.now.Month(), l.now.Day(), 0, 0, 0, 0, time.UTC)
	l.step("entering a payment", func() {
		l.ok(l.host.Transactions.Add(l.t.Context(), transactions.Draft{ID: id, AccountID: "chk", CategoryID: category, Payee: payee, Amount: &amount, Day: day}))
	})
}

func (l *billLife) edit(id, what string, change func(*recurring.Form)) {
	l.t.Helper()
	l.step(what, func() {
		form, err := l.host.Recurring.Form(l.t.Context(), id)
		l.ok(kernel.Receipt{}, err)
		change(&form)
		l.ok(l.host.Recurring.Edit(l.t.Context(), form))
	})
}

func (l *billLife) cancel(name string) {
	l.t.Helper()
	l.step("cancelling", func() { l.ok(l.host.Recurring.Cancel(l.t.Context(), name)) })
}

func (l *billLife) remove(id string) {
	l.t.Helper()
	l.step("removing", func() { l.ok(l.host.Recurring.Remove(l.t.Context(), id)) })
}

func (l *billLife) pause(id string, paused bool) {
	l.t.Helper()
	l.step(fmt.Sprintf("paused=%v", paused), func() { l.ok(l.host.Recurring.Pause(l.t.Context(), id, paused)) })
}

func (l *billLife) stop(how, id string) {
	l.t.Helper()
	switch how {
	case "cancelled":
		l.cancel(id)
	case "removed":
		l.remove(id)
	case "paused":
		l.pause(id, true)
	}
}

func (l *billLife) merge(from, into string) {
	l.t.Helper()
	l.step("merging "+from+" into "+into, func() {
		form, err := l.host.Categories.Form(l.t.Context(), from, "")
		l.ok(kernel.Receipt{}, err)
		merged, err := l.host.Categories.Merge(l.t.Context(), categories.Merge{FromID: from, Stamp: form.Draft.Stamp, Into: categories.MergeTarget{ID: into}})
		l.ok(merged.Receipt, err)
	})
}

// row is what one month counts by hand.
type row struct {
	budget string
	month  time.Month
	gone
}

// oneLife is a story. paid is all that was paid for its bills; bills are those that are still there at the end.
type oneLife struct {
	name  string
	steps func(l *billLife)
	split []row
	paid  int64
	bills []string
}

func home(m time.Month, spent, aside int64) row { return row{"Home", m, gone{spent, aside, 0}} }
func food(m time.Month, spent, aside, transfer int64) row {
	return row{"Food", m, gone{spent, aside, transfer}}
}

func lifeDollars(minor int64) string { return fmt.Sprintf("$%.2f", float64(minor)/100) }

func TestLivesOfBills(t *testing.T) {
	for _, one := range billLives() {
		t.Run(one.name, func(t *testing.T) {
			t.Run("split", func(t *testing.T) {
				l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
				one.steps(l)
				for _, want := range one.split {
					if got := l.month(want.budget, want.month); got != want.gone {
						t.Errorf("split: %s in %s: %s; by hand %s", want.budget, want.month, got, want.gone)
					}
				}
			})
			t.Run("whole", func(t *testing.T) {
				l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
				l.calm = true // "over" is asked above
				one.steps(l)
				for _, id := range one.bills {
					l.remove(id)
				}
				l.now = l.now.AddDate(0, 2, 0)
				var sum int64
				for _, g := range l.over(l.now) {
					sum += g.sum()
				}
				if sum != one.paid {
					t.Errorf("whole: all months count %s, paid was %s", lifeDollars(sum), lifeDollars(one.paid))
				}
			})
		})
	}
}

// The same life in the other kinds of budget. (In the kind with one amount for everything a budget has no line of its own.)
func TestLivesOfBillsInOtherKinds(t *testing.T) {
	for _, method := range []budgets.Method{budgets.Simple, budgets.Envelope} {
		for _, one := range billLives() {
			t.Run(string(method)+"/"+one.name, func(t *testing.T) {
				l := openLife(t, on2026(1, 2), method, budgets.Monthly)
				one.steps(l)
				for _, want := range one.split {
					if got := l.month(want.budget, want.month); got != want.gone {
						t.Errorf("split: %s in %s: %s; by hand %s", want.budget, want.month, got, want.gone)
					}
				}
			})
		}
	}
}

// Weekly budgets count a bill once over the weeks, also when it was added in the middle of a month (F7).
func TestLivesOfBillsInWeeks(t *testing.T) {
	for _, one := range []struct {
		name            string
		added, due      time.Time
		first, last     time.Time // of the weeks, Sundays
		least, atMostIs int64
	}{
		// Feb 1 to 28 are four whole weeks: exactly the bill.
		{"added two days before it is due", on2026(2, 25), on2026(2, 27), on2026(2, 1), on2026(3, 1), 600_00, 600_00},
		// Jan 4 to Apr 4: the bill, and four days of April at 50 a month = 6.67.
		{"added on Jan 15, due on Mar 28", on2026(1, 15), on2026(3, 28), on2026(1, 4), on2026(4, 5), 606_60, 606_70},
	} {
		t.Run(one.name, func(t *testing.T) {
			l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Weekly)
			l.calm = true
			l.now = one.added.Add(12 * time.Hour)
			l.spread("ins", 600_00, lifeYearly, one.due)
			l.now = one.due.Add(12 * time.Hour)
			l.pay("ins", one.due, 600_00)
			l.now = one.last.AddDate(0, 0, 10)
			var sum int64
			for week := one.first; week.Before(one.last); week = week.AddDate(0, 0, 7) {
				sum += l.counts("Home", week, week.AddDate(0, 0, 6)).sum()
			}
			if sum < one.least || sum > one.atMostIs {
				t.Errorf("the weeks count %s, by hand %s to %s", lifeDollars(sum), lifeDollars(one.least), lifeDollars(one.atMostIs))
			}
		})
	}
}

// Quarterly budgets: a dearer payment, and a loan bill that changes its category inside the quarter (F13).
func TestLivesOfBillsInQuarters(t *testing.T) {
	quarter := func(l *billLife, budget string, first time.Month) gone {
		return l.counts(budget, on2026(first, 1), on2026(first+3, 0))
	}
	t.Run("dearer", func(t *testing.T) { // added in February, due in April: three months of 200, then 50
		l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Quarterly)
		l.calm = true
		l.on(2, 25)
		l.spread("ins", 600_00, lifeYearly, on2026(4, 20))
		l.on(4, 20)
		l.pay("ins", on2026(4, 20), 630_00)
		l.on(7, 2)
		for first, want := range map[time.Month]gone{1: {0, 400_00, 0}, 4: {30_00, 300_00, 0}} {
			if got := quarter(l, "Home", first); got != want {
				t.Errorf("quarter from %s: %s; by hand %s", first, got, want)
			}
		}
	})
	t.Run("another category in March", func(t *testing.T) {
		l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Quarterly)
		l.calm = true
		l.loanBill("car", "Food", 1400_00, lifeMonthly, on2026(1, 10), false)
		l.on(1, 10)
		l.toLoan("t1", 1400_00)
		l.on(2, 10)
		l.toLoan("t2", 1400_00)
		l.on(3, 1)
		l.edit("car", "Home", func(f *recurring.Form) { f.CategoryID = "Home" })
		l.on(3, 10)
		l.toLoan("t3", 1400_00)
		l.on(4, 5)
		for budget, want := range map[string]gone{"Food": {0, 0, 2800_00}, "Home": {0, 0, 1400_00}} {
			if got := quarter(l, budget, 1); got != want {
				t.Errorf("%s: %s; by hand %s", budget, got, want)
			}
		}
	})
}
