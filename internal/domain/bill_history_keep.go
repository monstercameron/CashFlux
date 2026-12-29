// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// Dealing is what became of a due day of a bill.
type Dealing int

// The three things that can have become of a due day.
const (
	DueOpen Dealing = iota
	DuePaid
	DueSkipped
)

// farthest is how many months after today a payment in advance is looked for.
const farthest = 36

// KeepHistory returns the bill after a change, with what it was until then in its history. It is the one function that
// writes there, for every kind of change: another price, rhythm, due day, category or account, a pause, a cancellation,
// a skipped due day. before is the bill as it was, both with their CancelledOn, and nothing for a new bill. became says
// what is known of a due day. Something that changes nothing about the bill, such as a payment, leaves no version. See
// Record in formal/budgets/BillFund.tla.
func (r Recurring) KeepHistory(before Recurring, today time.Time, became func(due time.Time) (Dealing, error)) (Recurring, error) {
	today = dateutil.CalendarDayUTC(today)
	// The command can have moved the categories in the list, or asked this function already.
	history := BillVersions(before.History)
	if len(r.History) >= len(history) {
		history = r.History[:len(history)]
	}
	if ended := before.ended(); len(ended) > len(before.History) {
		history = append(slices.Clip(history), ended[len(ended)-1])
	}
	began := history.begin(len(history))
	if len(history) == 0 {
		began = dateutil.CalendarDayUTC(before.CreatedAt)
	}
	change := billChange{was: before.version(), is: r.version(), before: before.byDay(), after: r.byDay(), today: today, became: became}
	if before.ID == "" {
		change.was, began = BillVersion{}, today
	}
	entry, lost, older, err := change.close(history)
	if err != nil {
		return r, err
	}
	first, err := change.firstDue(append(slices.Clip(history), entry))
	if err != nil {
		return r, err
	}
	r.History, r.FirstDue = history, before.FirstDue
	if len(history) == 0 {
		r.History = nil
	}
	same := change.was.sameAs(change.is) && !lost && (first.IsZero() || change.was.Has(first))
	if same && !older {
		return r, nil
	}
	r.FirstDue = first
	if entry.Full, err = change.paidBefore(first, append(slices.Clip(history), entry)); err != nil {
		return r, err
	}
	n, owns := len(history), !entry.Through.IsZero() || len(entry.LetGo) > 0 || len(entry.Full) > 0
	// A stopped bill without a history is one from before there was any, so one that has been written down keeps an entry.
	bare := r.Smooths() && !change.is.Spread || before.ID != "" && change.is.Stopped
	switch {
	case owns || began.Before(today) || bare && n == 0:
		r.History = append(slices.Clip(history), entry)
	case bare && n == 1:
	case n > 0 && history[n-1].holdsAgain(change.is, first): // taken back on the same day
		r.History, r.FirstDue = nil, time.Time{}
		if n > 1 {
			r.History = slices.Clip(history[:n-1])
		}
		if change.is.Spread {
			r.FirstDue = first
		}
	}
	return r, nil
}

func (r Recurring) byDay() Recurring {
	if !r.NextDue.IsZero() { // older versions stored a time with it
		r.NextDue = dateutil.CalendarDayUTC(r.NextDue)
	}
	return r
}

// sameAs reports whether two versions are the same for a budget, apart from their due days.
func (v BillVersion) sameAs(w BillVersion) bool {
	return v.Stopped == w.Stopped && v.Spread == w.Spread && v.CategoryID == w.CategoryID && v.AccountID == w.AccountID &&
		(!v.Spread || v.Amount == w.Amount && v.Cadence == w.Cadence)
}

// holdsAgain reports whether a version that ended yesterday, and settled no due day, is what the bill is now.
func (v BillVersion) holdsAgain(is BillVersion, first time.Time) bool {
	return v.sameAs(is) && v.Through.IsZero() && len(v.LetGo) == 0 && len(v.Full) == 0 && (!v.Spread || v.First.Equal(first))
}

// billChange is one change of a bill.
type billChange struct {
	was, is       BillVersion
	before, after Recurring
	today         time.Time
	became        func(due time.Time) (Dealing, error)
}

// waits reports whether somebody still has to pay a due day after the change that is open now.
func (c billChange) waits(due time.Time) (bool, Dealing, error) {
	state, err := c.became(due)
	return state == DueOpen && c.after.RemovedOn.IsZero() && !due.Before(c.after.NextDue) && len(c.after.DueDates(due, due)) > 0, state, err
}

// came reports whether a due day is one of the version that the change ends, and not of the next one.
func (c billChange) came(due time.Time) bool {
	return due.Before(c.today) || due.Equal(c.today) && !c.is.Spread
}

// close returns the version that the change ends. lost says that one of its due days is not to be paid any more, and
// older that this is so for one that counted to a version before it.
func (c billChange) close(history BillVersions) (entry BillVersion, lost, older bool, err error) {
	entry = c.was
	entry.Until = c.today.AddDate(0, 0, -1)
	next := c.before.NextDue
	if next.IsZero() {
		return entry, false, false, nil
	}
	// All due days before the next one are dealt with: something that let go of one ended the version then.
	if dues := c.was.Dues(next.AddDate(0, -c.was.Cadence.Months()-1, 0), next.AddDate(0, 0, -1)); len(dues) > 0 {
		entry.Through = dues[len(dues)-1]
	}
	until := slices.MaxFunc([]time.Time{next, c.today, c.after.NextDue}, time.Time.Compare)
	var rest []time.Time
	for _, due := range c.was.Dues(next, until.AddDate(0, farthest, 0)) {
		if _, older := history.OwnerOf(due); older || history.paidInFull(due) {
			continue
		}
		waits, state, err := c.waits(due)
		if err != nil {
			return entry, false, false, err
		}
		if state == DuePaid || waits && c.came(due) {
			entry.Through = due
		} else {
			rest = append(rest, due)
			lost = lost || !waits
		}
	}
	for _, due := range rest {
		if c.came(due) || due.Before(entry.Through) {
			entry.LetGo = append(entry.LetGo, due)
		}
	}
	// A due day that a version before this one has and that waits is not before the next one either.
	for i, v := range history {
		for _, due := range v.Dues(next, v.Through) {
			if at, owned := history.OwnerOf(due); !owned || at != i {
				continue
			}
			waits, state, err := c.waits(due)
			if err != nil {
				return entry, false, false, err
			}
			if state != DuePaid && !waits {
				entry.LetGo, older = append(entry.LetGo, due), true
			}
		}
	}
	return entry, lost, older, nil
}

// firstDue returns the first due day that the bill puts money aside for from now on: the first one from this month on
// that is open and counts to no version yet. It is zero when it puts nothing aside.
func (c billChange) firstDue(history BillVersions) (time.Time, error) {
	if !c.is.Spread || c.after.NextDue.IsZero() {
		return time.Time{}, nil
	}
	from := dateutil.MonthStart(c.today)
	if c.after.NextDue.After(from) {
		from = c.after.NextDue
	}
	last := from
	for _, due := range c.after.DueDates(from, from.AddDate(0, farthest, 0)) {
		last = due
		if _, owned := history.OwnerOf(due); owned {
			continue
		}
		if state, err := c.became(due); err != nil || state == DueOpen {
			return due, err
		}
	}
	return c.after.DueAfter(last), nil // everything that far ahead is paid
}

// paidBefore returns the due days from the first one on that are paid already, although no version put money aside for them.
func (c billChange) paidBefore(first time.Time, history BillVersions) ([]time.Time, error) {
	if first.IsZero() {
		return nil, nil
	}
	var out []time.Time
	for _, due := range c.after.DueDates(first, first.AddDate(0, farthest, 0)) {
		if _, owned := history.OwnerOf(due); owned || history.paidInFull(due) {
			continue
		}
		if state, err := c.became(due); err != nil {
			return nil, err
		} else if state == DuePaid {
			out = append(out, due)
		}
	}
	return out, nil
}
