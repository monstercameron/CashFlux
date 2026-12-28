// SPDX-License-Identifier: MIT

package workflows

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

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
	// billsKey is the day until which bills that book themselves were looked at.
	billsKey = "workflow-bills"
)

// daysOfBookedBills is how far back bills that booked themselves are looked for after a long break.
const daysOfBookedBills = 31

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

// dueBill is a bill whose day has come.
type dueBill struct {
	id  string
	day time.Time
}

func (b dueBill) cause() string { return workflow.DueCause(b.id, b.day) }

// bills carries out the workflows that wait for a bill to be due, once for each due date.
func (e *engine) bills(flows []workflow.Workflow) error {
	since, err := e.billsSince(len(flows) > 0)
	if err != nil || len(flows) == 0 {
		return err
	}
	come, err := dueBills(e.tx, since, e.tx.Today())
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
	for _, w := range flows {
		var fresh []dueBill
		for _, bill := range come {
			last, _, err := kernel.Value(e.tx, kernel.Values, handledKey+w.ID+":"+bill.id)
			if err != nil {
				return err
			}
			if dateutil.FormatDate(bill.day) > last && !seen[[2]string{w.ID, bill.cause()}] {
				fresh = append(fresh, bill)
			}
		}
		if err := e.billsOf(w, fresh); err != nil {
			return err
		}
	}
	return nil
}

// billsOf carries out one workflow for some bills. While its condition is not met they stay open.
func (e *engine) billsOf(w workflow.Workflow, fresh []dueBill) error {
	if len(fresh) == 0 {
		return nil
	}
	at := occasion{event: workflow.TriggerBillDue}
	for _, bill := range fresh {
		at.causes = append(at.causes, bill.cause())
	}
	at.runID = idOf("run", append([]string{w.ID}, at.causes...)...)
	before := len(e.runs) + len(e.refused)
	if err := e.happens(w, at); err != nil || len(e.runs)+len(e.refused) == before {
		return err
	}
	for _, bill := range fresh {
		e.remember(handledKey+w.ID+":"+bill.id, dateutil.FormatDate(bill.day))
	}
	return nil
}

// billsSince returns the day after which bills that booked themselves have not been looked at, and
// moves it to today. The first time, only those of today count. It is forgotten when no workflow
// waits for a bill, so that a new one does not start with bills from before it.
func (e *engine) billsSince(wanted bool) (time.Time, error) {
	today := e.tx.Today()
	stored, known, err := kernel.Value(e.tx, kernel.Values, billsKey)
	if err != nil {
		return time.Time{}, err
	}
	if !wanted {
		if known {
			e.remember(billsKey, "")
		}
		return time.Time{}, nil
	}
	if day := dateutil.FormatDate(today); stored != day {
		e.remember(billsKey, day)
	}
	since := today.AddDate(0, 0, -1)
	if day, err := dateutil.ParseDate(stored); known && err == nil && day.Before(since) {
		since = day
	}
	if first := today.AddDate(0, 0, -daysOfBookedBills); since.Before(first) {
		since = first
	}
	return since, nil
}

// dueBills returns the due dates of bills that have come: those that are not dealt with, and those
// after since that booked themselves, because nobody else has said that they came.
func dueBills(r kernel.Reader, since, today time.Time) ([]dueBill, error) {
	items, err := kernelread.Recurring(r)
	if err != nil {
		return nil, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	settled, err := kernelread.Settled(r)
	if err != nil {
		return nil, err
	}
	var out []dueBill
	for _, item := range items {
		if !item.Active() || txnclassify.PaysArchived(item, accounts) || item.NextDue.IsZero() || !item.Amount.IsNegative() {
			continue
		}
		booked, err := bookedBills(r, item, since, today)
		if err != nil {
			return nil, err
		}
		out = append(out, booked...)
		if dateutil.CalendarDayUTC(item.DayOf(item.NextDue)).After(today) {
			continue
		}
		done, err := settled(bills.RecurringBill(item.ID), item.NextDue)
		if err != nil {
			return nil, err
		}
		if !done {
			out = append(out, dueBill{item.ID, item.NextDue})
		}
	}
	return out, nil
}

// bookedBills returns the due dates of a bill that it booked by itself on a day after since. A
// payment that somebody booked on another day than the bill asks for is not one of them.
func bookedBills(r kernel.Reader, item domain.Recurring, since, today time.Time) ([]dueBill, error) {
	if !item.Autopost {
		return nil, nil
	}
	var out []dueBill
	for day := since.AddDate(0, 0, 1); !day.After(today); day = day.AddDate(0, 0, 1) {
		due := item.ScheduledOn(day)
		raw, booked, err := kernel.Value(r, kernel.Values, bills.BookedKey(item.ID, due))
		if err != nil {
			return nil, err
		}
		if !booked {
			continue
		}
		var rows []struct {
			Date time.Time `json:"date"`
		}
		if err := json.Unmarshal([]byte(raw), &rows); err != nil {
			return nil, fmt.Errorf("workflows: read the booking of %q: %w", item.ID, err)
		}
		if len(rows) > 0 && dateutil.CalendarDayUTC(rows[0].Date).Equal(day) {
			out = append(out, dueBill{item.ID, due})
		}
	}
	return out, nil
}
