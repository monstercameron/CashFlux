// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// week is what a page says of the budget bc1 in its period with a day.
func (d *reviewDevice) week(ctx context.Context, id string, day time.Time) string {
	d.t.Helper()
	why, err := d.host.Budgets.Why(ctx, id, day)
	d.must("why", err)
	l := why.Line
	return fmt.Sprint(l.From.Format(time.DateOnly), " to ", l.To.Format(time.DateOnly), " base ", l.Base, " raised ", l.Raised, " spent ", l.Spent, " left ", l.Left)
}

func (d *reviewDevice) weeksBegin(ctx context.Context, day settings.WeekStart) {
	d.t.Helper()
	_, err := settings.NewWithHost(d.host.Kernel, device.New(d.app, device.Options{})).SetWeekStart(ctx, day)
	d.must("another first day of the week", err)
}

func (d *reviewDevice) raise(ctx context.Context, id string, minor int64) {
	d.t.Helper()
	form, err := d.host.Budgets.Form(ctx, id, reviewDay(0))
	d.must("form", err)
	_, err = d.host.Budgets.Raise(ctx, budgets.Raise{ID: id, Stamp: form.Stamp, Day: reviewDay(0), Amount: money.New(minor, "USD")})
	d.must("raise", err)
}

// One device lets the weeks begin on another day while the other one, offline, raises a weekly budget and adds one, in
// either order of coming back and with every answer. Then both have the same records, all budgets count by the
// new weeks, no week that was over differs, and money that was added is there when its side was kept.
func TestOtherWeeksOnOneDeviceAndBudgetsOnTheOther(t *testing.T) {
	for _, weeksFirst := range []bool{true, false} {
		for _, answer := range []settings.Resolution{settings.ResolveHere, settings.ResolveServer, settings.ResolveCombine} {
			t.Run(fmt.Sprint("weeks first ", weeksFirst, ", ", answer), func(t *testing.T) {
				t.Parallel()
				r2WithTimeout(t, 60*time.Second, func(ctx context.Context) { weeksAndBudgets(t, ctx, weeksFirst, answer) })
			})
		}
	}
}

func weeksAndBudgets(t *testing.T, ctx context.Context, weeksFirst bool, answer settings.Resolution) {
	devs := reviewCluster(t, ctx, fmt.Sprint("weeks", weeksFirst, answer), seedReviewHousehold(t, 10, 0))
	a, b := devs[0], devs[1]
	weekly := a.addWeekly(ctx, "old", "c1", reviewDay(40))
	reviewSettleAll(ctx, a, b)
	before := map[int]string{}
	for back := 8; back <= 36; back += 7 {
		before[back] = b.week(ctx, weekly, reviewDay(back))
	}

	a.weeksBegin(ctx, settings.WeekMonday)
	b.raise(ctx, weekly, 25_00)
	added := b.addWeekly(ctx, "new", "c2", reviewDay(0))
	first, second := a, b
	if !weeksFirst {
		first, second = b, a
	}
	if st := first.sync(ctx); st != settings.SyncDone {
		t.Fatalf("the first device: %s", st)
	}
	if second.sync(ctx) == settings.SyncConflict {
		conflict, err := second.syncer.Conflict(ctx)
		second.must("conflict", err)
		second.must("answer", second.syncer.Resolve(ctx, conflict.ID, answer))
	}
	reviewSettleAll(ctx, a, b)
	assertReviewSame(t, a, b)

	for name, d := range map[string]*reviewDevice{"a": a, "b": b} {
		p, err := kernel.Query(ctx, d.host.Kernel, func(r kernel.Reader) (prefs.Prefs, error) { return kernelread.Preferences(r) })
		d.must("preferences", err)
		for _, budget := range d.data().Budgets {
			if budgeting.OtherGrid(budget, kernelread.Grid(p)) {
				t.Errorf("%s: %s counts by %v, and the household by %s", name, budget.ID, budget.GridHistory, p.WeekStart)
			}
			if budget.ID == added {
				if start, _ := budgeting.RangeOn(budget, reviewDay(0), p.WeekStartWeekday(), p.PayAnchor()); start.Weekday() != p.WeekStartWeekday() && start.Day() != 1 {
					t.Errorf("%s: the new budget began on %s %s", name, start.Weekday(), start.Format(time.DateOnly))
				}
			}
			if raised := budget.PeriodBoosts[budgeting.KeyOn(budget, reviewDay(0), p.WeekStartWeekday(), p.PayAnchor())]; budget.ID == weekly && raised != 25_00 && len(budget.PeriodBoosts) > 0 {
				t.Errorf("%s: this week was raised, and has %v", name, budget.PeriodBoosts)
			}
		}
		for back, was := range before {
			if is := d.week(ctx, weekly, reviewDay(back)); is != was {
				t.Errorf("%s: the week %d days ago was\n%s\nand is\n%s", name, back, was, is)
			}
		}
	}
}

func (d *reviewDevice) addWeekly(ctx context.Context, id, category string, day time.Time) string {
	d.t.Helper()
	_, err := d.host.Budgets.Add(ctx, budgets.Draft{ID: id, Name: "Weekly " + id, OwnerID: budgets.Shared, CategoryIDs: []string{category}, Period: budgets.Weekly, Amount: money.New(100_00, "USD"), Day: day})
	d.must("add "+id, err)
	return id
}
