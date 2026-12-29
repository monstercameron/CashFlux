// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

func (s service) Form(ctx context.Context, id string) (Form, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Form, error) {
		item, err := requireLive(r, id)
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
		if item.Cadence == domain.CadenceSemimonthly {
			out.MonthDays[0], out.MonthDays[1] = item.MonthDays.Days()
		}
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
		item = item.SyncSpread(domain.Recurring{}, tx.Today())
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
		if !before.RemovedOn.IsZero() {
			return kernel.ErrNotFound
		}
		item, err := record(tx, form.Draft, before)
		if err != nil {
			return err
		}
		// Preserve cancelled state when syncing spread spans during an edit.
		marked, err := cancelledState(tx, before)
		if err != nil {
			return err
		}
		item.CancelledOn = marked
		item = item.SyncSpread(markedBefore(before, marked), tx.Today())
		item.CancelledOn = time.Time{}
		if err := keepPaid(tx, before, item); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Recurring, item)
	})
}

// keepPaid marks the due dates of a bill before its new first one as paid when a payment was found for them:
// they are listed no more, and a payment that came late would count for the next one.
func keepPaid(tx *kernel.Tx, item, after domain.Recurring) error {
	first := after.NextDue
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
	} else if d.Amount.Currency != before.Amount.Currency && !currency.Valid(d.Amount.Currency) {
		problems.Add("amount", ProblemRate, d.Amount.Currency)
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
		problems.CheckDay("nextDue", next)
	}
	item.MonthDays = twiceAMonth(&problems, d.MonthDays, item, before)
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
	category, exists, err := kernel.Get(tx, kernel.Categories, d.CategoryID)
	switch {
	case err != nil:
		return item, err
	case !exists && d.CategoryID != "" && d.CategoryID != before.CategoryID:
		problems.Add("category", ProblemCategory)
	case exists && !domain.CategoryFits(category.Kind, d.Amount.IsPositive(), false) &&
		(d.CategoryID != before.CategoryID || d.Amount.IsPositive() != before.Amount.IsPositive()):
		problems.Add("category", ProblemDirection)
	}
	return item, problems.Err()
}

// twiceAMonth returns the two days of an item that comes twice a month. When nobody chose them, one is the day of
// the next date and the other half a month away. An item from before the days could be chosen keeps the 1st and the
// 15th, whatever its next date is, until somebody changes how or when it comes.
func twiceAMonth(problems *kernel.Problems, chosen domain.MonthDays, item, before domain.Recurring) domain.MonthDays {
	if item.Cadence != domain.CadenceSemimonthly {
		return domain.MonthDays{}
	}
	first, second := before.MonthDays.Days()
	sameDays := chosen == domain.MonthDays{} || chosen == domain.MonthDays{first, second}
	if sameDays && before.Cadence == item.Cadence && sameDay(before.NextDue, item.NextDue) {
		return before.MonthDays
	}
	if chosen == (domain.MonthDays{}) {
		return domain.MonthDaysAround(item.NextDue.Day())
	}
	days, ok := domain.MonthDaysOf(chosen[0], chosen[1])
	switch {
	case !ok:
		problems.Add("monthDays", ProblemMonthDays)
	case !days.Have(item.NextDue):
		problems.Add("nextDue", ProblemNotThatDay)
	}
	return days
}

func sameDay(a, b time.Time) bool {
	return dateutil.CalendarDayUTC(a).Equal(dateutil.CalendarDayUTC(b))
}

func (s service) Pause(ctx context.Context, id string, paused bool) (kernel.Receipt, error) {
	return s.do(ctx, "pause", func(tx *kernel.Tx) error {
		item, err := requireLive(tx, id)
		if err != nil {
			return err
		}
		marked, err := cancelledState(tx, item)
		if err != nil {
			return err
		}
		before := markedBefore(item, marked)
		item.Paused = paused
		item.CancelledOn = marked
		item = item.SyncSpread(before, tx.Today())
		item.CancelledOn = time.Time{}
		return kernel.Put(tx, kernel.Recurring, item)
	})
}

func (s service) Remove(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.do(ctx, "remove", func(tx *kernel.Tx) error {
		item, err := requireLive(tx, id)
		if err != nil {
			return err
		}
		used, err := billUsedInHistory(tx, item)
		if err != nil {
			return err
		}
		if used {
			marked, err := cancelledState(tx, item)
			if err != nil {
				return err
			}
			before := markedBefore(item, marked)
			item.RemovedOn = tx.Today()
			item.CancelledOn = marked
			item = item.SyncSpread(before, tx.Today())
			item.CancelledOn = time.Time{}
			return kernel.Put(tx, kernel.Recurring, item)
		}
		_, err = kernel.Delete(tx, kernel.Recurring, id)
		return err
	})
}

func cancelledState(r kernel.Reader, item domain.Recurring) (time.Time, error) {
	cancelled, err := kernel.List(r, kernel.Cancellations)
	if err != nil {
		return time.Time{}, err
	}
	for _, c := range cancelled {
		if strings.EqualFold(strings.TrimSpace(c.SubName), strings.TrimSpace(item.Label)) {
			return c.CancelledOn, nil
		}
	}
	return time.Time{}, nil
}

func markedBefore(item domain.Recurring, cancelledOn time.Time) domain.Recurring {
	item.CancelledOn = cancelledOn
	return item
}

// billUsedInHistory reports whether a bill is still counted in a past month or the running month:
// it has a matched or booked payment, a transfer to its debt, or money put aside as a spread bill.
func billUsedInHistory(tx *kernel.Tx, item domain.Recurring) (bool, error) {
	today := tx.Today()
	for _, span := range item.SpreadSpans {
		if dateutil.CalendarDayUTC(span.From).Before(today) {
			return true, nil
		}
	}
	if len(item.SpreadSpans) == 0 && item.Smooths() && (item.CreatedAt.IsZero() || dateutil.CalendarDayUTC(item.CreatedAt).Before(today)) {
		return true, nil
	}
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return false, err
	}
	for _, link := range links {
		if link.Kind != domain.TxnLinkBillMatch || link.RecurringID != item.ID {
			continue
		}
		if t, exists, err := kernel.Get(tx, kernel.Transactions, link.Primary()); err != nil {
			return false, err
		} else if exists && !dateutil.CalendarDayUTC(t.Date).After(today) {
			return true, nil
		}
	}
	raw, err := kernelread.MarkedPaid(tx)
	if err != nil {
		return false, err
	}
	marked, err := bills.Paid(raw)
	if err != nil {
		return false, err
	}
	prefix := bills.RecurringBill(item.ID) + "|"
	for key, at := range marked {
		if bills.Skipped(at) || !strings.HasPrefix(key, prefix) {
			continue
		}
		due, parseErr := time.Parse(dateutil.Layout, strings.TrimPrefix(key, prefix))
		if parseErr != nil {
			continue
		}
		bookingID := bills.BookingID(item.ID, due)
		for _, side := range []string{"transaction", "out"} {
			if t, exists, err := kernel.Get(tx, kernel.Transactions, transfer.RowID(bookingID, side)); err != nil {
				return false, err
			} else if exists && !dateutil.CalendarDayUTC(t.Date).After(today) {
				return true, nil
			}
		}
	}
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return false, err
	}
	debt, paysDebt := txnclassify.DebtPaidBy(item, accounts)
	if !paysDebt {
		return false, nil
	}
	found := false
	err = kernel.EachRef(tx, kernel.Transactions, func(t *domain.Transaction) error {
		if t.IsTransfer() && t.TransferAccountID == debt.ID && t.Amount.IsNegative() && !dateutil.CalendarDayUTC(t.Date).After(today) {
			found = true
		}
		return nil
	})
	return found, err
}
