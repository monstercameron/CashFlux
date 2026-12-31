// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/plainname"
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
		if charge.Day < 0 || charge.Day > 31 {
			return problem("day", ProblemMonthDays)
		}
		lastSeen := charge.LastSeen
		if lastSeen.IsZero() {
			lastSeen = tx.Today()
		}
		draft := Draft{ID: charge.ID, Name: charge.Name, Amount: amount, Cadence: charge.Cadence, NextDue: lastSeen, AccountID: charge.AccountID}
		if charge.Cadence == domain.CadenceSemimonthly {
			if charge.MonthDays != (domain.MonthDays{}) {
				days, ok := domain.MonthDaysOf(charge.MonthDays[0], charge.MonthDays[1])
				if !ok {
					return problem("monthDays", ProblemMonthDays)
				}
				draft.MonthDays = days
			} else {
				draft.MonthDays[0], draft.MonthDays[1] = charge.MonthDays.Days()
			}
			draft.NextDue = draft.MonthDays.Nearest(dateutil.CalendarDayUTC(lastSeen))
		}
		item, err := record(tx, draft, domain.Recurring{ID: charge.ID, CreatedAt: tx.Today()})
		if err != nil {
			return err
		}
		if charge.Cadence.Months() > 0 {
			item.DueDay = charge.Day
		}
		// The rhythm starts with the last charge, which is paid. It can have come a day or two early.
		item = item.Advance()
		for i, today := 0, tx.Today(); i < maxDates && item.NextDue.Before(today); i++ {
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
		isPay := (item.Amount.IsNegative() && (canPay(t) || canPayFromTransfer(t))) ||
			(item.Amount.IsPositive() && t.Amount.IsPositive() && !t.IsTransfer() && !t.OnlyCorrects() && t.Source != domain.TxnSourceRecurring)
		if !exists || known.Taken[id] || !isPay {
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
				clean := plainname.Clean(strings.TrimSpace(name))
				record.ID, record.SubName = nameID("cancelled", clean), clean
			}
			record.CancelledOn = tx.Now()
			if err := kernel.Put(tx, kernel.Cancellations, record); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s service) CancelItem(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.do(ctx, "cancelItem", func(tx *kernel.Tx) error {
		item, err := requireLive(tx, id)
		if err != nil {
			return err
		}
		clean := plainname.Clean(strings.TrimSpace(item.Label))
		return kernel.Put(tx, kernel.Cancellations, domain.SubscriptionCancellation{
			ID: "cancelled:item:" + id, ItemID: id, SubName: clean, CancelledOn: tx.Now(),
		})
	})
}

func (s service) Uncancel(ctx context.Context, nameOrID string) (kernel.Receipt, error) {
	return s.do(ctx, "uncancel", func(tx *kernel.Tx) error {
		trimmed := strings.TrimSpace(nameOrID)
		if !kernel.Seen(plainname.Clean(trimmed)) {
			return problem("name", ProblemName)
		}
		records, err := kernel.List(tx, kernel.Cancellations)
		if err != nil {
			return err
		}
		for _, c := range records {
			if c.ItemID != "" && c.ItemID == trimmed {
				_, err := kernel.Delete(tx, kernel.Cancellations, c.ID)
				return err
			}
		}
		if item, ok, err := kernel.Get(tx, kernel.Recurring, trimmed); err != nil {
			return err
		} else if ok {
			_, err := deleteLegacyCancellations(tx, records, item.Label)
			return err
		}
		deleted, err := deleteLegacyCancellations(tx, records, nameOrID)
		if err != nil || deleted {
			return err
		}
		return deleteSingleNamedCancellation(tx, records, nameOrID)
	})
}

func deleteLegacyCancellations(tx *kernel.Tx, records []domain.SubscriptionCancellation, name string) (bool, error) {
	deleted := false
	for _, c := range records {
		if c.ItemID == "" && cancelwatch.SameName(c.SubName, name) {
			if _, err := kernel.Delete(tx, kernel.Cancellations, c.ID); err != nil {
				return false, err
			}
			deleted = true
		}
	}
	return deleted, nil
}

func deleteSingleNamedCancellation(tx *kernel.Tx, records []domain.SubscriptionCancellation, name string) error {
	var single *domain.SubscriptionCancellation
	for i := range records {
		if cancelwatch.SameName(records[i].SubName, name) {
			if single != nil {
				return nil
			}
			single = &records[i]
		}
	}
	if single == nil {
		return nil
	}
	_, err := kernel.Delete(tx, kernel.Cancellations, single.ID)
	return err
}

func (s service) Ignore(ctx context.Context, name string) (kernel.Receipt, error) {
	return s.do(ctx, "ignore", func(tx *kernel.Tx) error {
		_, ok, err := named(tx, kernel.Ignores, name, ignored)
		if err != nil || ok {
			return err
		}
		clean := plainname.Clean(strings.TrimSpace(name))
		return kernel.Put(tx, kernel.Ignores, domain.SubscriptionIgnore{
			ID: nameID("ignored", clean), SubName: clean, IgnoredOn: tx.Now()})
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
	clean := plainname.Clean(strings.TrimSpace(name))
	if !kernel.Seen(clean) {
		return none, false, problem("name", ProblemName)
	}
	records, err := kernel.List(tx, c)
	if err != nil {
		return none, false, err
	}
	for _, record := range records {
		if strings.EqualFold(plainname.Clean(strings.TrimSpace(nameOf(record))), clean) {
			return record, true, nil
		}
	}
	return none, false, nil
}

func nameID(kind, name string) string { return kind + "-" + strings.ToLower(strings.TrimSpace(name)) }
