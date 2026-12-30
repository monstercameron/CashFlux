// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// standingCovers is the command that does the covers that repeat. The history knows its work by it.
const standingCovers = "budgets.applyStandingCovers"

func (s service) ApplyStandingCovers(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: standingCovers, Needs: kernel.Automatic, Plan: func(tx *kernel.Tx) error {
		// In the flex method no single budget holds, so none is covered from another. After a change of the method
		// the cover of the period then present is done.
		budgets, err := kernelread.HeldBudgets(tx)
		if err != nil {
			return err
		}
		history := sync.OnceValues(func() ([]auditlog.Entry, error) { return newestFirst(tx) })
		for _, b := range budgets {
			if b.RecurringCover == nil || len(b.RecurringCover.Sources) == 0 {
				continue
			}
			if err := s.standingCover(tx, b.ID, history); err != nil {
				if tx.Context().Err() != nil || errors.Is(err, kernel.ErrStale) {
					return err
				}
				tx.Notify(NoticeStandingCover, b.Name)
			}
		}
		return nil
	}})
}

// standingCover does one budget's repeating cover unless its period already had it, also when somebody
// undid it. An amount from a formula settles the period that has just ended, so the formula sees the
// final figures.
func (s service) standingCover(tx *kernel.Tx, id string, history func() ([]auditlog.Entry, error)) error {
	b, err := kernel.Require(tx, kernel.Budgets, id)
	if err != nil {
		return err
	}
	if !b.EndedOn.IsZero() {
		return kernel.ErrNotFound
	}
	in, err := s.view(tx, time.Time{})
	if err != nil {
		return err
	}
	today := in
	if strings.TrimSpace(b.RecurringCover.AmountFormula) != "" {
		in.now = in.start(b).Add(-time.Nanosecond)
		in.day, in.moment = dateutil.DayStart(in.now), in.now
	}
	key := in.start(b).Format(time.DateOnly)
	if b.RecurringCover.LastAppliedPeriod == key {
		return nil
	}
	entries, err := history()
	if err != nil {
		return err
	}
	if today.coverTakenBack(entries, b) {
		return nil
	}
	formulas, err := in.formulas(tx, *b.RecurringCover)
	if err != nil {
		return err
	}
	if in.now.Before(today.now) { // the period is over, so what it put aside for bills is gone too
		formulas.Anchor, formulas.Now = in.now, today.start(b)
	}
	budgets, err := kernelread.LiveBudgets(tx)
	if err != nil {
		return err
	}
	shares, err := budgeting.StandingCoverShares(b, budgets, formulas.ViewInput(), formulas)
	if err != nil {
		return err
	}
	writes, err := budgeting.PlanCover(budgets, []budgeting.CoverRequest{{DestinationID: id, Shares: shares}}, formulas.ViewInput())
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(writes, func(w domain.Budget) bool { return w.ID == id }) {
		writes = append(writes, b)
	}
	for _, write := range writes {
		if write.ID == id {
			cover := *write.RecurringCover
			cover.LastAppliedPeriod = key
			write.RecurringCover = &cover
		}
		if err := kernel.Put(tx, kernel.Budgets, write); err != nil {
			return err
		}
	}
	return nil
}

func newestFirst(r kernel.Reader) ([]auditlog.Entry, error) {
	entries, err := kernel.List(r, kernel.History)
	auditlog.Sort(entries)
	return entries, err
}

// coverTakenBack reports whether somebody undid the cover that b had in its present period. The budget
// itself does not show it, because undoing brings back all of it, and the cover would be done again.
// Entries are the history, newest first.
func (c calendar) coverTakenBack(entries []auditlog.Entry, b domain.Budget) bool {
	trail := auditlog.NewTrail(entries)
	from := budgeting.RunsSince(b, c.day, c.weekStart, c.payday)
	for _, e := range entries {
		if e.At.After(c.moment.AddDate(0, 0, 1)) {
			continue // the clock was wrong then, and this must not stop the cover until that day
		}
		day := dateutil.RecordedDay(e.At, c.moment)
		if day.Before(from) {
			return false
		}
		for _, change := range e.Changes {
			if change.Table != kernel.Budgets.Table() || change.ID != b.ID {
				continue
			}
			if _, undone := trail.Standing(e.ID); undone {
				// Only the budget that gets the money has a cover that changes.
				if e.Command == standingCovers && slices.ContainsFunc(change.Fields, func(f auditlog.FieldValues) bool { return f.Key == "recurringCover" }) {
					return true
				}
				continue
			}
			// The cover of a month still counts in the week that the budget changed to in that month.
			if then, other := countedBefore(b, change.Fields); other {
				b = then
				if start := budgeting.RunsSince(b, day, c.weekStart, c.payday); start.Before(from) {
					from = start
				}
			}
		}
	}
	return false
}

// countedBefore returns a budget with the periods that it had before a change, and whether the change was one of them.
func countedBefore(b domain.Budget, fields []auditlog.FieldValues) (domain.Budget, bool) {
	other := false
	for _, field := range fields {
		switch field.Key {
		case "period":
			var was domain.Period
			if json.Unmarshal(field.Before, &was) == nil {
				b.Period, other = was, true
			}
		case "periodHistory":
			var was map[string]domain.Period
			if field.Before == nil || json.Unmarshal(field.Before, &was) == nil {
				b.PeriodHistory, other = was, true
			}
		case "gridHistory":
			// Before its first other weeks a budget has none written down. They are the first of those that it has now.
			var was map[string]domain.BudgetGrid
			if json.Unmarshal(field.Before, &was) == nil {
				b.GridHistory, other = was, true
			}
		}
	}
	return b, other
}
