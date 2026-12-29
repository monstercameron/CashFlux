// SPDX-License-Identifier: MIT

package accounts

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// A person who says what was in an account on a day has it from their bank. That stays true whatever is entered
// afterwards: an entry that arrives later for that day or an earlier one was in the balance already, and the correction only stood
// in for it. So the corrections follow every change of the entries, whichever area made it.

// holdsSaid makes the corrections of accounts fit what was said about their balances.
func holdsSaid(name string) kernel.Hook {
	return kernel.Hook{Name: name, Tables: []string{kernel.Transactions.Table(), kernel.Accounts.Table()}, Run: holdSaid, Mends: true}
}

// begun notes what somebody says is in an account when they add it. They read it from their bank, so older payments that
// come later, such as those of a file, were in it. Nothing or zero says nothing, because the form cannot tell them
// apart: such an account holds what its payments add up to.
func begun(account domain.Account, today time.Time, text string) (domain.Account, error) {
	if account.OpeningBalance.IsZero() {
		return account, nil
	}
	said, err := provisional.Said(account, nil, today, true)
	if err != nil {
		return account, err
	}
	said.Text = text
	account.SaidBalances = provisional.With(account.SaidBalances, said)
	return account, nil
}

// begunOtherwise is next with what was said first about prior changed along with its starting balance. As long as
// nothing older is recorded the two are one, and who corrects the starting balance corrects what they said. Afterwards
// a correction stands between them, and a starting balance says only where the account began.
func begunOtherwise(prior, next domain.Account, rows []domain.Transaction) domain.Account {
	if len(prior.SaidBalances) == 0 || prior.OpeningBalance == next.OpeningBalance {
		return next
	}
	first := prior.SaidBalances[0]
	corrected := slices.ContainsFunc(provisional.Of(prior, rows), func(row domain.Transaction) bool { return dateutil.CalendarDayUTC(row.Date).Equal(first.Day) })
	if corrected || first.Minor != reconcile.Stated(prior.OpeningBalance.Amount, reconcile.ConventionFor(prior)) {
		return next
	}
	if next.OpeningBalance.IsZero() {
		next.SaidBalances = provisional.Without(next.SaidBalances, first.Day)
		return next
	}
	first.Minor = reconcile.Stated(next.OpeningBalance.Amount, reconcile.ConventionFor(next))
	next.SaidBalances = provisional.With(next.SaidBalances, first)
	return next
}

// balanced is an account before and after a command, each with its entries.
type balanced struct {
	was, is       domain.Account
	before, after []domain.Transaction
	deltas        []kernel.Delta[domain.Transaction]
}

// turned reports whether the account reads its amounts in another way now, or in another currency.
func (b balanced) turned() bool {
	return b.was.Currency != b.is.Currency || reconcile.ConventionFor(b.was) != reconcile.ConventionFor(b.is)
}

// changedBalances returns the accounts with something said about their balance of which a command changed an amount.
func changedBalances(tx *kernel.Tx) ([]balanced, error) {
	rows, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	changed, err := kernel.Deltas(tx, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	of, was := map[string][]kernel.Delta[domain.Transaction]{}, map[string]domain.Account{}
	for _, d := range rows {
		if d.Before != nil && d.After != nil && sameMoney(*d.Before, *d.After) {
			continue
		}
		if d.Before != nil {
			of[d.Before.AccountID] = append(of[d.Before.AccountID], d)
		}
		if d.After != nil && (d.Before == nil || d.Before.AccountID != d.After.AccountID) {
			of[d.After.AccountID] = append(of[d.After.AccountID], d)
		}
	}
	for _, d := range changed {
		if d.Before != nil && d.After != nil {
			was[d.ID] = *d.Before
			of[d.ID] = of[d.ID] // also without a changed entry
		}
	}
	var out []balanced
	var after, before []domain.Transaction
	for _, id := range slices.Sorted(maps.Keys(of)) {
		account, found, err := kernel.Get(tx, kernel.Accounts, id)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		if after == nil {
			after, err = transactionsOf(tx, of)
			if err != nil {
				return nil, err
			}
			before = undone(after, rows)
		}
		b := balanced{was: account, is: account, before: before, after: after, deltas: of[id]}
		if earlier, there := was[id]; there {
			b.was = earlier
		}
		if len(b.is.SaidBalances) > 0 || len(provisional.Of(account, after)) > 0 {
			out = append(out, b)
		}
	}
	return out, nil
}

// transactionsOf returns the entries of the accounts in of, sized once so bulk changes across many
// accounts do not repeatedly reallocate and copy the whole ledger.
func transactionsOf(tx *kernel.Tx, of map[string][]kernel.Delta[domain.Transaction]) ([]domain.Transaction, error) {
	n := 0
	if err := kernel.EachRef(tx, kernel.Transactions, func(t *domain.Transaction) error {
		if _, concerned := of[t.AccountID]; concerned {
			n++
		}
		return nil
	}); err != nil {
		return nil, err
	}
	out := make([]domain.Transaction, 0, n)
	if n == 0 {
		return out, nil
	}
	if err := kernel.EachRef(tx, kernel.Transactions, func(t *domain.Transaction) error {
		if _, concerned := of[t.AccountID]; concerned {
			out = append(out, *t)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func sameMoney(a, b domain.Transaction) bool {
	return a.AccountID == b.AccountID && a.Amount == b.Amount && a.Date.Equal(b.Date) && a.Source == b.Source &&
		a.BalanceCheckpointAt.Equal(b.BalanceCheckpointAt)
}

// hearSaid notes what somebody says about a balance without saying it on the page of the account. Who changes the
// amount or the day of a correction in the list of transactions says another balance, and who deletes it says none
// any more. An account that reads its amounts in another way since had the balances that its books give now.
func hearSaid(tx *kernel.Tx) error {
	if tx.Undoing() {
		return nil // the account comes back with its entries
	}
	changed, err := changedBalances(tx)
	if err != nil {
		return err
	}
	for _, b := range changed {
		account, err := b.heard()
		if err != nil {
			return err
		}
		if !slices.EqualFunc(account.SaidBalances, b.is.SaidBalances, domain.SaidBalance.Is) {
			if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b balanced) heard() (domain.Account, error) {
	account := b.is
	if b.turned() {
		for _, s := range account.SaidBalances {
			now, err := provisional.Said(account, b.after, s.Day, s.Entered != nil)
			if err != nil {
				return account, err
			}
			now.Text = s.Text
			account.SaidBalances = provisional.With(account.SaidBalances, now)
		}
		return account, nil
	}
	fits, err := provisional.Hold(account, account.SaidBalances, b.after)
	if err != nil {
		return account, err
	}
	for _, d := range b.deltas {
		if d.Before != nil && corrects(*d.Before, account) &&
			(d.After == nil || !sameMoney(*d.Before, *d.After)) && missed(fits, *d.Before) {
			account.SaidBalances = provisional.Without(account.SaidBalances, d.Before.Date)
		}
		if d.After == nil || !corrects(*d.After, account) {
			continue
		}
		if _, named := provisional.On(b.is.SaidBalances, d.After.Date); named && !missed(fits, *d.After) {
			continue
		}
		now, err := provisional.Said(account, b.after, d.After.Date, true)
		if err != nil {
			return account, err
		}
		if old, there := provisional.On(b.is.SaidBalances, now.Day); there && old.Entered == nil {
			now.Entered, now.KnownTxnIDs = nil, nil
		}
		now.Text = d.After.Desc
		account.SaidBalances = provisional.With(account.SaidBalances, now)
	}
	return b.moved(account), nil
}

// corrects reports whether an entry stands for a balance that somebody said for the account, see provisional.Of.
func corrects(t domain.Transaction, account domain.Account) bool {
	return len(provisional.Of(account, []domain.Transaction{t})) > 0
}

// moved keeps in the balance of a day an entry of an earlier day that is on that day only since the command.
func (b balanced) moved(account domain.Account) domain.Account {
	for _, d := range b.deltas {
		if d.Before != nil && d.After != nil {
			account.SaidBalances = provisional.Moved(account, *d.Before, *d.After)
		}
	}
	return account
}

// missed reports whether the correction of a day is not the one that the day needs.
func missed(fits []provisional.Correction, correction domain.Transaction) bool {
	return slices.ContainsFunc(fits, func(c provisional.Correction) bool {
		return c.Before != nil && c.Before.Date.Equal(correction.Date) || c.After != nil && c.After.Date.Equal(correction.Date)
	})
}

// holdSaid makes the corrections fit what was said, see provisional.Hold.
func holdSaid(tx *kernel.Tx) error {
	changed, err := changedBalances(tx)
	if err != nil {
		return err
	}
	for _, b := range changed {
		said, err := b.days()
		if err != nil {
			return err
		}
		said, err = keepSameDayStatementAdjustments(tx, b, said)
		if err != nil {
			return err
		}
		changes, err := provisional.Hold(b.is, said, b.after)
		if err != nil {
			return err
		}
		for i, c := range changes {
			if c.After != nil {
				marked := debtsign.Mark(*c.After, c.Before, b.is)
				changes[i].After = &marked
			}
		}
		if err := putCorrections(tx, changes); err != nil {
			return err
		}
		if err := b.markWorkedOut(tx); err != nil {
			return err
		}
	}
	return nil
}

// days returns what was said about the balance. A correction of an earlier version, of which the account knows
// nothing, stands for the balance that its day had before the command.
func (b balanced) days() ([]domain.SaidBalance, error) {
	out := b.is.SaidBalances
	stood := provisional.Of(b.was, b.before)
	for _, row := range provisional.Of(b.is, b.after) {
		if _, named := provisional.On(out, row.Date); named {
			continue
		}
		account, rows := b.is, b.after
		_, wasNamed := provisional.On(b.was.SaidBalances, row.Date)
		if !b.turned() && !wasNamed && slices.ContainsFunc(stood, func(t domain.Transaction) bool { return t.Date.Equal(row.Date) }) {
			account, rows = b.was, b.before
		}
		said, err := provisional.OfCorrection(account, rows, row.Date)
		if err != nil {
			return nil, err
		}
		out = provisional.With(out, said)
	}
	return out, nil
}

// keepSameDayStatementAdjustments keeps a same-day said balance with Entered==nil from shifting its
// provisional checkpoint to cancel an adjustment booked for an unfinished statement match on that
// very day, while letting later said balances keep their own balances.
func keepSameDayStatementAdjustments(tx *kernel.Tx, b balanced, said []domain.SaidBalance) ([]domain.SaidBalance, error) {
	kept, started, err := unfinished(tx, b.is)
	if err != nil {
		return nil, err
	}
	var ids []string
	if started {
		ids = append(ids, kept.BookedIDs...)
	}
	if len(b.is.Reconciliations) == len(b.was.Reconciliations) {
		for _, d := range b.deltas {
			if d.Before == nil && d.After != nil && d.After.AccountID == b.is.ID &&
				strings.HasPrefix(d.ID, reconcile.AdjustmentPrefix) && !d.After.IsBalanceCheckpoint() &&
				!slices.Contains(ids, d.ID) {
				ids = append(ids, d.ID)
			}
		}
	}
	if len(ids) == 0 {
		return said, nil
	}
	conv := reconcile.ConventionFor(b.is)
	out := slices.Clone(said)
	for _, t := range b.after {
		if t.AccountID != b.is.ID || !slices.Contains(ids, t.ID) {
			continue
		}
		for i := range out {
			if out[i].Entered == nil && dateutil.CalendarDayUTC(out[i].Day).Equal(dateutil.CalendarDayUTC(t.Date)) {
				sum, err := money.SumMinor(out[i].Minor, reconcile.Stated(t.Amount.Amount, conv))
				if err != nil {
					return nil, unusableBalance()
				}
				out[i].Minor = sum
			}
		}
	}
	return out, nil
}

// markWorkedOut says which corrections the command changed only because they follow other entries: nobody said anything
// else about their day.
func (b balanced) markWorkedOut(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	for _, d := range deltas {
		row := d.After
		if row == nil {
			row = d.Before
		}
		if !row.IsBalanceCheckpoint() || row.AccountID != b.is.ID {
			continue
		}
		before, was := provisional.On(b.was.SaidBalances, row.Date)
		now, is := provisional.On(b.is.SaidBalances, row.Date)
		stays := d.Before != nil && d.After != nil && d.Before.AccountID == d.After.AccountID && d.Before.Date.Equal(d.After.Date)
		if was == is && (is || stays) && before.Is(now) {
			tx.WorkedOut(kernel.RefOf(kernel.Transactions, d.ID))
		}
	}
	return nil
}
