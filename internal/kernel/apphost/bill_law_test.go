// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package apphost_test

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

// TestRandomLivesKeepTheLaw plays random lives of one bill through the app and asks two things, for every kind of budget
// that has lines and every length of its periods:
//
//	From the first day of the bill to its last, the budgets count exactly what was paid for it.
//	Nothing that happens later changes a period that is over. An exact Undo brings back what there was, and so does Redo.
//
// Its pencil knows no rule for sharing: it adds up the payments. CASHFLUX_LAW_SEED and CASHFLUX_LAW_SEEDS choose the lives.
func TestRandomLivesKeepTheLaw(t *testing.T) {
	number := func(key string, otherwise int) int {
		if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
			return n
		}
		return otherwise
	}
	first := number("CASHFLUX_LAW_SEED", 1)
	for seed := first; seed < first+number("CASHFLUX_LAW_SEEDS", 40); seed++ {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { liveByTheLaw(t, uint64(seed)) })
	}
}

// lawPeriods are the first days of the periods of a budget: whole ones, from the start of 2026 on.
var lawPeriods = map[budgets.Period]func(time.Time) time.Time{
	budgets.Weekly:  func(day time.Time) time.Time { return day.AddDate(0, 0, 7) },
	budgets.Monthly: func(day time.Time) time.Time { return day.AddDate(0, 1, 0) },
	budgets.TwiceAMonth: func(day time.Time) time.Time {
		if day.Day() == 1 {
			return day.AddDate(0, 0, 15)
		}
		return time.Date(day.Year(), day.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	},
	budgets.Quarterly: func(day time.Time) time.Time { return day.AddDate(0, 3, 0) },
}

// lawLife is a life with what the test itself knows of it.
type lawLife struct {
	*billLife
	random *rand.Rand
	period budgets.Period
	over   map[string]gone // of the periods that are over
	paid   int64
	said   []string // the steps, for somebody who has to follow them by hand
}

func liveByTheLaw(t *testing.T, seed uint64) {
	random := rand.New(rand.NewPCG(seed, 2028))
	method := []budgets.Method{budgets.ZeroBased, budgets.ZeroBased, budgets.Envelope, budgets.Simple}[random.IntN(4)]
	period := []budgets.Period{budgets.Monthly, budgets.Monthly, budgets.Weekly, budgets.TwiceAMonth, budgets.Quarterly}[random.IntN(5)]
	l := &lawLife{billLife: openLife(t, on2026(1, 2), method, period), random: random, period: period, over: map[string]gone{}}
	l.calm = true // it is asked here, for all kinds of periods
	l.account("other", domain.TypeSavings, 90000_00)
	l.now = l.now.AddDate(0, 0, random.IntN(60))
	due := l.today().AddDate(0, random.IntN(15), random.IntN(28))
	rhythm := l.rhythm()
	asks, debt := l.amount(), ""
	if random.IntN(3) == 0 { // its payments are transfers then
		debt = "house"
		l.account(debt, domain.TypeLoan, -900_000_00)
	}
	l.said = []string{fmt.Sprintf("%s: %s, %s: add %s %s, due %s, for debt %q", l.today().Format(time.DateOnly), method, period, lifeDollars(asks), rhythm, due.Format(time.DateOnly), debt)}
	l.ok(l.host.Recurring.Add(t.Context(), recurring.Draft{ID: "bill", Name: "bill", Amount: lifeUSD(-asks), Cadence: rhythm,
		NextDue: due, AccountID: "chk", CategoryID: "Home", PaysAccountID: debt, SetAside: true}))
	for range 12 + random.IntN(10) {
		l.waits(1 + random.IntN(40))
		l.happens()
	}
	l.ok(l.host.Recurring.Remove(t.Context(), "bill"))
	l.said = append(l.said, l.today().Format(time.DateOnly)+": remove")
	l.waits(100) // until the last period is over
	sum := int64(0)
	for _, counted := range l.over {
		sum += counted.sum()
	}
	if sum != l.paid {
		t.Errorf("the budgets count %s, and %s was paid", lifeDollars(sum), lifeDollars(l.paid))
	}
	if t.Failed() {
		for _, step := range l.said {
			t.Log(step)
		}
	}
}

func (l *lawLife) today() time.Time {
	return time.Date(l.now.Year(), l.now.Month(), l.now.Day(), 0, 0, 0, 0, time.UTC)
}

func (l *lawLife) amount() int64 { return int64(1 + l.random.IntN(200_000)) }

func (l *lawLife) rhythm() domain.RecurringCadence {
	return []domain.RecurringCadence{lifeYearly, lifeQuarterly}[l.random.IntN(2)]
}

// waits lets days pass, and notes what the periods count that end in them.
func (l *lawLife) waits(days int) {
	l.t.Helper()
	l.now = l.now.AddDate(0, 0, days)
	l.stays("waiting", l.look())
}

// look is what every budget counts in every period that is over.
func (l *lawLife) look() map[string]gone {
	l.t.Helper()
	out := map[string]gone{}
	from := on2026(1, 1)
	if l.period == budgets.Weekly {
		from = on2026(1, -3) // a Sunday
	}
	for next := lawPeriods[l.period](from); !next.After(l.today()); from, next = next, lawPeriods[l.period](next) {
		page, err := l.host.Budgets.Page(l.t.Context(), budgets.View{From: from, To: next.AddDate(0, 0, -1)})
		l.ok(kernel.Receipt{}, err)
		for _, line := range page.Budgets {
			out[line.ID+" from "+from.Format(time.DateOnly)] = gone{line.Spent.Amount, line.SetAside.Amount, line.PaidByTransfer.Amount}
		}
	}
	return out
}

// stays checks that the periods that were over count what they counted, and keeps those that are new.
func (l *lawLife) stays(what string, now map[string]gone) {
	l.t.Helper()
	for _, at := range slices.Sorted(maps.Keys(l.over)) {
		if now[at].sum() != l.over[at].sum() {
			l.t.Errorf("%s on %s changes %s: %s, before %s", what, l.today().Format(time.DateOnly), at, now[at], l.over[at])
		}
	}
	l.over = now
}

// does runs a command that pays an amount, sometimes takes it back, and sometimes puts it there again.
func (l *lawLife) does(what string, command func() kernel.Receipt, pays int64) {
	l.t.Helper()
	l.said = append(l.said, l.today().Format(time.DateOnly)+": "+what)
	receipt := command()
	if !receipt.Changed() {
		return
	}
	l.paid += pays
	l.stays(what, l.look())
	for _, back := range []bool{true, false} {
		if l.random.IntN(3) > 0 {
			return
		}
		way := map[bool]string{true: "undo: ", false: "redo: "}[back]
		l.said = append(l.said, "            "+way+what)
		receipt = l.ok(l.host.Kernel.Undo(l.t.Context(), receipt))
		if l.paid += pays; back {
			l.paid -= 2 * pays
		}
		l.stays(way+what, l.look())
	}
}

// happens is one of the things that people do with a bill.
func (l *lawLife) happens() {
	l.t.Helper()
	ctx := l.t.Context()
	form, err := l.host.Recurring.Form(ctx, "bill")
	l.ok(kernel.Receipt{}, err)
	item, err := l.host.Recurring.Item(ctx, "bill")
	l.ok(kernel.Receipt{}, err)
	edit := func(what string, change func(*recurring.Form)) {
		l.does(what, func() kernel.Receipt { change(&form); return l.ok(l.host.Recurring.Edit(ctx, form)) }, 0)
	}
	cancelled := !item.Item.CancelledOn.IsZero()
	switch l.random.IntN(14) {
	default: // pay it, early or late, for what it asks or not
		if form.Paused || cancelled {
			return
		}
		size := -form.Amount.Amount
		switch l.random.IntN(4) {
		case 0:
			size = size*int64(80+l.random.IntN(40))/100 + 1
		case 1:
			size = max(size/2, 1)
		}
		l.does(fmt.Sprintf("pay %s for %s", lifeDollars(size), form.NextDue.Format(time.DateOnly)), func() kernel.Receipt {
			paid, err := l.host.Recurring.Pay(ctx, recurring.Payment{ID: "bill", Due: form.NextDue, Amount: lifeUSD(size)})
			return l.ok(paid.Receipt, err)
		}, size)
	case 0:
		asks := l.amount()
		edit("another price, "+lifeDollars(asks), func(f *recurring.Form) { f.Amount = lifeUSD(-asks) })
	case 1:
		rhythm := l.rhythm()
		edit("rhythm "+string(rhythm), func(f *recurring.Form) { f.Cadence = rhythm })
	case 2:
		due := l.today().AddDate(0, l.random.IntN(14), l.random.IntN(28))
		edit("due on "+due.Format(time.DateOnly), func(f *recurring.Form) { f.NextDue = due })
	case 3:
		edit("another category", func(f *recurring.Form) {
			f.CategoryID = map[string]string{"Home": "Food", "Food": "Home"}[f.CategoryID]
		})
	case 4:
		edit("another account", func(f *recurring.Form) { f.AccountID = map[string]string{"chk": "other", "other": "chk"}[f.AccountID] })
	case 5:
		edit(fmt.Sprintf("spread=%v", !form.SetAside), func(f *recurring.Form) { f.SetAside = !f.SetAside })
	case 6, 7:
		l.does(fmt.Sprintf("paused=%v", !form.Paused), func() kernel.Receipt { return l.ok(l.host.Recurring.Pause(ctx, "bill", !form.Paused)) }, 0)
	case 8:
		l.does(fmt.Sprintf("cancelled=%v", !cancelled), func() kernel.Receipt {
			if cancelled {
				return l.ok(l.host.Recurring.Uncancel(ctx, "bill"))
			}
			return l.ok(l.host.Recurring.Cancel(ctx, "bill"))
		}, 0)
	case 9:
		if form.Paused || cancelled {
			return
		}
		l.does("skip "+form.NextDue.Format(time.DateOnly), func() kernel.Receipt {
			skipped, err := l.host.Recurring.Skip(ctx, "bill", form.NextDue)
			if errors.Is(err, kernel.ErrInvalid) {
				return kernel.Receipt{} // it is too far ahead
			}
			return l.ok(skipped, err)
		}, 0)
	}
}
