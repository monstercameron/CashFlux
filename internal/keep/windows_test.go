// SPDX-License-Identifier: MIT

package keep_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// A window that follows treats what the other one did like any other change: a form that is open on a
// record which changed says so, and undo takes back only what is still as it was left.
func TestEditingAndUndoInAWindowThatFollowed(t *testing.T) {
	d := newDisk()
	windows := [2]*window{open(t, d), open(t, d)}
	var area [2]*apphost.Host
	for i, w := range windows {
		host, err := apphost.New(w.app, apphost.Options{Observers: []kernel.Observer{w.Keeper}})
		ok(t, err)
		area[i] = host
	}
	pass := func(from, to int) {
		t.Helper()
		windows[from].clock.ring(t)
		ok(t, windows[to].Elsewhere(t.Context()))
	}
	row := func(window int, id string) events.Row {
		t.Helper()
		page, err := area[window].Events.Page(t.Context())
		ok(t, err)
		for _, each := range page.Events {
			if each.ID == id {
				return each
			}
		}
		t.Fatalf("window %d does not show %s", window, id)
		return events.Row{}
	}
	rename := func(window int, opened events.Row, name string) (kernel.Receipt, error) {
		opened.Name = name
		saved, err := area[window].Events.Edit(t.Context(), events.Edit{Draft: opened.Draft, Stamp: opened.Stamp})
		return saved.Receipt, err
	}
	for _, id := range []string{"trip", "kitchen", "garden"} {
		_, err := area[0].Events.Add(t.Context(), events.Draft{ID: id, Name: id, FirstDay: time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)})
		ok(t, err)
	}
	pass(0, 1)

	trip, kitchen := row(1, "trip"), row(1, "kitchen") // two forms are open here
	mineTrip, err := rename(1, trip, "Trip in window two")
	ok(t, err)
	mineKitchen, err := rename(1, kitchen, "Kitchen in window two")
	ok(t, err)
	pass(1, 0)

	trip = row(1, "trip")
	before := row(1, "garden")
	_, err = rename(0, row(0, "trip"), "Trip in window one")
	ok(t, err)
	pass(0, 1)
	if got := row(1, "trip").Name; got != "Trip in window one" {
		t.Errorf("the window that followed shows %q", got)
	}

	if _, err := rename(1, trip, "Too late"); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a form on a record that changed elsewhere: %v", err)
	}
	if _, err := area[1].Kernel.Undo(t.Context(), mineTrip); err == nil {
		t.Error("undo takes back what the other window wrote")
	}
	if got := row(1, "trip").Name; got != "Trip in window one" {
		t.Errorf("the trip is now %q", got)
	}
	if _, err := area[1].Kernel.Undo(t.Context(), mineKitchen); err != nil {
		t.Errorf("undo of what nobody else touched: %v", err)
	}
	_, err = rename(1, before, "Garden again") // its form was open before the window followed
	ok(t, err)
	pass(1, 0)
	if got := row(0, "garden").Name; got != "Garden again" {
		t.Errorf("the first window shows %q", got)
	}
}

// Two windows are open over midnight, and both book by themselves what is due then. Whoever is second
// takes over what the first one saved and looks again, so nothing is booked twice and no window stops.
func TestTheAppsOwnWorkInTwoWindows(t *testing.T) {
	d := newDisk()
	first := open(t, d)
	due := dateutil.CalendarDayUTC(first.app.ClockNow()) // the day here, which is another one in UTC every evening
	account := domain.Account{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(100000, "USD")}
	ok(t, first.app.PutAccount(account))
	ok(t, first.app.PutRecurring(domain.Recurring{ID: "gym", Label: "Gym", Amount: money.New(-4000, "USD"), Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "checking", Autopost: true}))
	ok(t, first.Save(t.Context()))

	windows := [2]*window{first, open(t, d)}
	var area [2]*apphost.Host
	asked := 0
	for i, w := range windows {
		host, err := apphost.New(w.app, apphost.Options{Observers: []kernel.Observer{w.Keeper}})
		ok(t, err)
		area[i] = host
		w.again = func(ctx context.Context) {
			asked++
			_, err := host.Recurring.PostDue(ctx)
			ok(t, err)
		}
	}
	for i := range windows {
		posted, err := area[i].Recurring.PostDue(t.Context())
		ok(t, err)
		if posted.Count != 1 {
			t.Fatalf("window %d books %d payments", i, posted.Count)
		}
	}
	ok(t, windows[0].Save(t.Context()))
	ok(t, windows[1].Save(t.Context()))
	windows[1].is(t, settings.SavingStatus{Copied: true})
	windows[1].clock.ring(t) // it does its own work again, and finds it done
	ok(t, windows[0].Elsewhere(t.Context()))
	for i, w := range windows {
		if rows := w.app.Transactions(); len(rows) != 1 || w.Status().State != settings.SavingQuiet {
			t.Errorf("window %d shows %d payments and says %+v", i, len(rows), w.Status())
		}
	}
	if asked != 1 {
		t.Errorf("the work is done again %d times", asked)
	}

	// A change of the person is among them: now only the person can give it up.
	ok(t, windows[0].app.PutRecurring(domain.Recurring{ID: "rent", Label: "Rent", Amount: money.New(-90000, "USD"), Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "checking", Autopost: true}))
	ok(t, windows[0].Save(t.Context()))
	ok(t, windows[1].Elsewhere(t.Context()))
	for i := range windows {
		_, err := area[i].Recurring.PostDue(t.Context())
		ok(t, err)
	}
	_, err := area[1].Events.Add(t.Context(), events.Draft{ID: "trip", Name: "Trip", FirstDay: due})
	ok(t, err)
	ok(t, windows[0].Save(t.Context()))
	if err := windows[1].Save(t.Context()); !errors.Is(err, keep.ErrUnsaved) || windows[1].Status().State != settings.SavingStopped {
		t.Errorf("a change of the person is given up: %v, %+v", err, windows[1].Status())
	}
	if rows := windows[0].app.Transactions(); len(rows) != 2 {
		t.Errorf("%d payments, want 2", len(rows))
	}
}

// late is a household in which somebody changes something right after another state was shown, before the
// Keeper has noted it.
type late struct {
	keep.Household
	change func() // runs once
}

func (l *late) after(err error) error {
	if run := l.change; err == nil && run != nil {
		l.change = nil
		run()
	}
	return err
}

func (l *late) Enter(ctx context.Context, dataset []byte) error {
	return l.after(l.Household.Enter(ctx, dataset))
}

func (l *late) Follow(ctx context.Context, dataset []byte) (bool, error) {
	again, err := l.Household.Follow(ctx, dataset)
	return again, l.after(err)
}

func (l *late) Hand(ctx context.Context, write func([]byte) error) error {
	return l.after(l.Household.Hand(ctx, write))
}

func TestAChangeRightAfterAnotherStateIsShownIsSaved(t *testing.T) {
	for name, show := range map[string]func(t *testing.T, d *disk, other, w *window, home *late){
		"it opens": func(t *testing.T, _ *disk, _, w *window, home *late) {
			_, err := w.Open(t.Context(), home)
			ok(t, err)
		},
		"it follows": func(t *testing.T, _ *disk, other, w *window, home *late) {
			run := home.change
			home.change = nil
			_, err := w.Open(t.Context(), home)
			ok(t, err)
			other.change(t, "two")
			ok(t, other.Save(t.Context()))
			home.change = run
			ok(t, w.Elsewhere(t.Context()))
		},
		// The command plans no save of its own, because one is planned for the next try.
		"it follows after it could not read": func(t *testing.T, d *disk, other, w *window, home *late) {
			run := home.change
			home.change = nil
			_, err := w.Open(t.Context(), home)
			ok(t, err)
			other.change(t, "two")
			ok(t, other.Save(t.Context()))
			d.unread = errDamaged
			if w.Elsewhere(t.Context()) == nil {
				t.Fatal("it reads")
			}
			w.clock.planned = nil
			d.unread, home.change = nil, run
			ok(t, w.Elsewhere(t.Context()))
		},
		"it opens what is saved": func(t *testing.T, _ *disk, other, w *window, home *late) {
			run := home.change
			home.change = nil
			_, err := w.Open(t.Context(), home)
			ok(t, err)
			other.change(t, "two")
			ok(t, other.Save(t.Context()))
			w.change(t, "given up")
			if w.Save(t.Context()) == nil {
				t.Fatal("it saves")
			}
			home.change = run
			ok(t, w.OpenSaved(t.Context(), true))
		},
		"it starts over": func(t *testing.T, d *disk, _, w *window, home *late) {
			d.damaged[saved.DatasetKey], d.damaged[saved.BackupKey] = true, true
			if _, err := w.Open(t.Context(), home); err == nil {
				t.Fatal("it opens")
			}
			ok(t, w.StartOver(t.Context()))
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			other := open(t, d)
			other.change(t, "one")
			ok(t, other.Save(t.Context()))
			w := closed(t, d)
			show(t, d, other, w, &late{Household: w.home, change: func() { w.change(t, "late") }})
			if now := w.Status(); now.State != settings.SavingQuiet || now.Unsaved != 1 || now.Copied {
				t.Errorf("Status = %+v", now)
			}
			if !w.Leave() {
				t.Error("the window may close without a warning")
			}
			ok(t, w.Save(t.Context()))
			seen, err := w.place.Read(t.Context())
			ok(t, err)
			if !strings.Contains(string(seen.Dataset), `"late"`) {
				t.Error("the change is not on the device")
			}
		})
	}
}
