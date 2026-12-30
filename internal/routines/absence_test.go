// SPDX-License-Identifier: MIT

package routines_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
)

// How sync stands when the app is opened.
const (
	syncOff     = "off"
	syncEarly   = "answers while the app waits"
	syncLate    = "does not answer in time"
	syncOffline = "offline"
	syncClosed  = "the app is closed while it waits"
	syncLost    = "the connection breaks while the app waits"
)

var syncs = []string{syncOff, syncEarly, syncLate, syncOffline, syncClosed, syncLost}

// again closes the app and opens it at nine on a day, and gives it time for its own work.
func (w *window) again(t *testing.T, on time.Time, sync string) *window {
	t.Helper()
	c := w.computer
	ok(t, w.keeper.Save(t.Context()))
	c.close()
	if nine := time.Date(on.Year(), on.Month(), on.Day(), 9, 0, 0, 0, c.now.Location()); nine.After(c.now) {
		c.now = nine
	}
	next := c.closed(t)
	switch sync {
	case syncOffline:
		next.unsynced = true
	case syncEarly, syncLate, syncClosed, syncLost:
		next.unsynced, next.wait = true, 5*time.Second
	}
	next.open(t)
	c.pass(3 * time.Second)
	switch sync {
	case syncEarly: // as websync does when it has caught up
		next.unsynced, next.wait = false, 0
		next.own.Look()
	case syncLost:
		next.wait = 0
	case syncClosed:
		if n := len(next.rows()); n != len(w.rows()) {
			t.Fatalf("something was done before the wait was over: %q", next.rows())
		}
		return next.again(t, on, syncLate)
	}
	c.pass(2 * time.Minute)
	return next
}

func (w *window) holds(t *testing.T, id string) int64 {
	t.Helper()
	balance, err := w.host.Accounts.Balance(t.Context(), id)
	ok(t, err)
	return balance.Now.Amount
}

// absence is a household whose app does everything that it can do by itself, and the plain sums of that.
type absence struct {
	bills []domain.Recurring
	// What the workflows move: for each due date, for a budget over its limit, and in April when there is more than
	// above in both accounts.
	due, over, april, above int64
	// keep is what spare money leaves in checking.
	keep int64
	last time.Time
}

func someAbsence(rng *rand.Rand) absence {
	h := absence{due: 1 + rng.Int64N(999), over: 1 + rng.Int64N(999), april: 1 + rng.Int64N(9999), above: 100000 + rng.Int64N(80000),
		keep: rng.Int64N(10000), last: date(20 + rng.IntN(31))}
	most := []int64{12000, 2000}[rng.IntN(2)] // small bills leave something to spare
	for i := range 1 + rng.IntN(4) {
		bill := domain.Recurring{ID: fmt.Sprint("bill ", i), Label: fmt.Sprint("bill ", i), Amount: usd(-1 - rng.Int64N(most)), NextDue: date(10 + rng.IntN(22)),
			AccountID: "checking", CategoryID: "fun", Autopost: true}
		bill.Cadence = []domain.RecurringCadence{domain.CadenceWeekly, domain.CadenceBiweekly, domain.CadenceMonthly}[rng.IntN(3)]
		if rng.IntN(5) == 0 { // nobody pays it, and it stays open
			bill.Autopost, bill.CategoryID = false, "dining"
		}
		h.bills = append(h.bills, bill)
	}
	return h
}

func (h absence) setUp(t *testing.T, w *window) {
	t.Helper()
	w.household(t)
	for _, bill := range h.bills {
		ok(t, w.app.PutRecurring(bill))
	}
	add := func(id string, start workflows.Start, formula string, minor int64) {
		t.Helper()
		amount := usd(minor)
		_, err := w.host.Workflows.Add(t.Context(), workflows.Draft{ID: id, Name: id, On: true, Start: start, Formula: formula,
			Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "checking", ToAccountID: "savings", Amount: &amount}}})
		ok(t, err)
	}
	add("due", workflows.Start{Kind: workflows.StartBillDue}, "", h.due)
	add("over", workflows.Start{Kind: workflows.StartBudgetExceeded}, "", h.over)
	add("april", workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Monthly, FirstDay: date(32)}, fmt.Sprintf("liquid_cash > %d.%02d", h.above/100, h.above%100), h.april)
	_, err := w.host.OldWorkflows.SetRoundUp(t.Context(), workflows.RoundUp{Enabled: true, FromAccountID: "checking", ToAccountID: "savings", Step: 1})
	ok(t, err)
	w.prefers(t, fmt.Sprintf(`{"roundUpEnabled":true,"roundUpFromAccountId":"checking","roundUpToAccountId":"savings","roundUpLastPeriod":"2026-03",`+
		`"sweepEnabled":true,"sweepFromAccountId":"checking","sweepToAccountId":"savings","sweepBufferMinor":%d,"sweepLastPeriod":"2026-03"}`, h.keep))
}

// comes returns the due dates of a bill until a day.
func comes(bill domain.Recurring, until time.Time) []time.Time {
	var out []time.Time
	first := bill.NextDue
	for n := 0; ; n++ {
		day := first.AddDate(0, 0, 7*n)
		switch bill.Cadence {
		case domain.CadenceBiweekly:
			day = first.AddDate(0, 0, 14*n)
		case domain.CadenceMonthly: // the 31st is the last day of a shorter month
			day = time.Date(first.Year(), first.Month()+time.Month(n), 1, 0, 0, 0, 0, first.Location())
			day = day.AddDate(0, 0, min(first.Day(), day.AddDate(0, 1, -1).Day())-1)
		}
		if day.After(until) {
			return out
		}
		out = append(out, day)
	}
}

// stays is what the bills still take out of checking in the ninety days after one, on which its own bills are booked, and
// what the workflow moves with each of them that is still to come.
// One that nobody pays is late once, however often it was due, and nothing comes in here.
func (h absence) stays(today time.Time) int64 {
	var out int64
	for _, bill := range h.bills {
		late := int64(0)
		for _, day := range comes(bill, today.AddDate(0, 0, 90)) {
			if day.After(today) {
				out += h.due
			}
			switch {
			case day.After(today), day.Equal(today) && !bill.Autopost:
				out -= bill.Amount.Amount
			case !bill.Autopost:
				late = -bill.Amount.Amount
			}
		}
		out += late
	}
	return out
}

// sums returns what checking holds after the app was opened on some days, how often a due date and a budget over its
// limit of $200.00 count, by plain addition.
func (h absence) sums(opened []time.Time) (checking int64, dues, overs int) {
	checking = 100000
	savings, change, swept, scheduled, rounded := int64(100000), map[time.Month]int64{}, false, false, false
	spent := map[time.Month]int64{}
	before := date(9)
	move := func(minor int64) { checking, savings = checking-minor, savings+minor }
	for _, today := range opened {
		for day := before.AddDate(0, 0, 1); !day.After(today); day = day.AddDate(0, 0, 1) {
			was := spent[day.Month()]
			for _, bill := range h.bills {
				if !slices.Contains(comes(bill, day), day) {
					continue
				}
				dues++
				move(h.due)
				if bill.Autopost {
					minor := -bill.Amount.Amount
					checking -= minor
					spent[day.Month()] += minor
					change[day.Month()] += (100 - minor%100) % 100
				}
			}
			if was <= 20000 && spent[day.Month()] > 20000 {
				overs++
				move(h.over)
			}
		}
		before = today
		if today.Month() != time.April {
			continue
		}
		if !scheduled {
			scheduled = true
			if checking+savings > h.above {
				move(h.april)
			}
		}
		// The change of March is moved right after, and that of April on the first of May.
		if stay := h.keep + h.stays(today) + change[time.March] + change[time.April]; !swept && checking > stay {
			swept = true
			move(checking - stay)
		}
		if !rounded {
			rounded = true
			move(change[time.March])
		}
	}
	return checking, dues, overs
}

// Whether somebody opens the app every day or once after an absence, and whatever sync does meanwhile: every due date
// and every budget over its limit counts, each once, what is moved is what the bills have left, and looking again finds
// nothing more to do.
func TestAnAbsenceChangesNothing(t *testing.T) {
	spared := 0
	for seed := range 8 { // 60 have passed
		rng := rand.New(rand.NewPCG(uint64(seed), 7))
		h := someAbsence(rng)
		var daily []time.Time
		for day := date(10); !day.After(h.last); day = day.AddDate(0, 0, 1) {
			daily = append(daily, day)
		}
		var counts [2][2]int
		for i, opened := range [][]time.Time{daily, {h.last}} {
			w := newComputer().window(t)
			h.setUp(t, w)
			sync := ""
			for _, day := range opened {
				sync = syncs[rng.IntN(len(syncs))]
				w = w.again(t, day, sync)
			}
			want, dues, overs := h.sums(opened)
			counts[i] = [2]int{dues, overs}
			if got := w.holds(t, "checking"); got != want {
				t.Fatalf("seed %d, opened %d times, sync %s: checking holds %d, want %d (%d due dates, %d times over)\n%+v\n%q", seed, len(opened), sync, got, want, dues, overs, h, w.rows())
			}
			if len(opened) == 1 && dues > 1 && !slices.ContainsFunc(w.notes(t), func(note string) bool { return strings.HasPrefix(note, fmt.Sprintf("“due” ran %d times", dues)) }) {
				t.Errorf("seed %d: nothing says that it ran %d times: %q", seed, dues, w.notes(t))
			}
			if slices.ContainsFunc(w.rows(), func(row string) bool { return strings.Contains(row, "sweep") }) {
				spared++
			}
			n := len(w.rows())
			if w = w.again(t, h.last, syncs[rng.IntN(len(syncs))]); len(w.rows()) != n {
				t.Errorf("seed %d: opened again it went on from %d to %d payments", seed, n, len(w.rows()))
			}
		}
		if counts[0] != counts[1] {
			t.Errorf("seed %d: the plain sums differ, %v", seed, counts)
		}
	}
	if spared < 3 {
		t.Errorf("only %d had something to spare", spared)
	}
}

// Another device was open first and has done all of it. What it sends while this one waits is not done again, and
// neither is what it sends when this one could not wait for it.
func TestWhatAnotherDeviceHasDoneIsNotDoneAgain(t *testing.T) {
	h := absence{due: 700, over: 300, april: 1234, above: 100000, keep: 40000, last: date(33), bills: []domain.Recurring{
		{ID: "rent", Label: "rent", Amount: usd(-50010), Cadence: domain.CadenceMonthly, NextDue: date(32), AccountID: "checking", CategoryID: "fun", Autopost: true},
		{ID: "gym", Label: "gym", Amount: usd(-1030), Cadence: domain.CadenceMonthly, NextDue: date(28), AccountID: "checking", CategoryID: "fun", Autopost: true}}}
	want, _, _ := h.sums([]time.Time{h.last})
	first := newComputer().window(t)
	h.setUp(t, first)
	before, err := first.app.ExportJSON()
	ok(t, err)
	first = first.again(t, h.last, syncOffline)
	after, err := first.app.ExportJSON()
	ok(t, err)

	second := newComputer().window(t)
	ok(t, second.app.ImportJSON(before))
	ok(t, second.keeper.Save(t.Context()))
	c := second.computer
	c.close()
	c.now = time.Date(h.last.Year(), h.last.Month(), h.last.Day(), 9, 30, 0, 0, c.now.Location())
	second = c.closed(t)
	second.unsynced, second.wait = true, 5*time.Second
	second.open(t)
	c.pass(3 * time.Second)
	if n := len(second.rows()); n != 0 {
		t.Fatalf("it did not wait: %q", second.rows())
	}
	ok(t, second.app.ImportJSON(after))
	second.unsynced, second.wait = false, 0
	second.own.Look()
	c.pass(2 * time.Minute)
	for name, w := range map[string]*window{"the first": first, "the second": second} {
		if got := w.holds(t, "checking"); got != want || !slices.Equal(w.rows(), first.rows()) {
			t.Errorf("%s holds %d, want %d; %q", name, got, want, w.rows())
		}
	}
}

// Midnight and the end of the month pass while the app waits. It does the work of the new day, once, and in its order.
func TestAMonthEndsWhileTheAppWaits(t *testing.T) {
	for _, sync := range []string{syncEarly, syncLate, syncLost} {
		h := absence{due: 700, over: 300, april: 1234, above: 100000, keep: 40000, bills: []domain.Recurring{
			{ID: "rent", Label: "rent", Amount: usd(-50010), Cadence: domain.CadenceMonthly, NextDue: date(32), AccountID: "checking", CategoryID: "fun", Autopost: true},
			{ID: "gym", Label: "gym", Amount: usd(-1030), Cadence: domain.CadenceMonthly, NextDue: date(31), AccountID: "checking", CategoryID: "fun", Autopost: true}}}
		w := newComputer().window(t)
		h.setUp(t, w)
		ok(t, w.keeper.Save(t.Context()))
		c := w.computer
		c.close()
		c.now = time.Date(2026, time.March, 31, 23, 59, 57, 0, c.now.Location())
		w = c.closed(t)
		w.unsynced, w.wait = true, 5*time.Second
		w.open(t)
		c.pass(4 * time.Second)
		if n := len(w.rows()); n != 0 {
			t.Fatalf("%s: it did not wait: %q", sync, w.rows())
		}
		switch sync {
		case syncEarly:
			w.unsynced, w.wait = false, 0
			w.own.Look()
		case syncLost:
			w.wait = 0
		}
		c.pass(3 * time.Minute)
		if want, _, _ := h.sums([]time.Time{date(32)}); w.holds(t, "checking") != want {
			t.Errorf("%s: checking holds %d, want %d; %q", sync, w.holds(t, "checking"), want, w.rows())
		}
	}
}
