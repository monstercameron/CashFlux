// SPDX-License-Identifier: MIT

package dues

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/rounding"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// move is a transfer that the app makes by itself on a day to come.
type move struct {
	name     string
	day      time.Time
	from, to string
	out, in  money.Money // both above zero
	rows     []domain.Transaction
}

// automatic remembers the moves up to a day.
type automatic struct {
	until time.Time
	moves []move
}

// coming is Ahead with what the app moves by itself, for the course of one account and for what is free in it.
//
// These transfers are known: those of workflows that follow a schedule or start when a bill is due, and the monthly
// round-up as far as its purchases are there. Three things are not in it, because nobody can say what they will move:
// a workflow with a condition or another start, change that is not spent yet, and the monthly transfer of spare money,
// which only takes what all of this leaves.
func (b Book) coming(to time.Time) ([]Due, error) {
	all, err := b.Ahead(to)
	if err != nil {
		return nil, err
	}
	moves, err := b.automatically(to)
	if err != nil || len(moves) == 0 {
		return all, err
	}
	all = slices.Clone(all)
	var lines []Due
	for _, m := range moves {
		if err := b.payNext(all, m); err != nil {
			return nil, err
		}
		for _, side := range []struct {
			account, other string
			amount         money.Money
		}{{m.from, m.to, money.New(-m.out.Amount, m.out.Currency)}, {m.to, m.from, m.in}} {
			name := cmp.Or(m.name, b.accounts[side.other].Name)
			line, err := b.complete(Due{Name: name, Day: m.day, State: Planned, Amount: side.amount, AccountID: side.account})
			if err != nil {
				return nil, err
			}
			lines = append(lines, line)
		}
	}
	all = slices.DeleteFunc(all, func(d Due) bool { return d.DebtID != "" && d.Amount.IsZero() })
	all = append(all, lines...)
	byDay(all)
	return all, nil
}

// payNext takes a transfer to a debt off the next bill of that debt from its day on, because it pays that, and what it has
// more than that off the others of the same month. A bill that books itself is booked in full all the same. What the
// transfer has more than a month asks for pays no later one.
func (b Book) payNext(list []Due, m move) error {
	var month time.Time
	left := m.in
	for i := range list {
		d := &list[i]
		if d.DebtID != m.to || d.PostsItself || d.Day.Before(m.day) {
			continue
		}
		if in := dateutil.MonthStart(d.Named()); month.IsZero() {
			month = in
		} else if !in.Equal(month) {
			return nil
		}
		pays, err := b.Rates.Convert(left, d.Amount.Currency)
		if currency.NoRate(err) {
			return nil
		}
		if err != nil {
			return err
		}
		rest, err := d.Amount.Add(pays)
		if err != nil {
			return err
		}
		d.Amount.Amount = min(0, rest.Amount)
		if d.Value, err = b.Value(d.Amount); err != nil || !rest.IsPositive() {
			return err
		}
		if left, err = b.Rates.Convert(rest, left.Currency); err != nil {
			return err
		}
	}
	return nil
}

// automatically returns the moves up to a day, by day.
func (b Book) automatically(to time.Time) ([]move, error) {
	if to.After(b.auto.until) {
		until := b.Today.AddDate(0, 0, CourseDays)
		if to.After(until) {
			until = to
		}
		moves, err := b.flowMoves(until)
		if err != nil {
			return nil, err
		}
		change, err := b.roundUps()
		if err != nil {
			return nil, err
		}
		moves = append(moves, change...)
		slices.SortStableFunc(moves, func(x, y move) int { return x.day.Compare(y.day) })
		*b.auto = automatic{until: until, moves: moves}
	}
	n := slices.IndexFunc(b.auto.moves, func(m move) bool { return m.day.After(to) })
	if n < 0 {
		n = len(b.auto.moves)
	}
	return b.auto.moves[:n:n], nil
}

// flowMoves returns what workflows move.
func (b Book) flowMoves(until time.Time) ([]move, error) {
	flows, err := kernel.List(b.r, kernel.Workflows)
	if err != nil {
		return nil, err
	}
	flows = slices.DeleteFunc(flows, func(w workflow.Workflow) bool { return !b.moves(w) })
	if len(flows) == 0 {
		return nil, nil
	}
	runs, err := kernel.List(b.r, kernel.WorkflowRuns)
	if err != nil {
		return nil, err
	}
	done := map[string]bool{}
	for _, run := range runs {
		for _, effect := range run.Effects {
			if !run.DryRun && effect.DedupeKey != "" && effect.State == workflow.EffectDone {
				done[effect.DedupeKey] = true
			}
		}
	}
	var out []move
	for _, w := range flows {
		turns, err := b.turns(w, until)
		if err != nil {
			return nil, err
		}
		for _, turn := range turns {
			if out, err = b.turn(out, w, turn, done); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// moves reports whether a workflow is sure to move money on a day that is known. When one of its actions cannot be
// done, none of them is.
func (b Book) moves(w workflow.Workflow) bool {
	if !w.Enabled || strings.TrimSpace(w.Condition) != "" || w.Trigger.Kind != workflow.TriggerScheduled && w.Trigger.Kind != workflow.TriggerBillDue {
		return false
	}
	if slices.ContainsFunc(workflow.Issues(w), func(issue workflow.Issue) bool { return issue.Code != workflow.IssueName }) {
		return false
	}
	some := false
	for _, a := range w.Actions {
		if a.Kind != workflow.ActionTransfer {
			continue
		}
		if _, ok := b.moving(a.TransferFromAccountID, a.TransferToAccountID, a.TransferAmount); !ok {
			return false
		}
		some = true
	}
	return some
}

// moving works out a transfer between two accounts. It is false for one that cannot be made.
func (b Book) moving(fromID, toID string, amount int64) (move, bool) {
	from, to := b.accounts[fromID], b.accounts[toID]
	if from.ID == "" || to.ID == "" || from.ID == to.ID || !transfer.CanReceive(from) || !transfer.CanReceive(to) || amount > money.MaxMinor {
		return move{}, false
	}
	_, in, err := transfer.Amounts(from, to, amount, 0, b.Rates)
	return move{from: fromID, to: toID, out: money.New(amount, from.Currency), in: in.Abs()}, err == nil
}

// turn is one run of a workflow: the day on which it comes, and the one it was planned for.
type turn struct{ day, planned time.Time }

// turns returns the runs of a workflow from today on.
func (b Book) turns(w workflow.Workflow, until time.Time) ([]turn, error) {
	if w.Trigger.Kind == workflow.TriggerBillDue {
		return b.billTurns(w, until)
	}
	handled, _, err := kernel.Value(b.r, kernel.Values, workflow.HandledKey+w.ID)
	if err != nil {
		return nil, err
	}
	next, err := w.Trigger.GoneOn(handled)
	if err != nil {
		return nil, nil // nobody can read when it last ran, so it does not run
	}
	if next.NextRun.IsZero() {
		next = next.Planned(b.Today)
	}
	var out []turn
	if next.DueOn(b.Today) {
		out = append(out, turn{b.Today, dateutil.CalendarDayUTC(next.NextRun)})
		next = next.Planned(b.Today)
	}
	for day := dateutil.CalendarDayUTC(next.NextRun); !day.After(until); day = dateutil.CalendarDayUTC(next.NextRun) {
		out = append(out, turn{day, day})
		next = next.Planned(day)
	}
	return out, nil
}

// billTurns returns the runs of a workflow that starts when a bill is due.
func (b Book) billTurns(w workflow.Workflow, until time.Time) ([]turn, error) {
	all, err := b.Ahead(until)
	if err != nil {
		return nil, err
	}
	last, out := map[string]string{}, []turn(nil)
	for _, d := range all {
		if d.BillID == "" || d.ItemID == "" || d.State != Open {
			continue
		}
		handled, known := last[d.ItemID]
		if !known {
			if handled, _, err = kernel.Value(b.r, kernel.Values, workflow.HandledKey+w.ID+":"+d.ItemID); err != nil {
				return nil, err
			}
			last[d.ItemID] = handled
		}
		if dateutil.FormatDate(d.Named()) > handled {
			out = append(out, turn{d.Day, d.Day})
		}
	}
	return out, nil
}

// turn adds what a workflow moves on one of its runs. A scheduled transfer happens once a period. done are the marks of
// those that have happened, and gets those of this run.
func (b Book) turn(out []move, w workflow.Workflow, at turn, done map[string]bool) ([]move, error) {
	mine := map[string]bool{}
	for place, a := range w.Actions {
		if a.Kind != workflow.ActionTransfer {
			continue
		}
		id := w.ID + dateutil.FormatDate(at.planned) + ":" + strconv.Itoa(place)
		if a.DedupeKey != "" {
			id = workflow.KeyIn(a.DedupeKey, w.Trigger.Cadence, at.planned)
			if mine[id] {
				id += ":" + strconv.Itoa(place)
			}
			mine[id] = true
			if _, booked := b.payments[transfer.RowID(id, "out")]; booked || done[id] {
				continue
			}
			done[id] = true
		}
		m, ok := b.moving(a.TransferFromAccountID, a.TransferToAccountID, a.TransferAmount)
		if !ok {
			continue
		}
		m.name, m.day = strings.TrimSpace(w.Name), at.day
		if err := b.entries(&m, id); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// entries fills in what will be in the books after a move.
func (b Book) entries(m *move, id string) error {
	rows, err := transfer.Build(b.accounts[m.from], b.accounts[m.to], transfer.Details{ID: id, Amount: m.out.Amount, Date: m.day}, b.Rates)
	m.rows = rows.All()
	return err
}

// roundUps returns what the monthly round-up moves of purchases that are there: the change of last month, when it was
// not moved yet, and that of this month on the first of the next.
func (b Book) roundUps() ([]move, error) {
	p, err := kernelread.Preferences(b.r)
	if kernel.IsUnreadable(err) {
		return nil, nil // nothing is rounded up then
	}
	if err != nil || !p.RoundUpEnabled {
		return nil, err
	}
	batches, err := rounding.Ahead(b.r, b.Transactions, p, b.accounts[p.RoundUpFromAccountID].Currency, b.Rates.TwoDecimals, b.Today)
	if err != nil {
		return nil, err
	}
	var out []move
	for _, batch := range batches {
		m, ok := b.moving(p.RoundUpFromAccountID, p.RoundUpToAccountID, batch.Amount)
		if !ok {
			continue
		}
		m.name, m.day = strings.TrimSpace(p.RoundUpName), batch.Day
		if err := b.entries(&m, batch.ID); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}
