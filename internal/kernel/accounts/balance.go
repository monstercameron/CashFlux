// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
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
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/provisional"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Balance is what an account holds, in the convention a person reads: money owed is negative.
type Balance struct {
	AccountID string
	Account   string
	// Debt is set for an account meant for money owed, whichever way it stands now.
	Debt bool
	// Valued is set for a property, vehicle, or investment account tracked by market value.
	Valued bool
	// Day is the day the amounts are for. Transactions after it do not count. Earlier is set when it is before today.
	Day     time.Time
	Earlier bool
	Now     money.Money
	// Target and Difference are what a correction leads to and by how much it moves the balance.
	// They repeat Now and zero when nothing is asked for. ChangeBPS is the percentage move in
	// basis points (100 = 1.0%) when Now is positive.
	Target     money.Money
	Difference money.Money
	ChangeBPS  *int64
	// Corrections is how many corrections the day has, which a new one replaces, and Entry is the new one. It
	// differs from Difference when it stands in for another, and is zero when the
	// transactions and the corrections of earlier days give the balance.
	Corrections int
	Entry       money.Money
	// Until is the next day of which somebody said the balance. From there on nothing changes. It is zero when
	// there is none.
	Until time.Time
	// InterestMonths and InterestChange report how many later booked loan months change and by how
	// much what is owed changes (positive = more owed) when updating an earlier balance on a loan
	// recalculates later interest. TodayAfter is today's balance after the update and any such
	// recalculation.
	InterestMonths int
	InterestChange money.Money
	TodayAfter     money.Money
}

// BalanceUpdate says what the balance of an account was at the end of a day.
type BalanceUpdate struct {
	// EntryID is the id of the correction, from kernel.NewID when the form opens. It says that a second submit is one.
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
		if err != nil {
			return Balance{}, err
		}
		if err := c.projectToday(r, s.k.Now(), s.k.Today()); err != nil {
			return Balance{}, err
		}
		return c.Balance, nil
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
	account domain.Account
	rows    []domain.Transaction
	// said is everything that is said about the balance then, and changes what the corrections need for it.
	said    []domain.SaidBalance
	changes []provisional.Correction
	// entry is the new correction, or nil when none is needed. replaced are those of the same day.
	entry    *domain.Transaction
	replaced []domain.Transaction
}

// readCorrection works out the balance of an account on a day and what an update changes about it.
// The corrections that the day has already are left out of the new one, which replaces them.
func readCorrection(r kernel.Reader, accountID string, update *BalanceUpdate, today time.Time) (correction, error) {
	account, err := kernel.Require(r, kernel.Accounts, accountID)
	if err != nil {
		return correction{}, err
	}
	transactions, err := readOwnEntries(r, accountID)
	if err != nil {
		return correction{}, err
	}
	out, err := planCorrection(account, transactions, update, today)
	if err != nil {
		return correction{}, err
	}
	out.account, out.rows = account, transactions
	return out, nil
}

// checkOpening refuses to work with an account whose starting balance is damaged: no entry can make up for it. field is
// where a form says so.
func checkOpening(account domain.Account, field string) error {
	var problems kernel.Problems
	opening := account.OpeningBalance
	if !money.Keepable(opening.Amount) || opening.Currency != "" && opening.Currency != account.Currency {
		problems.Add(field, ProblemOpening, account.Name)
	}
	return problems.Err()
}

// checkUnsigned refuses an amount typed for an unsigned "You owe" field when it has the wrong
// currency, exceeds the limit, or carries a minus sign (which would otherwise double-negate into credit).
func checkUnsigned(field, currency string, amount money.Money) error {
	switch {
	case amount.Currency != "" && amount.Currency != currency:
		return refuse(field, ProblemUnusable)
	case amount.ExceedsMax():
		return refuse(field, ProblemTooLarge)
	case amount.IsNegative():
		return refuse(field, ProblemNegative)
	}
	return nil
}

// planCorrection computes the balance correction for account against transactions without reading
// from storage, so PreviewEdit can simulate the exact effect of correct before saving.
func planCorrection(account domain.Account, transactions []domain.Transaction, update *BalanceUpdate, today time.Time) (correction, error) {
	convention := reconcile.ConventionFor(account)
	out := correction{Balance: Balance{
		AccountID: account.ID, Account: account.Name, Debt: account.IsLiability(),
		Valued: isMarketValued(account), Day: dateutil.DayStart(today),
	}}
	if update != nil {
		signed := *update
		if update = &signed; update.Owed {
			if err := checkUnsigned("balance", account.Currency, update.Target); err != nil {
				return correction{}, err
			}
			negated, err := update.Target.NegChecked()
			if err != nil {
				return correction{}, refuse("balance", ProblemTooLarge)
			}
			update.Target, update.Owed = negated, false
		}
		if err := update.check(account, out.Day); err != nil {
			return correction{}, err
		}
		if !update.Day.IsZero() {
			out.Day = dateutil.DayStart(update.Day)
			out.Earlier = out.Day.Before(dateutil.DayStart(today))
		}
	}
	if err := checkOpening(account, "balance"); err != nil {
		return correction{}, err
	}
	booked, err := ledger.BalanceThrough(account, transactions, out.Day)
	if err != nil {
		return correction{}, err
	}
	out.Now = money.New(reconcile.Stated(booked.Amount, convention), account.Currency)
	out.Target, out.Difference, out.Entry = out.Now, money.Zero(account.Currency), money.Zero(account.Currency)
	out.InterestChange, out.TodayAfter = money.Zero(account.Currency), out.Now
	for _, t := range provisional.Of(account, transactions) {
		if dateutil.CalendarDayUTC(t.Date).Equal(out.Day) {
			out.replaced = append(out.replaced, t)
			out.changes = append(out.changes, provisional.Correction{Before: &t})
		}
	}
	out.Corrections = len(out.replaced)
	if update == nil {
		return out, nil
	}
	out.Target = money.New(update.Target.Amount, account.Currency)
	if out.Difference, err = out.Target.Sub(out.Now); err == nil {
		if out.Valued {
			out.ChangeBPS = valuationBPS(out.Difference.Amount, out.Now.Amount)
		}
		err = out.plan(account, transactions, *update, out.Day.Equal(dateutil.DayStart(today)))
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
	return out, nil
}

// plan works out the corrections of the account when the target is said for the day. onTheDay says that it is
// said on the day itself.
func (c *correction) plan(account domain.Account, transactions []domain.Transaction, update BalanceUpdate, onTheDay bool) error {
	said, err := provisional.Days(account, transactions)
	if err != nil {
		return err
	}
	now, err := provisional.Said(account, transactions, c.Day, onTheDay)
	if err != nil {
		return err
	}
	desc := plainname.Clean(update.Description)
	if len(desc) > domain.LongestText {
		desc = desc[:domain.LongestText]
	}
	now.Minor, now.Text = c.Target.Amount, desc
	c.said = provisional.With(said, now)
	if next := slices.IndexFunc(c.said, func(s domain.SaidBalance) bool { return s.Day.After(now.Day) }); next >= 0 {
		c.Until = c.said[next].Day
	}
	held, err := provisional.Hold(account, c.said, provisional.Kept(transactions, c.changes))
	if err != nil {
		return err
	}
	for _, change := range held {
		if change.After != nil && change.After.Date.Equal(now.Day) {
			c.entry = change.After
			c.entry.ID = cmp.Or(update.EntryID, c.entry.ID)
			c.Entry.Amount = reconcile.Stated(c.entry.Amount.Amount, reconcile.ConventionFor(account))
		}
	}
	c.changes = append(c.changes, held...)
	return nil
}

// projectToday computes TodayAfter (and any recalculated later loan interest) for PreviewBalance.
func (c *correction) projectToday(r kernel.Reader, now, today time.Time) error {
	account, rows := c.account, c.rows
	sim := provisional.Kept(rows, c.changes)
	afterAcc, err := c.confirmed(r, account, now)
	if err != nil {
		return err
	}
	if len(c.changes) > 0 {
		followed, months, owedDelta, err := followLoanInterest(r, account, afterAcc, rows, sim, c.said, now)
		if err != nil {
			return err
		}
		sim = followed
		c.InterestMonths = months
		c.InterestChange = money.New(owedDelta, account.Currency)
	}
	booked, err := ledger.BalanceThrough(afterAcc, sim, today)
	if err != nil {
		return err
	}
	c.TodayAfter = money.New(reconcile.Stated(booked.Amount, reconcile.ConventionFor(account)), account.Currency)
	return nil
}

// followLoanInterest simulates loans.bookShares (and holdSaid for any kept said balances) when a
// preview changes rows of an installment loan with booked interest.
func followLoanInterest(r kernel.Reader, prior, after domain.Account, beforeRows, sim []domain.Transaction,
	said []domain.SaidBalance, now time.Time) ([]domain.Transaction, int, int64, error) {
	if !after.IsInstallment() || !repay.HasBookedInterest(after.ID, beforeRows) {
		return sim, 0, 0, nil
	}
	simPrior := prior
	if simPrior.BalanceAsOf.Equal(after.BalanceAsOf) {
		simPrior.BalanceAsOf = time.Time{}
	}
	home, err := kernelread.PayableFor(r, after, now)
	if err != nil {
		return nil, 0, 0, err
	}
	followed, months, owedDelta, err := repay.FollowRows(simPrior, after, beforeRows, sim, now, home)
	if err != nil {
		return sim, 0, 0, nil
	}
	if len(said) > 0 {
		if again, err := provisional.Hold(after, said, followed); err == nil {
			followed = provisional.Kept(followed, again)
		}
	}
	return followed, months, owedDelta, nil
}

// simulateCorrection returns the account and transaction list that correct would leave in place
// before loan reactions run, and reports whether any checkpoint rows were added or removed.
func simulateCorrection(r kernel.Reader, account domain.Account, all []domain.Transaction, update BalanceUpdate,
	now, today time.Time) (domain.Account, []domain.Transaction, bool, error) {
	plan, err := planCorrection(account, all, &update, today)
	if err != nil {
		return account, all, false, err
	}
	if update.repeats(plan) {
		return account, all, false, nil
	}
	if err := plan.file(r, update.CategoryID); err != nil {
		return account, all, false, err
	}
	account, err = plan.confirmed(r, account, now)
	return account, provisional.Kept(all, plan.changes), len(plan.changes) > 0, err
}

// file puts the new correction into a category.
func (c correction) file(r kernel.Reader, categoryID string) error {
	if c.entry == nil || categoryID == "" {
		return nil
	}
	category, err := kernel.Require(r, kernel.Categories, categoryID)
	if err != nil {
		return err
	}
	if !c.entry.CategoryFits(category.Kind) {
		return refuse("category", ProblemUnusable)
	}
	c.entry.CategoryID = categoryID
	return nil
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
	if problems.CheckDay("day", u.Day); !u.Day.IsZero() && !dateutil.Mistyped(u.Day) && dateutil.CalendarDayUTC(u.Day).After(today) {
		problems.Add("day", ProblemFutureBalance)
	}
	return problems.Err()
}

// correct makes the balance of a day the one that the person read. The other days that somebody named keep theirs.
// account is the one as it is being saved.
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
	if err := plan.file(tx, update.CategoryID); err != nil {
		return err
	}
	if err := putCorrections(tx, plan.changes); err != nil {
		return err
	}
	if account, err = plan.confirmed(tx, account, tx.Now()); err != nil {
		return err
	}
	return kernel.Put(tx, kernel.Accounts, account)
}

// putCorrections writes what has to become of corrections.
func putCorrections(tx *kernel.Tx, changes []provisional.Correction) error {
	for _, change := range changes {
		var err error
		switch {
		case change.After == nil:
			_, err = kernel.Delete(tx, kernel.Transactions, change.Before.ID)
		case change.Before == nil:
			err = kernel.Create(tx, kernel.Transactions, *change.After)
		default:
			err = kernel.Put(tx, kernel.Transactions, *change.After)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// confirmed is the account with what is said about it then. What was read today is confirmed now, and the balance of an
// earlier day as of that day.
func (c correction) confirmed(r kernel.Reader, account domain.Account, now time.Time) (domain.Account, error) {
	account.SaidBalances = c.said
	if c.Day.Equal(dateutil.CalendarDayUTC(now)) {
		return confirmed(r, account, now, now)
	}
	return confirmedOn(r, account, c.Day, now)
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

// confirmedOn says that the balance was right at the end of a day. What was confirmed for a later one stays.
func confirmedOn(r kernel.Reader, account domain.Account, day, now time.Time) (domain.Account, error) {
	if !dateutil.RecordedDay(account.BalanceAsOf, now).After(day) {
		return confirmed(r, account, day, now)
	}
	account, err := kernelread.KnownSince(r, account)
	first := dateutil.RecordedDay(account.KnownFrom(), now)
	if first.IsZero() || day.Before(first) {
		account.KnownSince = day
	}
	return account, err
}

// repeats reports whether the update was already made: its correction is there and is the one the
// account needs.
func (u BalanceUpdate) repeats(plan correction) bool {
	return len(plan.replaced) == 1 && plan.replaced[0].ID == u.EntryID && plan.Difference.IsZero() &&
		plan.entry != nil && plan.entry.Amount == plan.replaced[0].Amount
}
