// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

func (s service) Pay(ctx context.Context, payment Payment) (Paid, error) {
	var out Paid
	receipt, err := s.do(ctx, "pay", func(tx *kernel.Tx) error {
		out.Already = false
		item, err := kernel.Require(tx, kernel.Recurring, payment.ID)
		if err != nil {
			return err
		}
		known, err := readDates(tx)
		if err != nil {
			return err
		}
		item = byDay(item)
		due := dateutil.CalendarDayUTC(payment.Due)
		if out.Already, err = known.dealtWith(item.ID, due); err != nil || out.Already {
			return err
		}
		switch {
		case item.Paused:
			return problem("item", ProblemPaused, item.Label)
		case item.NextDue.IsZero():
			return problem("due", ProblemNoDate, item.Label)
		case due.Before(item.NextDue) || len(item.DueDates(due, due)) == 0:
			return problem("due", ProblemNotDue, item.Label, due)
		}
		note := payment.Note
		if due.Equal(dateutil.CalendarDayUTC(tx.Now())) {
			note = ""
		}
		if err := book(tx, item, due, tx.Now(), note); err != nil {
			return err
		}
		if !due.Equal(item.NextDue) {
			return nil // Something earlier is still open.
		}
		if item, err = known.open(item.Advance()); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Recurring, item)
	})
	if err != nil {
		return Paid{}, err
	}
	out.Receipt = receipt
	return out, nil
}

func (s service) MarkPaid(ctx context.Context, billID string, due time.Time) (kernel.Receipt, error) {
	return s.do(ctx, "markPaid", func(tx *kernel.Tx) error { return mark(tx, billID, due) })
}

func mark(tx *kernel.Tx, billID string, due time.Time) error {
	raw, _, err := kernel.Value(tx, kernel.Values, bills.PaidKey)
	if err != nil {
		return err
	}
	if raw, err = bills.MarkPaid(raw, billID, due, tx.Now()); err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, bills.PaidKey, raw)
}

func (s service) PostDue(ctx context.Context) (Posted, error) {
	var out Posted
	receipt, err := s.k.Do(ctx, kernel.Command{Name: "recurring.postDue", Needs: kernel.Automatic, Plan: func(tx *kernel.Tx) error {
		out.Count = 0
		items, err := kernel.List(tx, kernel.Recurring)
		if err != nil {
			return err
		}
		known, err := readDates(tx)
		if err != nil {
			return err
		}
		for _, item := range items {
			if !item.Active() || !item.Autopost || item.AccountID == "" || item.NextDue.IsZero() {
				continue
			}
			count, err := catchUp(tx, known, byDay(item))
			if err != nil {
				return err
			}
			out.Count += count
		}
		return nil
	}})
	if err != nil {
		return Posted{}, err
	}
	out.Receipt = receipt
	return out, nil
}

// catchUp books every open due date of an item up to today and returns how many there were.
func catchUp(tx *kernel.Tx, known dates, item domain.Recurring) (int, error) {
	today, count, moved := dateutil.CalendarDayUTC(tx.Now()), 0, false
	for i := 0; i < maxDates && !item.NextDue.After(today); i++ {
		done, err := known.dealtWith(item.ID, item.NextDue)
		if err != nil {
			return 0, err
		}
		if !done {
			err := book(tx, item, item.NextDue, item.NextDue, "")
			if errors.Is(err, kernel.ErrInvalid) {
				tx.Notify(NoticeNotPosted, item.Label, item.NextDue)
				break
			}
			if err != nil {
				return 0, err
			}
			count++
		}
		item, moved = item.Advance(), true
	}
	if !moved {
		return 0, nil
	}
	return count, kernel.Put(tx, kernel.Recurring, item)
}

// book stages the transactions of one due date, dated when, and remembers that it was booked. It
// checks everything before it stages anything.
func book(tx *kernel.Tx, item domain.Recurring, due, when time.Time, note string) error {
	rows, err := payment(tx, item, due, dateutil.CalendarDayUTC(when))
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
	return mark(tx, bills.RecurringBill(item.ID), due)
}

// payment returns the transactions to book. A payment to a debt is a transfer to it.
func payment(tx *kernel.Tx, item domain.Recurring, due, when time.Time) ([]domain.Transaction, error) {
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
	case !ok:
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
	to, isDebt := txnclassify.RecurringLiabilityDestination(item, accounts)
	if !isDebt {
		row.ID, row.AccountID = transfer.RowID(id, "transaction"), item.AccountID
		row.CategoryID, row.Amount = item.CategoryID, item.Amount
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
