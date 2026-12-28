// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// weeksHome is a household with one budget, and the same budget on paper.
type weeksHome struct {
	t     *testing.T
	ctx   context.Context
	app   *appstate.App
	h     *Host
	now   time.Time
	weeks plainWeeks
	paper *plainBudget
	did   string
	paid  int
}

func newWeeksHome(t *testing.T, today time.Time) *weeksHome {
	t.Helper()
	w := &weeksHome{t: t, ctx: t.Context(), now: today.Add(12 * time.Hour), did: "began on " + today.Format(time.DateOnly)}
	w.app, w.h = hostWithSettings(t)
	w.app.SetClock(func() time.Time { return w.now })
	s := w.app.Settings()
	s.BaseCurrency = "USD"
	must(t, w.app.PutSettings(s))
	must(t, w.app.PutAccount(domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(1e9, "USD")}))
	must(t, w.app.PutCategory(domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}))
	return w
}

func (w *weeksHome) today() time.Time { return utcDay(w.now.Year(), w.now.Month(), w.now.Day()) }

func (w *weeksHome) step(format string, args ...any) {
	w.did += "\n" + w.today().Format("Mon 01-02: ") + fmt.Sprintf(format, args...)
}

func (w *weeksHome) done(receipt kernel.Receipt, err error) kernel.Receipt {
	w.t.Helper()
	if err != nil {
		w.t.Fatalf("%s\n%v", w.did, err)
	}
	return receipt
}

func (w *weeksHome) add(period budgets.Period, amount int64, carry bool, most int) {
	w.t.Helper()
	w.step("%s budget of %d, carries %v at most %d", period, amount, carry, most)
	added, err := w.h.Budgets.Add(w.ctx, budgets.Draft{ID: "food", Name: "Food", OwnerID: budgets.Shared, CategoryIDs: []string{"food"}, Period: period,
		Amount: money.New(amount, "USD"), Day: w.today(), CarryOver: carry, CarryPeriods: most})
	w.done(added.Receipt, err)
	start, _ := w.weeks.nominal(period, w.today())
	w.paper = &plainBudget{stretches: []plainStretch{{from: start, period: period, weeks: w.weeks}}, amounts: map[time.Time]int64{start: amount}, raised: map[time.Time]int64{}, spent: map[time.Time]int64{}, carry: carry, most: int64(most)}
}

func (w *weeksHome) spend(day time.Time, minor int64) {
	w.t.Helper()
	w.paid++
	must(w.t, w.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("t", w.paid), AccountID: "chk", CategoryID: "food", Payee: "Shop", Desc: "Shop", Date: day, Amount: money.New(-minor, "USD")}))
	w.paper.spent[day] += minor
}

func (w *weeksHome) setWeeks(next plainWeeks) kernel.Receipt {
	w.t.Helper()
	was := w.weeks
	w.weeks = next
	w.paper.changeWeeks(next, w.today())
	if next.first != was.first {
		w.step("weeks begin on %s", next.first)
		return w.done(w.h.Settings.SetWeekStart(w.ctx, map[time.Weekday]settings.WeekStart{time.Sunday: settings.WeekSunday, time.Monday: settings.WeekMonday, time.Saturday: settings.WeekSaturday}[next.first]))
	}
	w.step("payday %s", next.payday.Format(time.DateOnly))
	return w.done(w.h.Settings.SetPayday(w.ctx, next.payday))
}

func (w *weeksHome) setRhythm(period budgets.Period, amount int64) kernel.Receipt {
	w.t.Helper()
	w.step("%s with %d", period, amount)
	form, err := w.h.Budgets.Form(w.ctx, "food", w.today())
	w.done(kernel.Receipt{}, err)
	form.Draft.Period, form.Draft.Amount.Amount, form.Draft.Day = period, amount, w.today()
	w.paper.changeRhythm(period, amount, w.weeks, w.today())
	return w.done(w.h.Budgets.Edit(w.ctx, budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}))
}

func (w *weeksHome) setAmount(minor int64) kernel.Receipt {
	w.t.Helper()
	w.step("amount %d", minor)
	form, err := w.h.Budgets.Form(w.ctx, "food", w.today())
	w.done(kernel.Receipt{}, err)
	form.Draft.Amount.Amount, form.Draft.Day = minor, w.today()
	w.paper.setAmount(minor, w.today())
	return w.done(w.h.Budgets.Edit(w.ctx, budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}))
}

func (w *weeksHome) raise(day time.Time, minor int64) kernel.Receipt {
	w.t.Helper()
	w.step("raised by %d on %s", minor, day.Format(time.DateOnly))
	form, err := w.h.Budgets.Form(w.ctx, "food", day)
	w.done(kernel.Receipt{}, err)
	start, _ := w.paper.around(day)
	w.paper.raised[start] += minor
	return w.done(w.h.Budgets.Raise(w.ctx, budgets.Raise{ID: "food", Stamp: form.Stamp, Day: day, Amount: money.New(minor, "USD")}))
}

func (w *weeksHome) line(h *Host, day time.Time) plainLine {
	w.t.Helper()
	page, err := h.Budgets.Page(w.ctx, budgets.View{From: day, To: day})
	if err != nil || len(page.Budgets) != 1 {
		w.t.Fatalf("%s\n%d budgets on %s: %v", w.did, len(page.Budgets), day.Format(time.DateOnly), err)
	}
	l := page.Budgets[0]
	return plainLine{From: l.From.Format(time.DateOnly), To: l.To.Format(time.DateOnly), Base: l.Base.Amount, Raised: l.Raised.Amount, CarriedIn: l.CarriedIn.Amount, Limit: l.Limit.Amount, Spent: l.Spent.Amount, Left: l.Left.Amount}
}

// check holds the last few periods against the budget on paper, or all of them.
func (w *weeksHome) check(h *Host, all bool) bool {
	w.t.Helper()
	want := w.paper.lines(w.today().AddDate(0, 0, 25))
	if !all {
		want = want[max(0, len(want)-6):]
	}
	for _, line := range want {
		day, _ := time.Parse(time.DateOnly, line.From)
		if is := w.line(h, day); is != line {
			w.t.Errorf("%s\nthe page has %+v\nand on paper  %+v\nstored: %+v", w.did, is, line, w.app.Budgets()[0])
			return false
		}
	}
	return true
}

var (
	allFirstDays = []time.Weekday{time.Sunday, time.Monday, time.Saturday}
	allRhythms   = []budgets.Period{budgets.Weekly, budgets.EveryTwoWeeks, budgets.TwiceAMonth, budgets.Monthly, budgets.Quarterly, budgets.Yearly}
)

// other returns weeks that are not the ones there are.
func (w *weeksHome) other(random *rand.Rand) plainWeeks {
	next := w.weeks
	if random.IntN(2) == 0 {
		for next.first == w.weeks.first {
			next.first = allFirstDays[random.IntN(3)]
		}
		return next
	}
	next.payday = w.today().AddDate(0, 0, random.IntN(28)-20)
	return next
}

// Two hundred households live for half a year. Their budget is raised, for this week or a later one, gets another amount or another rhythm
// at most once a month, and they change the first day of the week and the payday, also several times in a week. After
// each change every period has the days, the amount and the money that a sum on paper gives, and Undo, Redo
// and a reload of the last one leave nothing behind.
func TestWeeksOfRandomHouseholds(t *testing.T) {
	t.Parallel()
	for part := range uint64(8) {
		t.Run(fmt.Sprint("part ", part), func(t *testing.T) {
			t.Parallel()
			for seed := part; seed < 208 && !t.Failed(); seed += 8 {
				liveWithWeeks(t, seed)
			}
		})
	}
}

func liveWithWeeks(t *testing.T, seed uint64) {
	t.Helper()
	random := rand.New(rand.NewPCG(2026, seed))
	w := newWeeksHome(t, utcDay(2026, 1, 1+random.IntN(28)))
	w.did = fmt.Sprintf("seed %d %s", seed, w.did)
	amount := func() int64 { return 20_00 + random.Int64N(400_00) }
	w.add(allRhythms[random.IntN(3)], amount(), random.IntN(2) == 0, random.IntN(3))
	changed := w.today().Month()
	for w.today().Before(utcDay(2026, 7, 1)) {
		for range random.IntN(12) {
			if random.IntN(2) == 0 {
				w.spend(w.today(), 1_00+random.Int64N(90_00))
			}
			w.now = w.now.AddDate(0, 0, 1)
		}
		before := dumpNonHistoryTables(t, w.ctx, w.app)
		var receipt kernel.Receipt
		switch kind := random.IntN(8); {
		case kind < 3:
			receipt = w.setWeeks(w.other(random))
		case kind == 3:
			day := w.today().AddDate(0, 0, random.IntN(25))
			if day.Day() == 1 {
				day = day.AddDate(0, 0, 1) // The first of a month to come is the page of that month, and not a day.
			}
			receipt = w.raise(day, 1_00+random.Int64N(60_00))
		case kind < 6:
			receipt = w.setAmount(amount())
		case changed != w.today().Month():
			period := allRhythms[random.IntN(len(allRhythms))]
			if now := w.paper.stretches[len(w.paper.stretches)-1]; now.period == period {
				continue
			}
			changed = w.today().Month()
			receipt = w.setRhythm(period, amount())
		default:
			continue
		}
		if !w.check(w.h, false) {
			return
		}
		if random.IntN(8) == 0 && receipt.Changed() {
			assertUndoRedoAndReload(t, w.ctx, w.app, w.h, w.did, before, receipt)
		}
	}
	w.check(w.h, true)
}
