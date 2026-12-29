// SPDX-License-Identifier: MIT

package budgets

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

func (p picture) recurringByID(id string) (domain.Recurring, bool) {
	for _, rec := range p.figures.Recurring {
		if rec.ID == id {
			return rec, true
		}
	}
	return domain.Recurring{}, false
}

// nextOpenDue skips a due date that is already settled (paid or matched) so a set-aside bill
// paid today is never labelled "Today" again.
func (p picture) nextOpenDue(id string, due time.Time) time.Time {
	if due.IsZero() {
		return due
	}
	rec, ok := p.recurringByID(id)
	if !ok {
		return due
	}
	day := dateutil.CalendarDayUTC(due)
	_, matched := p.figures.Matched.ByDue[billmatch.Key(id, day)]
	advanced := rec.Active() && !rec.NextDue.IsZero() && day.Before(dateutil.CalendarDayUTC(rec.NextDue))
	if !matched && !advanced {
		return due
	}
	if !rec.Active() {
		return time.Time{}
	}
	return smoothing.NextFrom(rec, day.AddDate(0, 0, 1))
}

// landings describes every set-aside bill that landed, changed, or stopped during the period.
func (p picture) landings(v budgeting.ViewBudget) []Landing {
	if len(v.LandingItems) == 0 {
		return nil
	}
	transfers := transferTotals(v.Committed.PaidByTransferItems)
	paidByBill, hasPaid := p.matchedExpensesByBill(v)
	out := make([]Landing, 0, len(v.LandingItems))
	for _, item := range v.LandingItems {
		l := Landing{RecurringID: item.RecurringID, Name: item.Label, SetAside: item.Amount, Freed: item.Freed}
		if item.Freed {
			l.Stop = p.stopReason(item.RecurringID, v)
		} else if hasPaid[item.RecurringID] {
			l.Paid, l.HasPaid = paidByBill[item.RecurringID], true
		} else if tr, ok := transfers[item.RecurringID]; ok && tr.IsPositive() {
			// For a transfer, smoothing offset holds only what remained unused (asked - worth).
			if whole, err := item.Amount.Add(tr); err == nil {
				l.SetAside, l.Paid, l.HasPaid = whole, tr, true
			}
		}
		out = append(out, l)
	}
	return out
}

func transferTotals(items []budgeting.CommittedItem) map[string]money.Money {
	out := make(map[string]money.Money, len(items))
	for _, item := range items {
		if prev, ok := out[item.RecurringID]; ok {
			if sum, err := prev.Add(item.Amount); err == nil {
				out[item.RecurringID] = sum
			}
		} else {
			out[item.RecurringID] = item.Amount
		}
	}
	return out
}

func (p picture) matchedExpensesByBill(v budgeting.ViewBudget) (map[string]money.Money, map[string]bool) {
	paidByBill := make(map[string]money.Money)
	hasPaid := make(map[string]bool)
	if len(p.figures.Matched.ByTxn) == 0 {
		return paidByBill, hasPaid
	}
	until := budgeting.CountedUntil(v.Start, v.End, p.now)
	code := v.Status.Spent.Currency
	covers := func(id string) bool { return v.Budget.TracksCategory(id) || v.Covers[id] }
	for _, t := range p.ratedTxns {
		if !dateutil.InRange(t.Date, v.Start, until) || t.IsTransfer() || t.IsMoneyBack() {
			continue
		}
		ref, ok := p.figures.Matched.ByTxn[t.ID]
		if !ok {
			continue
		}
		part, counts, err := budgeting.ContributionChecked(v.Budget, t, covers)
		if err != nil || !counts || !part.IsPositive() {
			continue
		}
		conv, err := p.rates.Convert(part, code)
		if err != nil {
			continue
		}
		if !hasPaid[ref.RecurringID] {
			paidByBill[ref.RecurringID], hasPaid[ref.RecurringID] = conv, true
		} else if sum, err := paidByBill[ref.RecurringID].Add(conv); err == nil {
			paidByBill[ref.RecurringID] = sum
		}
	}
	return paidByBill, hasPaid
}

func (p picture) stopReason(id string, v budgeting.ViewBudget) string {
	rec, ok := p.recurringByID(id)
	if !ok {
		return ""
	}
	switch {
	case !rec.CancelledOn.IsZero() && !rec.CancelledOn.Before(v.Start) && rec.CancelledOn.Before(v.End):
		return "cancelled"
	case !rec.RemovedOn.IsZero() && !rec.RemovedOn.Before(v.Start) && rec.RemovedOn.Before(v.End):
		return "removed"
	case rec.Paused:
		return "paused"
	}
	return ""
}
