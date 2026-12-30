// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// rhythmStep is what a person does with a budget on one device.
type rhythmStep struct {
	period budgets.Period
	minor  int64
	name   string // a new name, or empty
	next   bool   // on the page of the next month
}

// rhythms does what a person did with the budget bc1, and returns the last receipt.
func (d *reviewDevice) rhythms(ctx context.Context, steps []rhythmStep) kernel.Receipt {
	d.t.Helper()
	var last kernel.Receipt
	for _, step := range steps {
		at := reviewDay(0)
		if step.next {
			at = dateutil.AddMonths(dateutil.MonthStart(at), 1)
		}
		form, err := d.host.Budgets.Form(ctx, "bc1", at)
		d.must("form", err)
		form.Draft.Period, form.Draft.Amount, form.Draft.Day = step.period, money.New(step.minor, "USD"), at
		if step.name != "" {
			form.Draft.Name = step.name
		}
		last, err = d.host.Budgets.Edit(ctx, budgets.Edit{Draft: form.Draft, Stamp: form.Stamp})
		d.must("another rhythm", err)
	}
	return last
}

// planned is the budget bc1 as it is stored, without its name, which may come from the other device.
func (d *reviewDevice) planned(ctx context.Context) domain.Budget {
	d.t.Helper()
	b, err := kernel.Query(ctx, d.host.Kernel, func(r kernel.Reader) (domain.Budget, error) { return kernel.Require(r, kernel.Budgets, "bc1") })
	d.must("read the budget", err)
	b.Name = ""
	return b
}

// Two devices change how often one budget starts again while they are offline. The second one to come back is asked
// a question, and whatever the answer is, both have the rhythm, the amounts and the first day of one of the two
// changes, and never the rhythm of one with the amounts of the other. An Undo afterwards takes the change back
// whole or is refused.
func TestTwoRhythmsFromTwoDevicesAreNeverMixed(t *testing.T) {
	weekly, quarterly := []rhythmStep{{period: budgets.Weekly, minor: 25_00}}, []rhythmStep{{period: budgets.Quarterly, minor: 900_00}}
	for name, c := range map[string]struct{ a, b []rhythmStep }{
		"two rhythms":              {weekly, quarterly},
		"a rhythm and an amount":   {weekly, []rhythmStep{{period: budgets.Monthly, minor: 730_00}}},
		"an amount and a rhythm":   {[]rhythmStep{{period: budgets.Monthly, minor: 730_00}}, quarterly},
		"with a new name":          {[]rhythmStep{{period: budgets.Yearly, minor: 9000_00, name: "Transit"}}, weekly},
		"several, and next month":  {[]rhythmStep{{period: budgets.Weekly, minor: 25_00}, {period: budgets.Quarterly, minor: 300_00, next: true}}, []rhythmStep{{period: budgets.EveryTwoWeeks, minor: 55_00, next: true}}},
		"the same with one amount": {weekly, []rhythmStep{{period: budgets.Weekly, minor: 35_00}}},
	} {
		for _, answer := range []settings.Resolution{settings.ResolveHere, settings.ResolveServer, settings.ResolveCombine} {
			t.Run(fmt.Sprint(name, ", ", answer), func(t *testing.T) {
				r2WithTimeout(t, 60*time.Second, func(ctx context.Context) { twoRhythms(t, ctx, c.a, c.b, answer) })
			})
		}
	}
}

func twoRhythms(t *testing.T, ctx context.Context, first, second []rhythmStep, answer settings.Resolution) {
	devs := reviewCluster(t, ctx, "rhythm", seedReviewHousehold(t, 10, 0))
	a, b := devs[0], devs[1]
	was := a.planned(ctx)
	undoA, undoB := a.rhythms(ctx, first), b.rhythms(ctx, second)
	ofA, ofB := a.planned(ctx), b.planned(ctx)
	if reflect.DeepEqual(ofA, ofB) || reflect.DeepEqual(ofA, was) || reflect.DeepEqual(ofB, was) {
		t.Fatalf("the devices did not change the budget in two ways:\n%+v\n%+v", ofA, ofB)
	}
	if st := a.sync(ctx); st != settings.SyncDone {
		t.Fatalf("the first device: %s", st)
	}
	if st := b.sync(ctx); st != settings.SyncConflict {
		t.Fatalf("the second device: %s, want a question", st)
	}
	if is := b.planned(ctx); !reflect.DeepEqual(is, ofB) {
		t.Fatalf("before the answer the second device has\n%+v\nand had\n%+v", is, ofB)
	}
	conflict, err := b.syncer.Conflict(ctx)
	b.must("conflict", err)
	b.must("answer", b.syncer.Resolve(ctx, conflict.ID, answer))
	reviewSettleAll(ctx, a, b)
	assertReviewSame(t, a, b)
	kept, undone := b.planned(ctx), 0
	switch {
	case reflect.DeepEqual(kept, ofA) && answer != settings.ResolveHere:
	case reflect.DeepEqual(kept, ofB) && answer != settings.ResolveServer:
	default:
		t.Fatalf("after %s the budget is\n%+v\nthe first device had\n%+v\nand the second\n%+v", answer, kept, ofA, ofB)
	}
	for _, undo := range []struct {
		on      *reviewDevice
		receipt kernel.Receipt
	}{{a, undoA}, {b, undoB}} {
		before := undo.on.planned(ctx)
		_, err := undo.on.host.Kernel.Undo(ctx, undo.receipt)
		if is := undo.on.planned(ctx); err != nil && !reflect.DeepEqual(is, before) {
			t.Errorf("a refused Undo (%v) left\n%+v\nof\n%+v", err, is, before)
		} else if err == nil && len(first)+len(second) == 2 && !reflect.DeepEqual(is, was) {
			t.Errorf("Undo left\n%+v\nand before the change it was\n%+v", is, was)
		} else if err == nil {
			undone++
		}
		reviewSettleAll(ctx, a, b)
		assertReviewSame(t, a, b)
	}
	if undone == 0 {
		t.Error("the change that was kept cannot be undone on its own device")
	}
}
