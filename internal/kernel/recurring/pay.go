// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

func (s service) Pay(ctx context.Context, payment Payment) (Paid, error) {
	var out Paid
	receipt, err := s.do(ctx, "pay", func(tx *kernel.Tx) error {
		out.Already = false
		item, err := scheduled(tx, payment.ID)
		if err != nil {
			return err
		}
		known, err := readDates(tx)
		if err != nil {
			return err
		}
		due := item.ScheduledOn(dateutil.CalendarDayUTC(payment.Due))
		if out.Already, err = known.dealtWith(item.ID, due); err != nil || out.Already {
			return err
		}
		if err := onSchedule(item, due); err != nil {
			return err
		}
		// A transfer to the debt that a bill pays may have paid it already, or nothing may be owed any more.
		payable, err := kernelread.Payable(tx, tx.Now())
		if err != nil {
			return err
		}
		if out.Already, err = payable.Settled(bills.RecurringBill(item.ID), due); err != nil || out.Already {
			return err
		}
		on := tx.Today()
		if !payment.On.IsZero() {
			on = dateutil.CalendarDayUTC(payment.On)
		}
		note := payment.Note
		if on.Equal(item.DayOf(due)) {
			note = ""
		}
		// What is left to pay this time says nothing about the next one, so item keeps its amount.
		open := item.For(due)
		if payment.Amount.Currency == "" && payment.Amount.Amount == 0 && item.Amount.IsNegative() {
			if open.Amount, err = remainingDue(payable, open, due); err != nil {
				return err
			}
		}
		paid, err := payment.of(open)
		if err != nil {
			return err
		}
		if err := payment.checkUseAmount(item); err != nil {
			return err
		}
		if err := book(tx, item, paid, due, on, note); err != nil {
			return err
		}
		changed, err := rememberDebt(tx, &item, item, paid.AccountID)
		if err != nil {
			return err
		}
		if payment.UseAmount && item.Amount != paid.Amount {
			item.Amount = paid.Amount
			changed = true
		}
		if due.Equal(item.NextDue) {
			if item, err = known.Next(item.Advance()); err != nil {
				return err
			}
			changed = true
		}
		if !changed {
			return nil // Something earlier is still open.
		}
		return kernel.Put(tx, kernel.Recurring, item)
	})
	if err != nil {
		return Paid{}, err
	}
	out.Receipt = receipt
	return out, nil
}

// remainingDue returns the still-unpaid negative amount for an open due date of a bill.
func remainingDue(payable repay.Household, item domain.Recurring, due time.Time) (money.Money, error) {
	whole, err := item.Amount.NegChecked()
	if err != nil {
		return money.Money{}, problem("amount", ProblemAmount)
	}
	rest, err := payable.Rest(bills.Bill{AccountID: bills.RecurringBill(item.ID), Amount: whole, DueDate: due})
	if err != nil {
		return money.Money{}, err
	}
	neg, err := rest.NegChecked()
	if err != nil {
		return money.Money{}, problem("amount", ProblemAmount)
	}
	return neg, nil
}

// checkUseAmount verifies that UseAmount carries a valid amount in the item's own currency.
func (p Payment) checkUseAmount(item domain.Recurring) error {
	if !p.UseAmount {
		return nil
	}
	switch {
	case p.Amount.Currency == "" && p.Amount.Amount == 0:
		return problem("amount", ProblemAmount)
	case p.Amount.ExceedsMax():
		return problem("amount", ProblemTooLarge)
	case p.Amount.Currency != item.Amount.Currency:
		return problem("amount", ProblemItemCurrency, item.Amount.Currency)
	}
	return nil
}

// of returns the item as it was paid this time.
func (p Payment) of(item domain.Recurring) (domain.Recurring, error) {
	if p.AccountID != "" {
		item.AccountID = p.AccountID
	}
	if p.Amount.Currency == "" && p.Amount.Amount == 0 {
		return item, nil
	}
	amount := p.Amount
	if !amount.IsPositive() {
		return item, problem("amount", ProblemAmount)
	}
	if amount.ExceedsMax() {
		return item, problem("amount", ProblemTooLarge)
	}
	var err error
	if item.Amount.IsNegative() {
		amount, err = amount.NegChecked()
	}
	item.Amount = amount
	return item, err
}

func (s service) MarkAllPaid(ctx context.Context, list ...Bill) (kernel.Receipt, error) {
	return s.do(ctx, "markPaid", func(tx *kernel.Tx) error {
		for _, bill := range list {
			if err := checkMarkTarget(tx, bill); err != nil {
				return err
			}
		}
		if _, err := kernelread.MarkedPaid(tx); err != nil {
			return err
		}
		var payable *repay.Household
		changed := false
		for _, bill := range list {
			if payable == nil {
				h, err := kernelread.Payable(tx, tx.Now())
				if err != nil {
					return err
				}
				payable = &h
			}
			named, err := kernelread.NamedDay(tx, bill.ID, bill.Due)
			if err != nil {
				return err
			}
			ok, at, err := payable.MarkAt(bill.ID, named)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if err := mark(tx, bill.ID, bill.Due, at); err != nil {
				return err
			}
			changed = true
			payable = nil // a mark can shift later payments onto another due date in the same batch
		}
		if !changed {
			return nil
		}
		return match(tx) // an older due date that was open can have held up a payment for a later one
	})
}

func (s service) SetKeep(ctx context.Context, amount money.Money) (kernel.Receipt, error) {
	return s.do(ctx, "setKeep", func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		amount.Currency = strings.ToUpper(strings.TrimSpace(amount.Currency))
		if amount.IsNegative() || amount.Currency == "" {
			return problem("amount", ProblemAmount)
		}
		if amount.ExceedsMax() {
			return problem("amount", ProblemTooLarge)
		}
		// A change of the rate would change it, but without one it cannot be compared at all.
		if _, err := kernelread.Rates(household).Convert(amount, household.BaseCurrency); err != nil {
			return problem("amount", ProblemRate, amount.Currency)
		}
		raw, err := json.Marshal(amount)
		if err != nil {
			return fmt.Errorf("recurring: remember the amount to keep: %w", err)
		}
		return kernel.SetValue(tx, kernel.Values, bills.KeepKey, string(raw))
	})
}

func (s service) MarkPaid(ctx context.Context, billID string, due time.Time) (kernel.Receipt, error) {
	return s.MarkAllPaid(ctx, Bill{ID: billID, Due: due})
}

// checkMarkTarget refuses a bill whose item or debt is gone, paused, not a debt with a payment due,
// or whose date is missing, invalid, or not on schedule.
func checkMarkTarget(tx *kernel.Tx, bill Bill) error {
	if bill.Due.IsZero() {
		return problem("due", ProblemNoDate, bill.ID)
	}
	if err := kernel.CheckDay("due", bill.Due); err != nil {
		return err
	}
	if itemID, repeats := bills.RecurringIDFromAccount(bill.ID); repeats {
		item, err := scheduled(tx, itemID)
		if err != nil {
			return err
		}
		due := item.ScheduledOn(dateutil.CalendarDayUTC(bill.Due))
		switch {
		case item.Paused:
			return problem("item", ProblemPaused, item.Label)
		case item.NextDue.IsZero():
			return problem("due", ProblemNoDate, item.Label)
		case len(item.DueDates(due, due)) == 0:
			return problem("due", ProblemNotDue, item.Label, due)
		}
		return nil
	}
	acc, err := kernel.Require(tx, kernel.Accounts, bill.ID)
	if err != nil {
		return err
	}
	if acc.Archived || acc.Class != domain.ClassLiability || acc.Type == domain.TypeUtilities || acc.DueDayOfMonth <= 0 || acc.MinPayment.IsZero() {
		return problem("account", ProblemAccount)
	}
	return nil
}

// mark remembers that a due date is paid. at is now, or bills.PaidAt for a payment that is entered with it.
func mark(tx *kernel.Tx, billID string, due, at time.Time) error {
	due, err := kernelread.NamedDay(tx, billID, due)
	if err != nil {
		return err
	}
	raw, err := kernelread.MarkedPaid(tx)
	if err != nil {
		return err
	}
	if raw, err = bills.MarkPaid(raw, billID, due, at); err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, bills.PaidKey, raw)
}

func (s service) Skip(ctx context.Context, itemID string, due time.Time) (kernel.Receipt, error) {
	return s.do(ctx, "skip", func(tx *kernel.Tx) error {
		item, err := scheduled(tx, itemID)
		if err != nil {
			return err
		}
		known, err := readDates(tx)
		if err != nil {
			return err
		}
		due := item.ScheduledOn(dateutil.CalendarDayUTC(due))
		if err := known.open(item, due); err != nil {
			return err
		}
		accounts, err := kernel.List(tx, kernel.Accounts)
		if err != nil {
			return err
		}
		if txnclassify.PaysArchived(item, accounts) {
			return problem("account", ProblemAccount)
		}
		payable, err := kernelread.Payable(tx, tx.Now())
		if err != nil {
			return err
		}
		if done, err := payable.Settled(bills.RecurringBill(item.ID), due); err != nil {
			return err
		} else if done {
			return problem("due", ProblemNotDue, item.Label, item.DayOf(due))
		}
		raw, err := kernelread.MarkedPaid(tx)
		if err != nil {
			return err
		}
		if raw, err = bills.MarkSkipped(raw, bills.RecurringBill(item.ID), due, tx.Now()); err != nil {
			return err
		}
		if err := kernel.SetValue(tx, kernel.Values, bills.PaidKey, raw); err != nil {
			return err
		}
		if err := match(tx); err != nil { // as in MarkAllPaid
			return err
		}
		return keepHistoryOf(tx, item.ID)
	})
}

// open refuses a due date that an item does not have or that is dealt with.
func (d dates) open(item domain.Recurring, due time.Time) error {
	if err := onSchedule(item, due); err != nil {
		return err
	}
	done, err := d.dealtWith(item.ID, due)
	if err == nil && done {
		err = problem("due", ProblemNotDue, item.Label, item.DayOf(due))
	}
	return err
}

// onSchedule refuses a day on which an item is not due.
func onSchedule(item domain.Recurring, due time.Time) error {
	switch {
	case item.Paused:
		return problem("item", ProblemPaused, item.Label)
	case item.NextDue.IsZero() || due.IsZero():
		return problem("due", ProblemNoDate, item.Label)
	case due.Before(item.NextDue) || len(item.DueDates(due, due)) == 0:
		return problem("due", ProblemNotDue, item.Label, due)
	}
	return nil
}

func (s service) PostDue(ctx context.Context) (Posted, error) {
	var out Posted
	receipt, err := s.k.Do(ctx, kernel.Command{Name: "recurring.postDue", Needs: kernel.Automatic, Plan: func(tx *kernel.Tx) (err error) {
		out.Count, err = postDue(tx)
		return err
	}})
	if err != nil {
		return Posted{}, err
	}
	out.Receipt = receipt
	return out, nil
}

// BookDue is PostDue as a part of another command, such as the run of a workflow, which is then undone with it. What
// that command has paid so far is matched first, so that no bill is booked that it has just paid.
func BookDue(tx *kernel.Tx) (int, error) {
	if err := matchChanged(tx); err != nil {
		return 0, err
	}
	return postDue(tx)
}

// postDue books what is due and returns how many due dates that were.
func postDue(tx *kernel.Tx) (int, error) {
	items, err := kernelread.Recurring(tx)
	if err != nil {
		return 0, err
	}
	known, err := readDates(tx)
	if err != nil {
		return 0, err
	}
	open, err := readUnbooked(tx, items, known.Settled, tx.Today())
	if err != nil {
		return 0, err
	}
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return 0, err
	}
	var payable repay.Household
	if open.count > 0 {
		if payable, err = kernelread.Payable(tx, tx.Now()); err != nil {
			return 0, err
		}
	}
	booked := 0
	for _, item := range items {
		if !booksItself(item) || txnclassify.PaysArchived(item, accounts) {
			continue
		}
		count, err := catchUp(tx, known, open, payable, kernelread.ByDay(item))
		if err != nil {
			return 0, err
		}
		booked += count
	}
	return booked, nil
}

// catchUp books every open due date of an item up to today and returns how many there were. The next due
// date stays at one that was marked, skipped or paid by an earlier command, so that undoing that command
// opens it again. A booking after it ends that, because it changes the list of what is marked, and only a
// command whose records are as it left them can be undone. A match goes back by itself: see reopen. The next
// due date stays for good at one whose booking somebody took back, which is for them to pay or to skip.
//
// payable is from before the command, and has what each of its bookings to a debt asks for: nothing is booked to one
// that is paid off, and never more than what pays it off.
func catchUp(tx *kernel.Tx, known dates, open unbooked, payable repay.Household, item domain.Recurring) (int, error) {
	today, first, count, stays := tx.Today(), item.NextDue, 0, false
	held, passed, linked := false, item, item.PaysAccountID
	for i := 0; i < maxDates && !item.DayOf(item.NextDue).After(today) && !item.Ended(item.NextDue); i++ {
		done, err := known.dealtWith(item.ID, item.NextDue)
		if err != nil {
			return 0, err
		}
		pays, nothing := item.For(item.NextDue), false
		if !done && item.Amount.IsNegative() {
			if nothing, err = payable.NothingLeft(bills.RecurringBill(item.ID), item.NextDue); err != nil {
				return 0, err
			}
			if !nothing {
				if pays.Amount, err = remainingDue(payable, pays, item.NextDue); err != nil {
					return 0, err
				}
				nothing = pays.Amount.IsZero()
			}
		}
		if open.takenBack(item.ID, item.NextDue) {
			stays = true
		} else if done {
			held = held || known.marked(item.ID, item.NextDue)
		} else if !nothing {
			day := item.DayOf(item.NextDue)
			err := book(tx, item, pays, item.NextDue, day, "")
			if errors.Is(err, kernel.ErrInvalid) {
				tx.Notify(NoticeNotPosted, item.Label, day)
				break
			}
			if err != nil {
				return 0, err
			}
			count++
			held = false
			// passed is what is saved, also when the next due date stays.
			if _, err := rememberDebt(tx, &passed, item, item.AccountID); err != nil {
				return 0, err
			}
			item.PaysAccountID = passed.PaysAccountID
		}
		item = item.Advance()
		if !held && !stays {
			passed = item
		}
	}
	if passed.NextDue.Equal(first) && passed.PaysAccountID == linked {
		return count, nil
	}
	return count, kernel.Put(tx, kernel.Recurring, passed)
}

// book stages the transactions of one due date, dated when, and remembers that it was booked. It
// checks everything before it stages anything. item is the bill as it was paid this time, and expected
// as it is planned.
func book(tx *kernel.Tx, expected, item domain.Recurring, due, when time.Time, note string) error {
	rows, err := payment(tx, expected, item, due, dateutil.CalendarDayUTC(when))
	if err != nil {
		return err
	}
	for i := range rows {
		rows[i].Note = note
	}
	for _, row := range rows {
		// The id follows from the due date, so a row that is already there is this very payment.
		_, exists, err := kernel.Get(tx, kernel.Transactions, row.ID)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		if err := kernel.Create(tx, kernel.Transactions, row); err != nil {
			return err
		}
	}
	receipt, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("recurring: remember the booking: %w", err)
	}
	if err := kernel.SetValue(tx, kernel.Values, bills.BookedKey(item.ID, due), string(receipt)); err != nil {
		return err
	}
	return mark(tx, bills.RecurringBill(item.ID), due, bills.PaidAt(tx.Now(), when))
}

// payment returns the transactions to book. A payment to a debt is a transfer to it, whatever was paid
// this time: the planned amount is what tells which debt a bill belongs to.
func payment(tx *kernel.Tx, expected, item domain.Recurring, due, when time.Time) ([]domain.Transaction, error) {
	if item.AccountID == "" {
		return nil, problem("account", ProblemNeedsAccount)
	}
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	from, ok := domain.AccountByID(accounts, item.AccountID)
	size, err := item.Amount.AbsChecked()
	switch {
	case !ok || !canPayFrom(from):
		return nil, problem("account", ProblemAccount)
	case expected.PaysAccountID != "" && expected.PaysAccountID == item.AccountID:
		return nil, problem("account", ProblemAccount)
	case item.Label == "":
		return nil, problem("name", ProblemName)
	case err != nil || size.IsZero():
		return nil, problem("amount", ProblemAmount)
	case item.Amount.Currency != from.Currency:
		return nil, problem("amount", ProblemCurrency, from.Name, from.Currency)
	}
	row := domain.Transaction{Date: when, Desc: item.Label, Source: domain.TxnSourceRecurring}
	id := bills.BookingID(item.ID, due)
	expected.AccountID = item.AccountID
	to, isDebt := txnclassify.DebtPaidBy(expected, accounts)
	if !isDebt {
		if txnclassify.PaysArchived(expected, accounts) {
			return nil, problem("account", ProblemAccount)
		}
		row.ID, row.AccountID = transfer.RowID(id, "transaction"), item.AccountID
		row.Amount = item.Amount
		// An older version could turn the category of a bill into one for income. The payment then waits for one.
		category, exists, err := kernel.Get(tx, kernel.Categories, item.CategoryID)
		if err != nil {
			return nil, err
		}
		if !exists || row.CategoryFits(category.Kind) {
			row.CategoryID = item.CategoryID
		}
		return []domain.Transaction{row}, nil
	}
	household, err := kernel.Settings(tx)
	if err != nil {
		return nil, err
	}
	sent, received, err := transfer.Amounts(from, to, size.Amount, 0, kernelread.Rates(household))
	if err != nil {
		return nil, problem("amount", ProblemAmount)
	}
	row.TransferGroupID, row.Reviewed = transfer.RowID(id, "group"), true
	out, in := row, row
	out.ID, out.AccountID, out.TransferAccountID = transfer.RowID(id, "out"), from.ID, to.ID
	out.Amount, out.Payee = sent, to.Name
	in.ID, in.AccountID, in.TransferAccountID = transfer.RowID(id, "in"), to.ID, from.ID
	in.Amount, in.Payee = received, from.Name
	return []domain.Transaction{out, in}, nil
}
