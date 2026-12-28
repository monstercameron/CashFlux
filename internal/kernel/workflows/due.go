// SPDX-License-Identifier: MIT

package workflows

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// What is remembered about work that starts by itself. It is saved in one step with the work, so the
// app cannot stop between the two. Undoing the work leaves it alone, and what somebody took back is
// not done again by itself: the history leaves it out, see recorded.go of the kernel, and so does the
// receipt, see runDue.
const (
	// handledKey and the id of a workflow hold its last turn: the day it was planned for, a space and
	// the day it was carried out, because turns that were missed count as one. With the id of a bill
	// behind it, it is the last due date of that bill.
	handledKey = "workflow-handled:"
	// billsKey is the day from which due dates count for workflows that have none of their own, because an earlier
	// version saved them. That version kept the day here until which it had looked at bills that book themselves.
	billsKey = "workflow-bills"
)

// daysMoved is how far from its day in the rhythm the payment of a bill is looked for, when somebody moved it.
const daysMoved = 62

// mark is a named value to remember. Without a value the name is forgotten.
type mark struct{ name, value string }

func (e *engine) remember(name, value string) { e.marks = append(e.marks, mark{name, value}) }

// runDue carries out what is due, remembers it, and lets show look at it, all in one command. The
// receipt does not say what was remembered, because undoing a receipt takes back all it says.
func (s service) runDue(ctx context.Context, show func(*kernel.Tx, *engine) error) (kernel.Receipt, error) {
	receipt, err := s.do(ctx, "run-due", kernel.Automatic, func(tx *kernel.Tx) error {
		e := newEngine(tx, s.book)
		if err := due(tx, e); err != nil {
			return err
		}
		if err := e.note(); err != nil {
			return err
		}
		return show(tx, e)
	})
	receipt.Changes = slices.DeleteFunc(slices.Clone(receipt.Changes), isMark)
	return receipt, err
}

// note saves what to remember.
func (e *engine) note() error {
	for _, m := range e.marks {
		var err error
		if m.value == "" {
			err = kernel.ClearValue(e.tx, kernel.Values, m.name)
		} else {
			err = kernel.SetValue(e.tx, kernel.Values, m.name, m.value)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func isMark(change kernel.Change) bool {
	return change.ID == billsKey || strings.HasPrefix(change.ID, handledKey)
}

// due carries out the schedules whose day has come and the workflows that wait for a bill to be due.
func due(tx *kernel.Tx, e *engine) error {
	schedules, err := waiting(tx, workflow.TriggerScheduled)
	if err != nil {
		return err
	}
	for _, w := range schedules {
		if err := e.turn(w); err != nil {
			return err
		}
	}
	flows, err := waiting(tx, workflow.TriggerBillDue)
	if err != nil {
		return err
	}
	return e.bills(flows)
}

// turn carries out a schedule whose day has come and plans the next one in the same step. A
// schedule without a day gets its first one.
func (e *engine) turn(w workflow.Workflow) error {
	today := e.tx.Today()
	if !w.Trigger.NextRun.IsZero() && !w.Trigger.DueOn(today) {
		return nil
	}
	if err := e.goOn(&w); err != nil {
		return err
	}
	if w.Trigger.NextRun.IsZero() {
		w.Trigger = w.Trigger.Planned(today)
	}
	if w.Trigger.DueOn(today) {
		day := dateutil.CalendarDayUTC(w.Trigger.NextRun)
		at := occasion{event: workflow.TriggerScheduled, runID: idOf("run", w.ID, "turn", dateutil.FormatDate(day)), day: day}
		if err := e.happens(w, at); err != nil {
			return err
		}
		e.remember(handledKey+w.ID, dateutil.FormatDate(day)+" "+dateutil.FormatDate(today))
		w.Trigger = w.Trigger.Planned(today)
	}
	return kernel.Put(e.tx, kernel.Workflows, w)
}

// goOn moves a schedule on when its turn was carried out before and somebody took it back.
func (e *engine) goOn(w *workflow.Workflow) error {
	stored, known, err := kernel.Value(e.tx, kernel.Values, handledKey+w.ID)
	if err != nil || !known || w.Trigger.NextRun.IsZero() {
		return err
	}
	day, until, _ := strings.Cut(stored, " ")
	if dateutil.FormatDate(w.Trigger.NextRun) > day {
		return nil
	}
	last, err := dateutil.ParseDate(until)
	if err != nil {
		return fmt.Errorf("workflows: read the last turn of %q: %w", w.ID, err)
	}
	w.Trigger = w.Trigger.Planned(last)
	return nil
}

// dueBill is a due date that has come.
type dueBill struct {
	id string
	// name is its day in the rhythm, which names it, and day the one on which the bill was due.
	name, day time.Time
	// oldest is true for the first open due date of a bill, and settled for one that nobody has to pay any more.
	oldest, settled bool
}

func (b dueBill) cause() string { return workflow.DueCause(b.id, b.name) }

// waiter is a workflow that waits for bills.
type waiter struct {
	workflow.Workflow
	since time.Time
	// older is true for one that an earlier version saved. The first open due date of a bill counts for it however old it is.
	older bool
	// stuck are the bills whose later due dates have to wait for an earlier one.
	stuck map[string]bool
	ran   int
}

// bills carries out the workflows that wait for a bill to be due, once for each due date since they were made or
// switched on, in the order in which these came. So it does not matter how often the app was opened meanwhile.
func (e *engine) bills(flows []workflow.Workflow) error {
	waiters, err := e.waiters(flows)
	if err != nil || len(waiters) == 0 {
		return err
	}
	come, err := e.dueBills(waiters)
	if err != nil || len(come) == 0 {
		return err
	}
	runs, err := kernel.List(e.tx, kernel.WorkflowRuns)
	if err != nil {
		return err
	}
	seen := map[[2]string]bool{}
	for _, run := range runs {
		for _, cause := range run.CauseIDs {
			seen[[2]string{run.WorkflowID, cause}] = true
		}
	}
	for _, bill := range come {
		for _, w := range waiters {
			last, err := e.handled(w, bill.id)
			if err != nil {
				return err
			}
			if !w.waitsFor(bill) || dateutil.FormatDate(bill.name) <= last || seen[[2]string{w.ID, bill.cause()}] {
				continue
			}
			if err := e.billOf(w, bill); err != nil {
				return err
			}
		}
	}
	for _, w := range waiters {
		if w.ran > 1 {
			e.tx.Notify(NoticeOften, w.Name, w.ran)
		}
	}
	return nil
}

func (w *waiter) waitsFor(bill dueBill) bool {
	return !w.stuck[bill.id] && (!bill.day.Before(w.since) || w.older && bill.oldest)
}

// handled returns the last due date of a bill that a workflow is done with, "" for none.
func (e *engine) handled(w *waiter, billID string) (string, error) {
	last, _, err := kernel.Value(e.tx, kernel.Values, handledKey+w.ID+":"+billID)
	return last, err
}

// billOf carries out a workflow for one due date. While its condition is not met, the due date stays open for it, and
// those of the bill that came later wait behind it. One that is dealt with only counts until its day is over, or once
// when the app is opened later.
func (e *engine) billOf(w *waiter, bill dueBill) error {
	at := occasion{event: workflow.TriggerBillDue, causes: []string{bill.cause()}, runID: idOf("run", w.ID, bill.cause()), day: bill.day}
	runs, refused := len(e.runs), len(e.refused)
	if err := e.happens(w.Workflow, at); err != nil {
		return err
	}
	ran := len(e.runs) > runs
	if ran && !slices.ContainsFunc(e.runs[runs].Effects, isFailed) {
		w.ran++
	}
	if !ran && len(e.refused) == refused && !(bill.settled && bill.day.Before(e.today)) {
		w.stuck[bill.id] = true
		return nil
	}
	e.remember(handledKey+w.ID+":"+bill.id, dateutil.FormatDate(bill.name))
	return nil
}

// waiters returns workflows with the day from which due dates count for them. For those of an earlier version that is the
// day until which it had looked, or else the first one on which this version looks, which is remembered. It is forgotten
// when there are none.
func (e *engine) waiters(flows []workflow.Workflow) ([]*waiter, error) {
	stored, known, err := kernel.Value(e.tx, kernel.Values, billsKey)
	if err != nil {
		return nil, err
	}
	looked, err := dateutil.ParseDate(stored)
	if !known || err != nil {
		looked = e.today
	}
	var out []*waiter
	older := false
	for _, w := range flows {
		one := &waiter{Workflow: w, since: w.Trigger.Since, stuck: map[string]bool{}}
		if one.since.IsZero() {
			one.since, one.older, older = looked, true, true
		}
		out = append(out, one)
	}
	switch day := dateutil.FormatDate(looked); {
	case older && stored != day:
		e.remember(billsKey, day)
	case !older && known:
		e.remember(billsKey, "")
	}
	return out, nil
}

// dueBills returns the due dates of bills that have come and that one of waiters may still wait for, by day.
func (e *engine) dueBills(waiters []*waiter) ([]dueBill, error) {
	items, err := kernelread.Recurring(e.tx)
	if err != nil {
		return nil, err
	}
	accounts, err := kernel.List(e.tx, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	known, err := kernelread.ReadDueDates(e.tx)
	if err != nil {
		return nil, err
	}
	var out []dueBill
	for _, item := range items {
		if item.Paused || txnclassify.PaysArchived(item, accounts) || item.NextDue.IsZero() || !item.Amount.IsNegative() {
			continue
		}
		since, err := e.firstOf(waiters, item.ID)
		if err != nil {
			return nil, err
		}
		for _, payment := range paymentsOf(kernelread.ByDay(item), since, e.today) {
			bill, came, err := e.came(known, item, payment)
			if err != nil {
				return nil, err
			}
			if came {
				out = append(out, bill)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b dueBill) int { return cmp.Or(a.day.Compare(b.day), cmp.Compare(a.id, b.id)) })
	return out, nil
}

// firstOf returns the first day in the rhythm of a bill that one of waiters can still wait for.
func (e *engine) firstOf(waiters []*waiter, billID string) (time.Time, error) {
	first := e.today
	for _, w := range waiters {
		since := w.since.AddDate(0, 0, -daysMoved)
		last, err := e.handled(w, billID)
		if err != nil {
			return first, err
		}
		if done, err := dateutil.ParseDate(last); err == nil && done.After(since) {
			since = done
		}
		if since.Before(first) {
			first = since
		}
	}
	return first, nil
}

// paymentsOf returns the payments of a bill that are due from a day until today, and its next one if that is older.
func paymentsOf(item domain.Recurring, since, today time.Time) []domain.Payment {
	out := item.Payments(since, today)
	next := domain.Payment{Scheduled: item.NextDue, Day: item.DayOf(item.NextDue)}
	if !next.Day.After(today) && !item.Ended(item.NextDue) && !slices.Contains(out, next) {
		out = append(out, next)
	}
	return out
}

// came reports whether a bill was due on the day of a payment, which is so unless somebody had dealt with it by then. A
// bill that booked itself on that day was due, because nobody else has said so.
func (e *engine) came(known kernelread.DueDates, item domain.Recurring, payment domain.Payment) (dueBill, bool, error) {
	bill := dueBill{id: item.ID, name: payment.Scheduled, day: payment.Day, oldest: payment.Scheduled.Equal(dateutil.CalendarDayUTC(item.NextDue))}
	name := bills.RecurringBill(item.ID)
	settled, err := known.Settled(name, payment.Scheduled)
	if err != nil {
		return bill, false, err
	}
	if !settled {
		return bill, !payment.Scheduled.Before(dateutil.CalendarDayUTC(item.NextDue)), nil
	}
	bill.oldest, bill.settled = false, true
	booked, itself, err := e.bookedOn(item, payment)
	if err != nil {
		return bill, false, err
	}
	if itself {
		bill.day = booked // the move of a payment is dropped once it is booked
		return bill, item.Autopost, nil
	}
	if known.Matched[billmatch.Key(item.ID, payment.Scheduled)] == "" || !booked.IsZero() {
		return bill, false, nil
	}
	paid, err := known.SettledOn(name, payment.Scheduled, e.now)
	return bill, err == nil && paid.After(payment.Day), err
}

// bookedOn returns the last day on which the app booked a payment of a bill, zero when it did not. itself is false when
// that was before the day the payment is due, because then somebody asked for it.
func (e *engine) bookedOn(item domain.Recurring, payment domain.Payment) (day time.Time, itself bool, err error) {
	raw, booked, err := kernel.Value(e.tx, kernel.Values, bills.BookedKey(item.ID, payment.Scheduled))
	if err != nil || !booked {
		return time.Time{}, false, err
	}
	var rows []struct {
		Date time.Time `json:"date"`
	}
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		return time.Time{}, false, fmt.Errorf("workflows: read the booking of %q: %w", item.ID, err)
	}
	for _, row := range rows {
		if on := dateutil.CalendarDayUTC(row.Date); on.After(day) {
			day = on
		}
	}
	return day, !day.Before(payment.Day), nil
}
