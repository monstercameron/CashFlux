// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

func (s service) Track(ctx context.Context, charge Charge) (kernel.Receipt, error) {
	return s.do(ctx, "track", func(tx *kernel.Tx) error {
		account, exists, err := kernel.Get(tx, kernel.Accounts, charge.AccountID)
		if err != nil {
			return err
		}
		amount := charge.Amount
		if exists && account.Currency != "" && account.Currency != amount.Currency {
			// It is booked on the account, which only takes its own currency.
			household, err := kernel.Settings(tx)
			if err != nil {
				return err
			}
			if amount, err = kernelread.Rates(household).Convert(amount, account.Currency); err != nil {
				return problem("amount", ProblemRate, account.Currency)
			}
		}
		draft := Draft{ID: charge.ID, Name: charge.Name, Amount: amount, Cadence: charge.Cadence, NextDue: charge.LastSeen, AccountID: charge.AccountID}
		if charge.Cadence == domain.CadenceSemimonthly {
			draft.MonthDays[0], draft.MonthDays[1] = charge.MonthDays.Days()
			draft.NextDue = draft.MonthDays.Nearest(dateutil.CalendarDayUTC(charge.LastSeen))
		}
		item, err := record(tx, draft, domain.Recurring{ID: charge.ID})
		if err != nil {
			return err
		}
		if charge.Cadence.Months() > 0 {
			item.DueDay = charge.Day
		}
		// The rhythm starts with the last charge, which is paid. It can have come a day or two early.
		item = item.Advance()
		for i, today := 0, tx.Today(); i < maxDates && !item.NextDue.After(today); i++ {
			item = item.Advance()
		}
		if err := create(tx, item); err != nil {
			return err
		}
		return claim(tx, item, charge.TransactionIDs)
	})
}

// claim matches the charges an item was detected from, so that it does not start with a history of
// missed payments. A charge that pays another bill, or whose due date has a payment, is left out.
func claim(tx *kernel.Tx, item domain.Recurring, transactionIDs []string) error {
	known, err := readDates(tx)
	if err != nil {
		return err
	}
	for _, id := range transactionIDs {
		t, exists, err := kernel.Get(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		if !exists || known.Taken[id] {
			continue
		}
		due := nearestDue(item, dateutil.CalendarDayUTC(t.Date))
		key := billmatch.Key(item.ID, due)
		if _, paid := known.Matched[key]; paid {
			continue
		}
		known.Taken[id], known.Matched[key] = true, id
		if err := kernel.Put(tx, kernel.TxnLinks, matched(item.ID, due, id, tx.Now())); err != nil {
			return err
		}
	}
	return nil
}

// nearestDue returns the due date a charge belongs to: the closest one within the days that
// matching allows, or the day of the charge itself.
func nearestDue(item domain.Recurring, day time.Time) time.Time {
	best := day
	var distance time.Duration
	for i, p := range item.Payments(day.AddDate(0, 0, -billmatch.DateWindowDays), day.AddDate(0, 0, billmatch.DateWindowDays)) {
		if off := p.Day.Sub(day).Abs(); i == 0 || off < distance {
			best, distance = p.Scheduled, off
		}
	}
	return best
}

func (s service) Cancel(ctx context.Context, names ...string) (kernel.Receipt, error) {
	return s.do(ctx, "cancel", func(tx *kernel.Tx) error {
		for _, name := range names {
			record, ok, err := named(tx, kernel.Cancellations, name, cancelled)
			if err != nil {
				return err
			}
			if !ok {
				record.ID, record.SubName = nameID("cancelled", name), strings.TrimSpace(name)
			}
			record.CancelledOn = tx.Now()
			if err := kernel.Put(tx, kernel.Cancellations, record); err != nil {
				return err
			}
			if err := syncSpreadByName(tx, name, record.CancelledOn, true); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s service) Uncancel(ctx context.Context, name string) (kernel.Receipt, error) {
	return s.do(ctx, "uncancel", func(tx *kernel.Tx) error {
		record, ok, err := named(tx, kernel.Cancellations, name, cancelled)
		if err != nil || !ok {
			return err
		}
		if _, err := kernel.Delete(tx, kernel.Cancellations, record.ID); err != nil {
			return err
		}
		return syncSpreadByName(tx, name, record.CancelledOn, false)
	})
}

func syncSpreadByName(tx *kernel.Tx, name string, cancelledOn time.Time, cancelling bool) error {
	items, err := kernel.List(tx, kernel.Recurring)
	if err != nil {
		return err
	}
	target := strings.TrimSpace(name)
	for _, item := range items {
		if !item.RemovedOn.IsZero() || !item.HasSpread() || !strings.EqualFold(strings.TrimSpace(item.Label), target) {
			continue
		}
		before := item
		if cancelling {
			item.CancelledOn = cancelledOn
		} else {
			before.CancelledOn = cancelledOn
			item.CancelledOn = time.Time{}
		}
		next := item.SyncSpread(before, tx.Today())
		next.CancelledOn = time.Time{}
		if slices.Equal(next.SpreadSpans, before.SpreadSpans) {
			continue
		}
		if err := kernel.Put(tx, kernel.Recurring, next); err != nil {
			return err
		}
	}
	return nil
}

func (s service) Ignore(ctx context.Context, name string) (kernel.Receipt, error) {
	return s.do(ctx, "ignore", func(tx *kernel.Tx) error {
		_, ok, err := named(tx, kernel.Ignores, name, ignored)
		if err != nil || ok {
			return err
		}
		return kernel.Put(tx, kernel.Ignores, domain.SubscriptionIgnore{
			ID: nameID("ignored", name), SubName: strings.TrimSpace(name), IgnoredOn: tx.Now()})
	})
}

func (s service) Unignore(ctx context.Context, name string) (kernel.Receipt, error) {
	return s.do(ctx, "unignore", func(tx *kernel.Tx) error {
		record, ok, err := named(tx, kernel.Ignores, name, ignored)
		if err != nil || !ok {
			return err
		}
		_, err = kernel.Delete(tx, kernel.Ignores, record.ID)
		return err
	})
}

func cancelled(c domain.SubscriptionCancellation) string { return c.SubName }

func ignored(i domain.SubscriptionIgnore) string { return i.SubName }

// named finds the record about a subscription. Subscriptions are detected, so all that identifies
// one is its name, without regard to case.
func named[T any](tx *kernel.Tx, c kernel.Collection[T], name string, nameOf func(T) string) (T, bool, error) {
	var none T
	if strings.TrimSpace(name) == "" {
		return none, false, problem("name", ProblemName)
	}
	records, err := kernel.List(tx, c)
	if err != nil {
		return none, false, err
	}
	for _, record := range records {
		if strings.EqualFold(strings.TrimSpace(nameOf(record)), strings.TrimSpace(name)) {
			return record, true, nil
		}
	}
	return none, false, nil
}

func nameID(kind, name string) string { return kind + "-" + strings.ToLower(strings.TrimSpace(name)) }
