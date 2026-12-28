// SPDX-License-Identifier: MIT

package routines_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/routines"
)

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// disk is the device that the windows share.
type disk struct {
	values map[string]string
	fails  error // of the next writes
	writes int
}

func (d *disk) Read(_ context.Context, names, prefixes []string) (keep.Contents, error) {
	out := keep.Contents{Values: map[string]string{}, Errors: map[string]error{}, Source: maps.Clone(d.values)}
	for name, value := range d.values {
		if slices.Contains(names, name) || slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
			out.Values[name] = value
		}
	}
	return out, nil
}

func (d *disk) Write(_ context.Context, values, expected map[string]string) error {
	if d.fails != nil {
		return d.fails
	}
	for name, want := range expected {
		if d.values[name] != want {
			return keep.ErrChanged
		}
	}
	d.writes++
	for name, value := range values {
		if d.values[name] = value; value == "" {
			delete(d.values, name)
		}
	}
	return nil
}

func (d *disk) Repair(context.Context, map[string]string, keep.Contents, []string) error {
	return errors.New("nothing here is damaged")
}

// computer has a clock, a device and the windows on it. Everything on it runs in the test's own goroutine.
type computer struct {
	disk    *disk
	now     time.Time
	timers  []*timer
	taken   map[string]bool // what a window is at work on
	service *service
	files   kernel.Files                  // optional file store shared across windows
	older   func() (more bool, err error) // stores a file of an early version anew
}

// service is the AI service that the windows can reach.
type service struct {
	state   aidesk.State
	address string
	asked   int
	during  func() // happens while the answer is on its way
}

func (s *service) Connection(context.Context) (aidesk.Connection, error) {
	return aidesk.Connection{State: s.state, Name: "AI", Address: s.address, Model: "small", Price: &aidesk.Price{In: 1, Out: 1}}, nil
}

func (s *service) Ask(context.Context, aidesk.Talk, func(string)) (aidesk.Answer, error) {
	s.asked++
	if s.during != nil {
		s.during()
	}
	return aidesk.Answer{Text: "All is well.", Counted: true, In: 1, Out: 1}, nil
}

// The helpers do no single jobs.
func (s *service) Terms(context.Context, aidesk.Job) (aidesk.Terms, error) {
	return aidesk.Terms{}, nil
}

func (s *service) Send(context.Context, aidesk.Job) (aidesk.Reply, error) { return aidesk.Reply{}, nil }

type timer struct {
	at time.Time
	do func()
}

// evening is a time at which it is the next day already in UTC.
var evening = time.Date(2026, 3, 9, 21, 0, 0, 0, time.FixedZone("here", -5*60*60))

func newComputer() *computer {
	return &computer{disk: &disk{values: map[string]string{}}, now: evening, taken: map[string]bool{}, service: &service{state: aidesk.Ready, address: "https://ai.example/v1"}}
}

func (c *computer) after(wait time.Duration, do func()) func() {
	next := &timer{c.now.Add(wait), do}
	c.timers = append(c.timers, next)
	return func() { c.timers = slices.DeleteFunc(c.timers, func(t *timer) bool { return t == next }) }
}

// pass lets time go by, with everything that is planned in it.
func (c *computer) pass(wait time.Duration) {
	for end := c.now.Add(wait); ; {
		slices.SortStableFunc(c.timers, func(a, b *timer) int { return a.at.Compare(b.at) })
		if len(c.timers) == 0 || c.timers[0].at.After(end) {
			c.now = end
			return
		}
		next := c.timers[0]
		c.timers = c.timers[1:]
		if next.at.After(c.now) {
			c.now = next.at
		}
		next.do()
	}
}

// sleep lets time go by while the computer is off.
func (c *computer) sleep(wait time.Duration) {
	c.now = c.now.Add(wait)
	c.pass(3 * time.Minute)
}

type window struct {
	*computer
	app    *appstate.App
	home   *device.Device
	keeper *keep.Keeper
	host   *apphost.Host
	own    *routines.Routines
	copies *copies
	locked bool
	alone  error // when the browser does not say whether another window is at work
	raised []notifications.Raised
	days   []string // on which the pages were told of a new day, with how many payments there were
	// unsynced and wait are what sync says.
	unsynced bool
	asked    int // how often
	wait     time.Duration
	noted    func() // happens once, after a helper noted that it asks and before that is on the device
	errand   func() // happens once, while the app is at its own work
}

// keep is routines.Routines.Keep, with what the test does before it.
func (w *window) keep(ctx context.Context) error {
	if noted := w.noted; noted != nil && len(w.app.Conversations()) > 0 {
		w.noted = nil
		noted()
	}
	return w.own.Keep(ctx)
}

// window opens the app on the computer.
func (c *computer) window(t *testing.T) *window {
	t.Helper()
	w := c.closed(t)
	w.open(t)
	return w
}

// closed is a window that has not opened the household yet.
func (c *computer) closed(t *testing.T) *window {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	t.Cleanup(func() { _ = app.Store().Close() })
	now := func() time.Time { return c.now }
	app.SetClock(now)
	w := &window{computer: c, app: app, copies: &copies{}}
	words := i18n.DefaultBundle()
	place := keep.NewPlace(c.disk, nil)
	w.keeper = keep.New(place, keep.Options{After: c.after, Now: now, Again: func(context.Context) { w.own.Look() }})
	w.own = routines.New(routines.Options{
		TendFiles: func(ctx context.Context) (bool, error) { return w.home.TendFiles(ctx) },
		SealOlder: func(context.Context) (bool, error) {
			if c.older == nil {
				return false, nil
			}
			return c.older()
		},
		Saving: w.keeper, Locked: func() bool { return w.locked },
		Translate: func(key string, args ...any) string { return words.T(i18n.English, key, args...) },
		Errands: func(ctx context.Context) error {
			if errand := w.errand; errand != nil {
				w.errand = nil
				errand()
			}
			return apphost.Automations(w.app, w.host).DoErrands(ctx)
		},
		Alone: func(_ context.Context, name string, do func()) error {
			if w.alone != nil {
				return w.alone
			}
			if c.taken[name] {
				t.Error("two windows are at work at once")
			}
			c.taken[name] = true
			defer func() { c.taken[name] = false }()
			do()
			return nil
		},
		Copies:   w.copies,
		Unsynced: func() (bool, time.Duration) { w.asked++; return w.unsynced, w.wait },
		NewDay:   func() { w.days = append(w.days, fmt.Sprint(c.now.Format("Jan 2"), ", ", len(w.rows()))) },
		Raised:   func(_ context.Context, raised notifications.Raised) { w.raised = append(w.raised, raised) },
		After:    func(wait time.Duration, do func()) { c.after(wait, do) },
	})
	observers := []kernel.Observer{w.keeper, w.own}
	kept := device.Options{Drawer: place, Observers: observers}
	if c.files != nil {
		kept.Files = c.files
	}
	w.home = device.New(app, kept)
	w.copies.home = w.home
	opts := apphost.Options{Observers: observers, Settings: w.home, AI: c.service, Keep: w.keep}
	if c.files != nil {
		opts.Files, opts.Save = c.files, w.keeper.Save
	}
	w.host, err = apphost.New(app, opts)
	ok(t, err)
	return w
}

func (w *window) open(t *testing.T) {
	t.Helper()
	_, err := w.keeper.Open(t.Context(), w.home)
	ok(t, err)
	w.own.Start(w.host)
	w.look()
}

// look saves every few seconds what no command has made, as browserdisk.Attach does.
func (w *window) look() {
	w.after(10*time.Second, func() {
		if w.keeper.Status().State == settings.SavingQuiet {
			_ = w.keeper.Save(context.Background())
		}
		w.look()
	})
}

// close closes every window, saved or not.
func (c *computer) close() { c.timers = nil }

func (w *window) rows() []string {
	var out []string
	for _, row := range w.app.Transactions() {
		out = append(out, row.Desc)
	}
	slices.Sort(out)
	return out
}

// notes are the messages of the app about its own work.
func (w *window) notes(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, tab := range []notifications.Tab{notifications.NeedsYou, notifications.Watching} {
		page, err := w.host.Notifications.Page(t.Context(), notifications.Lens{Tab: tab})
		ok(t, err)
		for _, entry := range page.Entries {
			for _, alert := range entry.Alerts {
				if strings.HasPrefix(alert.ID, "routine:") {
					out = append(out, alert.Title.String()+" | "+alert.Body.String())
				}
			}
		}
	}
	return out
}

func (w *window) history(t *testing.T) []auditlog.Entry {
	t.Helper()
	entries, err := kernel.Query(t.Context(), w.host.Kernel, func(r kernel.Reader) ([]auditlog.Entry, error) { return kernel.List(r, kernel.History) })
	ok(t, err)
	return entries
}

// TestTwoWindowsVisitWithoutStoppingSaving opens two windows at once with a due paycheck and runs
// dashboard and notifications visits through Routines.Visit in both. Both windows finish quiet and the
// paycheck is booked once per due date.
func TestTwoWindowsVisitWithoutStoppingSaving(t *testing.T) {
	c := newComputer()
	first := c.window(t)
	first.household(t)
	first.bill(t, "paycheck", "checking", time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC))
	ok(t, first.keeper.Save(t.Context()))
	c.close()

	c.now = c.now.AddDate(0, 2, 0)
	one, two := c.window(t), c.window(t)
	ctx := t.Context()
	if _, err := one.own.Visit(ctx, one.host.Dashboard.Visit); err != nil {
		t.Fatalf("first dashboard visit: %v", err)
	}
	if _, err := two.own.Visit(ctx, two.host.Dashboard.Visit); err != nil {
		t.Fatalf("second dashboard visit: %v", err)
	}
	if _, err := one.own.Visit(ctx, func(ctx context.Context) (kernel.Receipt, error) { return one.host.Notifications.Visit(ctx) }); err != nil {
		t.Fatalf("first notifications visit: %v", err)
	}
	if _, err := two.own.Visit(ctx, func(ctx context.Context) (kernel.Receipt, error) { return two.host.Notifications.Visit(ctx) }); err != nil {
		t.Fatalf("second notifications visit: %v", err)
	}
	c.pass(5 * time.Second)

	for i, w := range []*window{one, two} {
		if got := w.keeper.Status().State; got != settings.SavingQuiet {
			t.Errorf("window %d saving state = %v, want %v", i+1, got, settings.SavingQuiet)
		}
		byDay := map[string]int{}
		for _, txn := range w.app.Transactions() {
			if txn.Desc == "paycheck" || txn.Payee == "paycheck" {
				byDay[txn.Date.Format(time.DateOnly)]++
			}
		}
		if len(byDay) == 0 {
			t.Errorf("window %d has no booked paycheck (rows: %v)", i+1, w.rows())
		}
		for day, n := range byDay {
			if n != 1 {
				t.Errorf("window %d has %d paychecks on %s, want 1", i+1, n, day)
			}
		}
	}
}
