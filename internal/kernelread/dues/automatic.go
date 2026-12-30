// SPDX-License-Identifier: MIT

package dues

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/rounding"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// move is a transfer that the app makes by itself on a day to come.
type move struct {
	name     string
	day      time.Time
	from, to string
	out, in  money.Money // both above zero
	rows     []domain.Transaction
	turn     turn
}

// automatic remembers the moves up to a day, and with them what is coming up to a day.
type automatic struct {
	until time.Time
	moves []move

	comingUntil time.Time
	coming      []Due
}

// coming is Ahead with what the app moves by itself, for the course of one account and for what is free in it.
//
// These transfers are known: those of workflows that follow a schedule or start when a bill is due, and the monthly
// round-up as far as its purchases are there. Three things are not in it, because nobody can say what they will move:
// a workflow with a condition or another start, change that is not spent yet, and the monthly transfer of spare money,
// which only takes what all of this leaves.
//
// What comes by a day does not depend on what comes later. So a question about fewer days than the last one gets the
// first part of what was worked out then.
func (b Book) coming(to time.Time) ([]Due, error) {
	if to.After(b.auto.comingUntil) {
		all, err := b.everything(to)
		if err != nil {
			return nil, err
		}
		b.auto.coming, b.auto.comingUntil = all, to
	}
	n := slices.IndexFunc(b.auto.coming, func(d Due) bool { return d.Day.After(to) })
	if n < 0 {
		n = len(b.auto.coming)
	}
	return b.auto.coming[:n:n], nil
}

// everything works out coming.
func (b Book) everything(to time.Time) ([]Due, error) {
	moves, err := b.automatically(to)
	if err != nil {
		return nil, err
	}
	if len(moves) == 0 {
		return b.Ahead(to)
	}
	all, err := b.aheadWith(to, moves)
	if err != nil {
		return nil, err
	}
	var lines []Due
	for _, m := range moves {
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
	all = append(all, lines...)
	byDay(all)
	return all, nil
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
		if moves, err = b.started(moves, until); err != nil {
			return nil, err
		}
		*b.auto = automatic{until: until, moves: moves}
	}
	n := slices.IndexFunc(b.auto.moves, func(m move) bool { return m.day.After(to) })
	if n < 0 {
		n = len(b.auto.moves)
	}
	return b.auto.moves[:n:n], nil
}

// started returns moves without those that wait for a bill which does not come any more, because the moves before it have
// paid the debt off. Each that is left out can bring a later bill back, so they are looked at one day after another.
func (b Book) started(moves []move, until time.Time) ([]move, error) {
	for slices.ContainsFunc(moves, func(m move) bool { return m.turn.billID != "" }) {
		all, err := b.aheadWith(until, moves)
		if err != nil {
			return nil, err
		}
		gone := slices.IndexFunc(moves, func(m move) bool {
			return m.turn.billID != "" && m.day.After(b.Today) && !slices.ContainsFunc(all, func(d Due) bool { return d.BillID == m.turn.billID && d.Named().Equal(m.turn.due) })
		})
		if gone < 0 {
			break
		}
		none := moves[gone].turn
		moves = slices.DeleteFunc(moves, func(m move) bool { return m.turn.billID == none.billID && m.turn.due.Equal(none.due) })
	}
	return moves, nil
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
	return move{from: fromID, to: toID, out: money.New(amount, from.Currency), in: absMoney(in)}, err == nil
}

// turn is one run of a workflow: the day on which it comes, and the one it was planned for. One that starts with a bill
// that the app books by itself, to pay a debt, has the id of that bill and its due date.
type turn struct {
	day, planned time.Time
	billID       string
	due          time.Time
}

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
		out = append(out, turn{day: b.Today, planned: dateutil.CalendarDayUTC(next.NextRun)})
		next = next.Planned(b.Today)
	}
	for day := dateutil.CalendarDayUTC(next.NextRun); !day.After(until); day = dateutil.CalendarDayUTC(next.NextRun) {
		out = append(out, turn{day: day, planned: day})
		next = next.Planned(day)
	}
	return out, nil
}

// billTurns returns the runs of a workflow that starts when a bill is due. As in the workflows themselves (dueBills in the
// kernel), a due date counts until somebody dealt with it on Bills: one that a transfer to the debt has paid still starts it.
func (b Book) billTurns(w workflow.Workflow, until time.Time) ([]turn, error) {
	var out []turn
	for _, item := range b.Items {
		if item.Paused || !item.Amount.IsNegative() || item.NextDue.IsZero() || txnclassify.PaysArchived(item, b.Accounts) {
			continue
		}
		handled, _, err := kernel.Value(b.r, kernel.Values, workflow.HandledKey+w.ID+":"+item.ID)
		if err != nil {
			return nil, err
		}
		for _, p := range item.Payments(b.Today, until) {
			if dateutil.FormatDate(p.Scheduled) <= handled || p.Scheduled.Before(item.NextDue) {
				continue
			}
			comes, err := b.comes(item, p)
			if err != nil {
				return nil, err
			}
			if comes {
				at, billID := turn{day: p.Day, planned: p.Day}, bills.RecurringBill(item.ID)
				settled, err := b.DueDates.Settled(billID, p.Scheduled)
				if err != nil {
					return nil, err
				}
				if _, pays := b.payable.Owing(billID); pays && item.Autopost && !settled {
					at.billID, at.due = billID, p.Scheduled
				}
				out = append(out, at)
			}
		}
	}
	slices.SortStableFunc(out, func(x, y turn) int { return x.day.Compare(y.day) })
	return out, nil
}

// comes reports whether a bill will be due on the day of a payment for the workflows that wait for it.
func (b Book) comes(item domain.Recurring, p domain.Payment) (bool, error) {
	billID := bills.RecurringBill(item.ID)
	settled, err := b.DueDates.Settled(billID, p.Scheduled)
	if err != nil {
		return false, err
	}
	if settled {
		// Matched with a payment that is entered for a day after it.
		paid, err := b.SettledOn(billID, p.Scheduled, b.Today)
		return b.Matched[billmatch.Key(item.ID, p.Scheduled)] != "" && paid.After(p.Day), err
	}
	if !item.Autopost {
		return true, nil
	}
	over, err := b.payable.NothingLeft(billID, p.Scheduled) // the app passes those over
	return !over, err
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
		m.name, m.day, m.turn = strings.TrimSpace(w.Name), at.day, at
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
