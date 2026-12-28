// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Balance is what an account holds, in the convention a person reads: money owed is negative.
type Balance struct {
	AccountID string
	Account   string
	// Day is the day the amounts are for. Transactions after it do not count.
	Day time.Time
	Now money.Money
	// Target and Difference are what a correction leads to and by how much it moves the balance.
	// They repeat Now and zero when nothing is asked for.
	Target     money.Money
	Difference money.Money
	// Corrections is how many earlier corrections a new one replaces, and Entry is the new one. It
	// differs from Difference when it stands in for earlier ones, and is zero when the
	// transactions alone give the balance.
	Corrections int
	Entry       money.Money
}

// BalanceUpdate says what the balance of an account was at the end of a day.
type BalanceUpdate struct {
	// EntryID is the id of the correction, from kernel.NewID when the form opens.
	EntryID string
	Target  money.Money
	// Owed says that Target is what is owed, typed without a sign.
	Owed bool
	// Day is when the balance was read. Zero is today.
	Day time.Time
	// Description is the text of the correction in the ledger, in the person's language.
	Description string
	CategoryID  string
	// Shown is the balance the person decided on. When it is no longer the balance of the account
	// the update is refused. Nil skips the check.
	Shown *money.Money
}

func (s service) Balance(ctx context.Context, accountID string) (Balance, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Balance, error) {
		c, err := readCorrection(r, accountID, nil, s.k.Today())
		return c.Balance, err
	})
}

func (s service) PreviewBalance(ctx context.Context, accountID string, update BalanceUpdate) (Balance, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Balance, error) {
		c, err := readCorrection(r, accountID, &update, s.k.Today())
		return c.Balance, err
	})
}

func (s service) SetBalance(ctx context.Context, accountID string, update BalanceUpdate) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.set-balance", func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		return correct(tx, account, update)
	})
}

// correction is a balance with what has to be booked to change it.
type correction struct {
	Balance
	// amount is in the convention of the account.
	amount int64
	// replaced are the corrections already on the account.
	replaced []domain.Transaction
}

// readCorrection works out the balance of an account on a day and what an update changes about it.
// The corrections already on the account are left out of the new one, which replaces them.
func readCorrection(r kernel.Reader, accountID string, update *BalanceUpdate, today time.Time) (correction, error) {
	account, err := kernel.Require(r, kernel.Accounts, accountID)
	if err != nil {
		return correction{}, err
	}
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return correction{}, err
	}
	return planCorrection(account, transactions, update, today)
}

// planCorrection computes the balance correction for account against transactions without reading
// from storage, so PreviewEdit can simulate the exact effect of correct before saving.
func planCorrection(account domain.Account, transactions []domain.Transaction, update *BalanceUpdate, today time.Time) (correction, error) {
	convention := reconcile.ConventionFor(account)
	out := correction{Balance: Balance{AccountID: account.ID, Account: account.Name, Day: dateutil.DayStart(today)}}
	if update != nil {
		signed := *update
		if update = &signed; update.Owed {
			negated, err := update.Target.NegChecked()
			if err != nil {
				var problems kernel.Problems
				problems.Add("balance", ProblemTooLarge)
				return correction{}, problems.Err()
			}
			update.Target, update.Owed = negated, false
		}
		if err := update.check(account, out.Day); err != nil {
			return correction{}, err
		}
		if !update.Day.IsZero() {
			out.Day = dateutil.DayStart(update.Day)
		}
	}
	booked, err := ledger.BalanceThrough(account, transactions, out.Day)
	if err != nil {
		return correction{}, err
	}
	out.Now = money.New(reconcile.Stated(booked.Amount, convention), account.Currency)
	out.Target, out.Difference, out.Entry = out.Now, money.Zero(account.Currency), money.Zero(account.Currency)
	out.replaced = provisional.Of(account.ID, transactions)
	out.Corrections = len(out.replaced)
	if update == nil {
		return out, nil
	}

	out.Target = money.New(update.Target.Amount, account.Currency)
	plain := make([]domain.Transaction, 0, len(transactions))
	for _, t := range transactions {
		if t.AccountID == account.ID && !t.IsBalanceCheckpoint() {
			plain = append(plain, t)
		}
	}
	recorded, err := ledger.BalanceThrough(account, plain, out.Day)
	if err != nil {
		return correction{}, err
	}
	out.amount, err = reconcile.Correction(recorded.Amount, out.Target.Amount, convention)
	if err == nil {
		out.Difference, err = out.Target.Sub(out.Now)
	}
	if err != nil {
		var problems kernel.Problems
		if errors.Is(err, money.ErrOverflow) {
			problems.Add("balance", ProblemTooLarge)
		} else {
			problems.Add("balance", ProblemUnusable)
		}
		return correction{}, problems.Err()
	}
	out.Entry = money.New(reconcile.Stated(out.amount, convention), account.Currency)
	return out, nil
}

// simulateCorrection returns the account and transaction list that correct would leave in place
// before loan reactions run, and reports whether any checkpoint rows were added or removed.
func simulateCorrection(r kernel.Reader, account domain.Account, all []domain.Transaction, update BalanceUpdate, now, today time.Time) (domain.Account, []domain.Transaction, bool, error) {
	plan, err := planCorrection(account, all, &update, today)
	if err != nil {
		return account, all, false, err
	}
	if update.repeats(plan) {
		return account, all, false, nil
	}
	entry, needed, err := plan.entry(r, account, update)
	if err != nil {
		return account, all, false, err
	}
	sim := all
	if len(plan.replaced) > 0 || needed {
		sim = make([]domain.Transaction, 0, len(all)+1)
		for _, t := range all {
			if slices.ContainsFunc(plan.replaced, func(old domain.Transaction) bool { return old.ID == t.ID }) {
				continue
			}
			sim = append(sim, t)
		}
		if needed {
			sim = append(sim, entry)
		}
	}
	account, err = confirmed(r, account, now, now)
	return account, sim, len(plan.replaced) > 0 || needed, err
}

// entry is the correction to book. needed is false when the transactions alone give the balance.
func (c correction) entry(r kernel.Reader, account domain.Account, update BalanceUpdate) (entry domain.Transaction, needed bool, err error) {
	entry, needed = provisional.New(update.EntryID, account.ID, update.Description, 0, c.amount, account.Currency, c.Day, c.Day)
	if !needed || update.CategoryID == "" {
		return entry, needed, nil
	}
	category, err := kernel.Require(r, kernel.Categories, update.CategoryID)
	if err != nil {
		return entry, false, err
	}
	if !entry.CategoryFits(category.Kind) {
		var problems kernel.Problems
		problems.Add("category", ProblemUnusable)
		return entry, false, problems.Err()
	}
	entry.CategoryID = update.CategoryID
	return entry, true, nil
}

// check refuses an update that cannot be meant.
func (u BalanceUpdate) check(account domain.Account, today time.Time) error {
	var problems kernel.Problems
	if account.Archived {
		problems.Add("account", ProblemArchived, account.Name)
	}
	if u.Target.Currency != "" && u.Target.Currency != account.Currency {
		problems.Add("balance", ProblemUnusable)
	} else if u.Target.ExceedsMax() {
		problems.Add("balance", ProblemTooLarge)
	}
	if !u.Day.IsZero() && dateutil.CalendarDayUTC(u.Day).After(today) {
		problems.Add("day", ProblemFutureBalance)
	}
	return problems.Err()
}

// correct books the difference between the balance on record and the one the person read, and marks
// the balance as fresh. account is the one as it is being saved.
func correct(tx *kernel.Tx, account domain.Account, update BalanceUpdate) error {
	plan, err := readCorrection(tx, account.ID, &update, tx.Today())
	if err != nil {
		return err
	}
	if update.repeats(plan) {
		return nil
	}
	if update.Shown != nil && *update.Shown != plan.Now {
		return kernel.ErrConflict
	}
	for _, old := range plan.replaced {
		if _, err := kernel.Delete(tx, kernel.Transactions, old.ID); err != nil {
			return err
		}
	}
	entry, needed, err := plan.entry(tx, account, update)
	if err != nil {
		return err
	}
	if needed {
		if err := kernel.Create(tx, kernel.Transactions, entry); err != nil {
			return err
		}
	}
	return putConfirmed(tx, account)
}

// putConfirmed saves an account with its balance confirmed now.
func putConfirmed(tx *kernel.Tx, account domain.Account) error {
	account, err := confirmed(tx, account, tx.Now(), tx.Now())
	if err != nil {
		return err
	}
	return kernel.Put(tx, kernel.Accounts, account)
}

// confirmed is domain.Account.ConfirmedAt, and keeps the first day also for an account that lost it before.
func confirmed(r kernel.Reader, account domain.Account, at, now time.Time) (domain.Account, error) {
	account, err := kernelread.KnownSince(r, account)
	return account.ConfirmedAt(at, now), err
}

// repeats reports whether the update was already made: its correction is there and is the one the
// account needs.
func (u BalanceUpdate) repeats(plan correction) bool {
	return len(plan.replaced) == 1 && plan.replaced[0].ID == u.EntryID &&
		plan.replaced[0].Amount.Amount == plan.amount && plan.replaced[0].Date.Equal(plan.Day)
}
