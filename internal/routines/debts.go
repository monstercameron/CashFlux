// SPDX-License-Identifier: MIT

package routines

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Copies keeps the open workspace as it is before saved data is corrected.
type Copies interface {
	// KeepCopy returns once the copy is on the device. When the household changed meanwhile, it keeps none and
	// returns kernel.ErrConflict.
	KeepCopy(ctx context.Context, why settings.CopyWhy) (settings.Copy, error)
	RemoveCopy(ctx context.Context, copyID string) error
}

// debts gives the debts that stored what is owed as a positive number the sign that every other account has
// (#530). It keeps a copy first, and without one it corrects nothing. Debts that need an answer wait for a
// person, and so do those whose correction somebody has undone. What is booked on a debt that waits can be corrected as well, so the rest of the work goes on.
func (r *Routines) debts(ctx context.Context) ([]kernel.Notice, error) {
	unsynced, wait := r.unsynced, r.wait
	found, err := r.host.Accounts.DebtRepairs(ctx, accounts.DebtQuery{Scope: accounts.OpenDebts, Unsynced: unsynced})
	if err != nil {
		return nil, err
	}
	why, ready, waits := settings.CopyLateDebts, []accounts.DebtRepairRow(nil), false
	for _, row := range found.Rows {
		waits = waits || row.State == accounts.DebtWaits
		if row.State != accounts.DebtReady || r.stuck[row.AccountID] {
			continue
		}
		ready = append(ready, row)
		if row.On.IsZero() {
			why = settings.CopyDebts
		}
	}
	switch {
	case !found.CanEdit || len(ready) == 0 && !waits:
		return nil, nil
	case wait > 0:
		// The other side of a payment may still be on another device, and without it the payment looks like a
		// purchase.
		r.lookAfter(wait)
		return nil, nil
	case len(ready) == 0:
		return nil, nil // they wait until sync has brought everything
	case r.o.Copies == nil:
		return nil, errors.New("routines: there is no place for a copy, so the debts were not corrected")
	}
	kept, err := r.o.Copies.KeepCopy(ctx, why)
	if errors.Is(err, kernel.ErrConflict) {
		r.Look()
		return nil, nil
	}
	if err != nil {
		r.o.Log.ErrorContext(ctx, "no copy, so the debts were not corrected", "err", err)
		r.say(ctx, id("debts", r.today()), kernel.Notice{Code: "routines.debts"}, kernel.Notice{Code: "routines.debts.text"})
		return nil, nil
	}
	corrected := 0
	for _, row := range ready {
		// Each is a change of its own, so that a crash leaves every debt either corrected or as it was.
		receipt, err := r.host.Accounts.RepairDebt(ctx, row.AccountID, accounts.DebtRepair{Copy: kept.ID, Expected: &row.Full.After, Unsynced: unsynced})
		switch {
		case errors.Is(err, kernel.ErrConflict):
			r.Look() // it changed just now
		case err != nil:
			r.o.Log.ErrorContext(ctx, "a debt was not corrected", "account", row.AccountID, "err", err)
			r.stuck[row.AccountID] = true // until the app is opened again, and not with a new copy each time
			r.say(ctx, id("debt", row.AccountID, r.today()), kernel.Notice{Code: "routines.debt", Args: []any{row.Account}}, kernel.Notice{Code: "routines.debt.text"})
		case receipt.Changed():
			corrected++
			r.tellCorrected(ctx, row, kept.ID)
			for _, notice := range receipt.Notices { // such as entries that need another category
				r.post(ctx, notifications.Info, id("debt-said", row.AccountID, kept.ID, notice.Code), kernel.Notice{Code: "routines.debt.done", Args: []any{row.Account}}, notice)
			}
		}
	}
	if corrected == 0 {
		if err := r.o.Copies.RemoveCopy(ctx, kept.ID); err != nil {
			return nil, fmt.Errorf("remove a copy that nothing was corrected after: %w", err)
		}
	}
	return nil, nil
}

// lookAfter looks again after a while. It keeps one timer, because a sync that needs a person can hold the
// debts back for days, and every look in that time comes here.
func (r *Routines) lookAfter(wait time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.waiting {
		return
	}
	r.waiting = true
	r.o.After(wait, func() {
		r.mu.Lock()
		r.waiting = false
		r.mu.Unlock()
		r.Look()
	})
}

// tellCorrected says what a person will notice: another balance, and months that count differently.
func (r *Routines) tellCorrected(ctx context.Context, row accounts.DebtRepairRow, copyID string) {
	body := kernel.Notice{Code: "routines.debt.months"}
	switch {
	case row.Before != row.After:
		body.Code, body.Args = "routines.debt.raised", []any{r.owed(row.After), r.owed(row.Before)}
		if row.After.Amount > row.Before.Amount {
			body.Code = "routines.debt.lowered"
		}
		if len(row.Months) > 0 {
			body.Code += ".months"
		}
	case len(row.Months) == 0:
		return
	}
	r.post(ctx, notifications.Info, id("debt-done", row.AccountID, copyID), kernel.Notice{Code: "routines.debt.done", Args: []any{row.Account}}, body)
}

// owed writes the balance of a debt: "$720.00 owed".
func (r *Routines) owed(balance money.Money) string {
	key := "accounts.debtOwed"
	if balance.IsPositive() {
		key = "accounts.debtCredit"
	}
	return kernelcopy.Text(kernel.Notice{Code: key, Args: []any{balance.Abs()}}, r.o.Translate).String()
}
