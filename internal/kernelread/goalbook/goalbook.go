// SPDX-License-Identifier: MIT

// Package goalbook is the one way to read and to change goals.
//
// What a goal holds follows from the purchases of its category and their refunds, each on its own day
// (internal/goals, Funds). A day comes without anything being saved, so the stored goals can be behind.
// Everything here therefore works with the goals as they stand today: what has fallen due is applied
// when goals are read, and written down together with the first change of a goal. Nobody else reads or
// writes kernel.Goals; TestOnlyGoalbookTouchesGoals has the short list of exceptions with their reasons.
package goalbook

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// What the household is told when a purchase and a sinking fund could not be brought together.
const (
	// NoticeSpendingRate means that a fund was left as it is, because there is no exchange rate for
	// a currency. Its arguments are the name of the goal and the currency.
	NoticeSpendingRate = "goals.notice.spendingRate"
	// NoticeSpendingUnrecorded means that a fund was left as it is, because the purchase was booked
	// before funds remembered what each one took. Its argument is the name of the goal.
	NoticeSpendingUnrecorded = "goals.notice.spendingUnrecorded"
)

// All returns every goal as it stands on a day, which is the household's today. In a command it sees what
// the command changed so far, and writes nothing.
func All(r kernel.Reader, today time.Time) ([]domain.Goal, error) {
	all, err := kernel.List(r, kernel.Goals)
	if err != nil {
		return nil, err
	}
	done, err := settled(r, all, today)
	if err != nil {
		return nil, err
	}
	return with(all, done.Goals), nil
}

// Get returns one goal as it stands today, and whether it exists.
func Get(r kernel.Reader, id string, today time.Time) (domain.Goal, bool, error) {
	goal, ok, err := kernel.Get(r, kernel.Goals, id)
	if err != nil || !ok || !(goals.Funds{Goals: []domain.Goal{goal}, Today: today}).Due() {
		return goal, ok, err
	}
	all, err := All(r, today)
	if err != nil {
		return goal, false, err
	}
	return all[slices.IndexFunc(all, func(g domain.Goal) bool { return g.ID == id })], true, nil
}

// Require returns one goal as it stands today, or kernel.ErrNotFound.
func Require(r kernel.Reader, id string, today time.Time) (domain.Goal, error) {
	goal, ok, err := Get(r, id, today)
	if err == nil && !ok {
		_, err = kernel.Require(r, kernel.Goals, id)
	}
	return goal, err
}

// RequireStamp returns one goal as it stands today, or kernel.ErrConflict when somebody changed it since
// the stamp was taken. A day that came is no change.
func RequireStamp(tx *kernel.Tx, id string, stamp kernel.Stamp) (domain.Goal, error) {
	if _, err := kernel.RequireStamp(tx, kernel.Goals, id, stamp); err != nil {
		return domain.Goal{}, err
	}
	return Require(tx, id, tx.Today())
}

// Put saves a goal that was read here. What has fallen due for the others is saved with it, because one
// purchase can take from several goals. A goal that is as it was is not saved.
func Put(tx *kernel.Tx, goal domain.Goal) error {
	before, exists, err := Get(tx, goal.ID, tx.Today())
	if err != nil {
		return err
	}
	if exists {
		if same, err := equal(before, goal); err != nil || same {
			return err
		}
	}
	if err := Settle(tx); err != nil {
		return err
	}
	return kernel.Put(tx, kernel.Goals, goal)
}

func equal(a, b domain.Goal) (bool, error) {
	x, err := json.Marshal(a)
	if err != nil {
		return false, fmt.Errorf("goalbook: read goal %q: %w", a.ID, err)
	}
	y, err := json.Marshal(b)
	if err != nil {
		return false, fmt.Errorf("goalbook: read goal %q: %w", b.ID, err)
	}
	return string(x) == string(y), nil
}

// Create saves a new goal, see kernel.Create. What waits for it is worked out by the kernel and is no
// difference between two submits.
func Create(tx *kernel.Tx, goal domain.Goal, ignoring ...func(*domain.Goal)) error {
	if err := Settle(tx); err != nil {
		return err
	}
	return kernel.Create(tx, kernel.Goals, goal, append(slices.Clip(ignoring), func(g *domain.Goal) { g.Spent = nil })...)
}

// Delete removes a goal and reports whether there was one. What it paid for is settled first, so that the
// other goals of its category do not pay again.
func Delete(tx *kernel.Tx, id string) (bool, error) {
	if err := Settle(tx); err != nil {
		return false, err
	}
	return kernel.Delete(tx, kernel.Goals, id)
}

// Settle writes down what has fallen due. Everything that changes goals does so first. A command calls it
// itself only when it changes something else that the past depends on, which is the exchange rates.
func Settle(tx *kernel.Tx) error {
	all, err := kernel.List(tx, kernel.Goals)
	if err != nil {
		return err
	}
	done, err := settled(tx, all, tx.Today())
	if err != nil {
		return err
	}
	return save(tx, done)
}

func save(tx *kernel.Tx, done goals.Spending) error {
	for _, goal := range done.Goals {
		if err := kernel.Put(tx, kernel.Goals, goal); err != nil {
			return err
		}
	}
	tell(tx, done.Skipped)
	return nil
}

// Before returns the goals that a command changed as they stood today before it, by id. New ones are
// not in it.
func Before(tx *kernel.Tx) (map[string]domain.Goal, error) {
	changes, err := kernel.Deltas(tx, kernel.Goals)
	if err != nil {
		return nil, err
	}
	out := map[string]domain.Goal{}
	if len(changes) == 0 {
		return out, nil
	}
	now, err := kernel.List(tx, kernel.Goals)
	if err != nil {
		return nil, err
	}
	was, err := asBefore(tx, kernel.Goals, now)
	if err != nil {
		return nil, err
	}
	done, err := settled(tx, was, tx.Today())
	if err != nil {
		return nil, err
	}
	was = with(was, done.Goals)
	for _, change := range changes {
		if i := slices.IndexFunc(was, func(g domain.Goal) bool { return g.ID == change.ID }); i >= 0 {
			out[change.ID] = was[i]
		}
	}
	return out, nil
}

// Follow lets the goals follow what a command did to transactions, to the links of refunds and to the
// goals themselves. It is the reaction goals.spend and commits together with the command (#504, #582).
func Follow(tx *kernel.Tx) error {
	all, err := kernel.List(tx, kernel.Goals)
	if err != nil {
		return err
	}
	before, err := Before(tx)
	if err != nil {
		return err
	}
	touched, err := kernel.Deltas(tx, kernel.Goals)
	if err != nil {
		return err
	}
	categories := map[string]string{} // of goals that began or stopped to pay for purchases, before it
	for _, change := range touched {
		if change.After == nil {
			continue
		}
		if was := goals.PaysFor(before[change.ID]); was != goals.PaysFor(*change.After) {
			categories[change.ID] = was
		}
	}
	begun := len(categories) > 0
	if !begun && !slices.ContainsFunc(all, goals.Follows) {
		return nil
	}
	changes, err := changed(tx)
	if err != nil {
		return err
	}
	if len(changes) > 0 {
		if err := Settle(tx); err != nil {
			return err
		}
		funds, err := fundsOf(tx, tx.Today())
		if err != nil {
			return err
		}
		funds.Categories = categories
		if funds.Merged, err = mergedCategories(tx, changes); err != nil {
			return err
		}
		if funds.Goals, err = kernel.List(tx, kernel.Goals); err != nil {
			return err
		}
		done, err := funds.Apply(changes)
		if err != nil {
			return err
		}
		if err := save(tx, done); err != nil {
			return err
		}
	}
	if !begun {
		return nil
	}
	return await(tx, categories)
}

// Mend makes the goals fit again after an Undo, or an Undo of one. That puts back the records of one command,
// and a goal can have paid since then: somebody corrects a purchase before its day, the day comes, and then
// the correction is taken back. It is the reaction goals.mend. Where goals fit, it writes nothing.
func Mend(tx *kernel.Tx) error {
	if !tx.Undoing() {
		return nil
	}
	all, err := kernel.List(tx, kernel.Goals)
	if err != nil || !slices.ContainsFunc(all, goals.Follows) {
		return err
	}
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	funds, err := fundsOf(tx, tx.Today())
	if err != nil {
		return err
	}
	var gone []goals.TransactionChange
	for _, d := range deltas {
		if d.After == nil {
			gone = append(gone, goals.TransactionChange{Before: d.Before})
		}
	}
	funds.Goals = all
	done, err := funds.Apply(gone)
	if err != nil {
		return err
	}
	if err := save(tx, done); err != nil {
		return err
	}
	if funds.Goals, err = kernel.List(tx, kernel.Goals); err != nil {
		return err
	}
	transactions, err := kernel.List(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	now, err := ledgerOf(tx, false)
	if err != nil {
		return err
	}
	if done, err = funds.Mend(transactions, now.Booked); err != nil {
		return err
	}
	return save(tx, done)
}

// mergedCategories returns every category in the changed transactions' previous state that has been
// merged into another category. A transaction moved by a merge enters nothing, so goals leave it alone.
func mergedCategories(tx *kernel.Tx, changes []goals.TransactionChange) (map[string]string, error) {
	var out map[string]string
	seen := map[string]bool{}
	check := func(id string) error {
		if id == "" || seen[id] {
			return nil
		}
		seen[id] = true
		to, err := kernel.Successor(tx, kernel.Categories.Table(), id)
		if err != nil || to == "" || to == id {
			return err
		}
		if out == nil {
			out = map[string]string{}
		}
		out[id] = to
		return nil
	}
	for _, c := range changes {
		if c.Before == nil || c.After == nil {
			continue
		}
		if err := check(c.Before.CategoryID); err != nil {
			return nil, err
		}
		for _, line := range c.Before.Splits {
			if err := check(line.CategoryID); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// await makes goals wait for the purchases ahead of the category they pay for now.
func await(tx *kernel.Tx, categories map[string]string) error {
	all, err := kernel.List(tx, kernel.Goals)
	if err != nil {
		return err
	}
	transactions, err := kernel.List(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	return save(tx, goals.Spending{Goals: goals.Funds{Goals: all, Categories: categories, Today: tx.Today()}.Await(transactions)})
}

// Preview returns the goals as they stand today, and those that would differ if some transactions were
// others, or nil for one that goes away, and these were all links.
func Preview(r kernel.Reader, today time.Time, after map[string]*domain.Transaction, links []domain.TxnLink) (all, changed []domain.Goal, err error) {
	if all, err = All(r, today); err != nil {
		return nil, nil, err
	}
	then, err := ledgerOf(r, false)
	if err != nil {
		return nil, nil, err
	}
	changes, err := compare(slices.Sorted(maps.Keys(after)), then, ledgerWith(r, links, after))
	if err != nil {
		return nil, nil, err
	}
	funds, err := fundsOf(r, today)
	if err != nil {
		return nil, nil, err
	}
	funds.Goals = all
	done, err := funds.Apply(changes)
	return all, done.Goals, err
}

func with(all, changed []domain.Goal) []domain.Goal {
	for _, goal := range changed {
		if i := slices.IndexFunc(all, func(g domain.Goal) bool { return g.ID == goal.ID }); i >= 0 {
			all[i] = goal
		}
	}
	return all
}

// settled works out what has fallen due by the records as they were before the command that runs.
func settled(r kernel.Reader, all []domain.Goal, today time.Time) (goals.Spending, error) {
	today = dateutil.CalendarDayUTC(today)
	if !(goals.Funds{Goals: all, Today: today}).Due() {
		return goals.Spending{}, nil
	}
	funds, err := fundsOf(r, today)
	if err != nil {
		return goals.Spending{}, err
	}
	funds.Goals = all
	then, err := ledgerOf(r, true)
	if err != nil {
		return goals.Spending{}, err
	}
	return funds.Settle(then.Booked)
}

func fundsOf(r kernel.Reader, today time.Time) (goals.Funds, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return goals.Funds{}, err
	}
	accounts, err := kernel.ByID(r, kernel.Accounts)
	if err != nil {
		return goals.Funds{}, err
	}
	return goals.Funds{
		Account: func(id string) bool { _, ok := accounts[id]; return ok },
		Rates:   household.RatesIn(household.BaseCurrency), Today: today,
	}, nil
}

// tell says once for each fund and currency what was left out.
func tell(tx *kernel.Tx, skipped []goals.SkippedFund) {
	said := map[goals.SkippedFund]bool{}
	for _, s := range skipped {
		s.TransactionID = ""
		if said[s] {
			continue
		}
		said[s] = true
		if s.Reason == goals.SkippedNoRate {
			tx.Notify(NoticeSpendingRate, s.GoalName, s.Currency)
		} else {
			tx.Notify(NoticeSpendingUnrecorded, s.GoalName)
		}
	}
}
