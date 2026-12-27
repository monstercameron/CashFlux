// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

func (s service) Form(ctx context.Context, id string) (Form, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Form, error) {
		item, err := kernel.Require(r, kernel.Recurring, id)
		if err != nil {
			return Form{}, err
		}
		stamp, err := kernel.StampOf(r, kernel.Recurring, id)
		out := Form{Stamp: stamp, Paused: item.Paused, Draft: Draft{
			ID: item.ID, Name: item.Label, Amount: item.Amount, Cadence: item.Cadence, NextDue: item.NextDue,
			AccountID: item.AccountID, CategoryID: item.CategoryID, PostsItself: item.Autopost,
			PaidByBiller: item.Autopay, SetAside: item.SmoothIntoBudgets, Service: item.Service, Provider: item.Provider,
			PaysNoDebt: item.PaysNoDebt,
		}}
		if err != nil {
			return out, err
		}
		accounts, err := kernel.List(r, kernel.Accounts)
		if debt, ok := txnclassify.DebtPaidBy(item, accounts); ok {
			out.PaysAccountID = debt.ID
		}
		return out, err
	})
}

func (s service) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.do(ctx, "add", func(tx *kernel.Tx) error {
		item, err := record(tx, draft, domain.Recurring{ID: draft.ID, CreatedAt: tx.Today()})
		if err != nil {
			return err
		}
		if err := paidDebtWith(tx, &item, draft.PaidWith); err != nil {
			return err
		}
		if err := create(tx, item); err != nil {
			return err
		}
		return madeFrom(tx, item, draft.PaidWith)
	})
}

// create adds an item. Somebody who tracks what they had cancelled has it again.
func create(tx *kernel.Tx, item domain.Recurring) error {
	record, ok, err := named(tx, kernel.Cancellations, item.Label, cancelled)
	if err != nil {
		return err
	}
	if ok {
		if _, err := kernel.Delete(tx, kernel.Cancellations, record.ID); err != nil {
			return err
		}
	}
	return kernel.Create(tx, kernel.Recurring, item)
}

func (s service) Edit(ctx context.Context, form Form) (kernel.Receipt, error) {
	return s.do(ctx, "edit", func(tx *kernel.Tx) error {
		before, err := kernel.RequireStamp(tx, kernel.Recurring, form.ID, form.Stamp)
		if err != nil {
			return err
		}
		item, err := record(tx, form.Draft, before)
		if err != nil {
			return err
		}
		if item.Amount != before.Amount && item.NextDue.Equal(before.NextDue) {
			first, err := stillOpen(tx, before)
			if err != nil {
				return err
			}
			item = nextOn(item, first)
		}
		if err := keepPaid(tx, before, item); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Recurring, item)
	})
}

// keepPaid marks due dates of a bill that changes as paid when a payment was found for them: those before its new
// first one, because they are listed no more and a payment that came late would count for the next one, and with
// a new amount all until today, because they would ask for the difference.
func keepPaid(tx *kernel.Tx, item, after domain.Recurring) error {
	first := after.NextDue
	if after.Amount != item.Amount && first.Before(tx.Today()) {
		first = tx.Today()
	}
	if !item.Amount.IsNegative() || item.NextDue.IsZero() || !item.NextDue.Before(first) {
		return nil
	}
	payable, err := kernelread.Payable(tx, tx.Now())
	if err != nil {
		return err
	}
	billID := bills.RecurringBill(item.ID)
	for item = kernelread.ByDay(item); item.NextDue.Before(first); item = item.Advance() {
		paid, err := payable.PaidWith(billID, item.NextDue)
		if err != nil {
			return err
		}
		if done, err := payable.Settled(billID, item.NextDue); err != nil {
			return err
		} else if done && !paid.IsZero() {
			if err := mark(tx, billID, item.DayOf(item.NextDue), bills.PaidAt(tx.Now(), paid)); err != nil {
				return err
			}
		}
		if !item.Advance().NextDue.After(item.NextDue) {
			return nil
		}
	}
	return nil
}

// nextOn returns a bill with its first due date moved on. One of the 31st stays one of the 31st when that is in April.
func nextOn(item domain.Recurring, first time.Time) domain.Recurring {
	if first.Equal(item.NextDue) {
		return item
	}
	return item.DueOn(first)
}

// stillOpen returns the first due date of a bill that is not paid with the amount that it has now, or that is
// not over. A new amount is for those: what was paid before would look like a part of it.
func stillOpen(tx *kernel.Tx, item domain.Recurring) (time.Time, error) {
	if !item.Amount.IsNegative() {
		return item.NextDue, nil
	}
	payable, err := kernelread.Payable(tx, tx.Now())
	if err != nil {
		return item.NextDue, err
	}
	next, err := kernelread.Next(kernelread.ByDay(item), func(billID string, due time.Time) (bool, error) {
		if !item.DayOf(due).Before(tx.Today()) {
			return false, nil
		}
		return payable.Settled(billID, due)
	})
	if err != nil || next.NextDue.Equal(dateutil.CalendarDayUTC(item.NextDue)) {
		return item.NextDue, err
	}
	return next.NextDue, nil
}

// record checks a draft and lays it over before. A reference that has gone stale is only refused
// when it is new, so that an unrelated edit does not fail.
func record(tx *kernel.Tx, d Draft, before domain.Recurring) (domain.Recurring, error) {
	var problems kernel.Problems
	item := before
	item.Label, item.Amount, item.Cadence = strings.TrimSpace(d.Name), d.Amount, d.Cadence
	item.AccountID, item.CategoryID = d.AccountID, d.CategoryID
	item.Autopost, item.Autopay = d.PostsItself, d.PaidByBiller
	item.Service, item.Provider = d.Service, strings.TrimSpace(d.Provider)
	if item.Label == "" {
		problems.Add("name", ProblemName)
	}
	if _, err := d.Amount.AbsChecked(); err != nil || d.Amount.IsZero() || d.Amount.Currency == "" {
		problems.Add("amount", ProblemAmount)
	} else if d.Amount.ExceedsMax() {
		problems.Add("amount", ProblemTooLarge)
	}
	if !d.Cadence.Known() && (d.Cadence == "" || d.Cadence != before.Cadence) {
		problems.Add("cadence", ProblemCadence)
	}
	item.SmoothIntoBudgets = d.SetAside
	item.SmoothIntoBudgets = item.Smooths()
	if d.NextDue.IsZero() {
		d.NextDue = tx.Today()
	}
	// The day of the month is only kept while the date is.
	if next := dateutil.CalendarDayUTC(d.NextDue); !next.Equal(dateutil.CalendarDayUTC(before.NextDue)) {
		item.NextDue, item.DueDay = next, 0
	}
	// A payment that was put on another day keeps it only while the rhythm still has that payment.
	item = item.Fitting()
	account, exists, err := kernel.Get(tx, kernel.Accounts, d.AccountID)
	switch {
	case err != nil:
		return item, err
	case d.AccountID == "":
		if d.PostsItself {
			problems.Add("account", ProblemNeedsAccount)
		}
	case !exists || account.Archived:
		if d.AccountID != before.AccountID || d.PostsItself {
			problems.Add("account", ProblemAccount)
		}
	case d.PostsItself && account.Currency != d.Amount.Currency:
		// It could never be booked.
		problems.Add("amount", ProblemCurrency, account.Name, account.Currency)
	}
	if err := paysDebt(tx, &problems, d, &item, before); err != nil {
		return item, err
	}
	_, exists, err = kernel.Get(tx, kernel.Categories, d.CategoryID)
	if err == nil && !exists && d.CategoryID != "" && d.CategoryID != before.CategoryID {
		problems.Add("category", ProblemCategory)
	}
	if err != nil {
		return item, err
	}
	return item, problems.Err()
}

func (s service) Pause(ctx context.Context, id string, paused bool) (kernel.Receipt, error) {
	return s.do(ctx, "pause", func(tx *kernel.Tx) error {
		item, err := kernel.Require(tx, kernel.Recurring, id)
		if err != nil {
			return err
		}
		item.Paused = paused
		return kernel.Put(tx, kernel.Recurring, item)
	})
}

func (s service) Remove(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.do(ctx, "remove", func(tx *kernel.Tx) error {
		if _, err := kernel.Require(tx, kernel.Recurring, id); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.Recurring, id)
		return err
	})
}
