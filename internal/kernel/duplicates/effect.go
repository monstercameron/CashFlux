// SPDX-License-Identifier: MIT

package duplicates

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// effects returns what the plan does to the balance of each account it touches.
func (p *plan) effects() ([]Effect, error) {
	var out []Effect
	for _, row := range p.stays.Rows() {
		account := p.b.accounts[row.AccountID]
		before, err := p.b.rowsOf(account.ID)
		if err != nil {
			return nil, err
		}
		effect, changes, err := p.effect(account, before)
		if err != nil {
			return nil, err
		}
		if changes {
			out = append(out, effect)
		}
	}
	return out, nil
}

// afterRows returns the entries of account after the merge (including loan interest and taxes
// updated by repay.Book.Follow, matching loans.bookShares), along with the rows removed/changed
// before and added/changed after.
func (p *plan) afterRows(account domain.Account, rows []domain.Transaction) (afterRows, beforeDiff, afterDiff []domain.Transaction, err error) {
	beforeOwn, afterOwn := ownRows(p.before, account.ID), ownRows(p.after, account.ID)
	afterRows = slices.DeleteFunc(slices.Clone(rows), func(t domain.Transaction) bool {
		return slices.ContainsFunc(beforeOwn, func(old domain.Transaction) bool { return old.ID == t.ID })
	})
	afterRows = append(afterRows, afterOwn...)
	if !account.IsInstallment() {
		return afterRows, beforeOwn, afterOwn, nil
	}
	changes := loanChanges(beforeOwn, afterOwn)
	book := repay.NewBook(account, afterRows, p.b.now)
	if _, err = book.Follow(repay.IncludedPart, changes, repay.Scope{}); err != nil {
		return nil, nil, nil, err
	}
	if _, err = book.Follow(repay.InterestPart, changes, repay.Scope{}); err != nil {
		return nil, nil, nil, err
	}
	beforeDiff, afterDiff = diffRows(account.ID, rows, book.Rows)
	return book.Rows, beforeDiff, afterDiff, nil
}

func ownRows(rows []domain.Transaction, accountID string) []domain.Transaction {
	var out []domain.Transaction
	for _, t := range rows {
		if t.AccountID == accountID {
			out = append(out, t)
		}
	}
	return out
}

func loanChanges(before, after []domain.Transaction) []repay.Change {
	var out []repay.Change
	for i := range before {
		if j := slices.IndexFunc(after, func(a domain.Transaction) bool { return a.ID == before[i].ID }); j >= 0 {
			out = append(out, repay.Change{Before: &before[i], After: &after[j]})
		} else {
			out = append(out, repay.Change{Before: &before[i]})
		}
	}
	for j := range after {
		if !slices.ContainsFunc(before, func(b domain.Transaction) bool { return b.ID == after[j].ID }) {
			out = append(out, repay.Change{After: &after[j]})
		}
	}
	return out
}

func diffRows(accountID string, before, after []domain.Transaction) (removed, added []domain.Transaction) {
	oldByID, newByID := map[string]domain.Transaction{}, map[string]domain.Transaction{}
	for _, t := range before {
		if t.AccountID == accountID {
			oldByID[t.ID] = t
		}
	}
	for _, t := range after {
		if t.AccountID == accountID {
			newByID[t.ID] = t
		}
	}
	for _, t := range before {
		if t.AccountID != accountID {
			continue
		}
		if next, ok := newByID[t.ID]; !ok || next.Amount != t.Amount || !next.Date.Equal(t.Date) {
			removed = append(removed, t)
		}
	}
	for _, t := range after {
		if t.AccountID != accountID {
			continue
		}
		if prev, ok := oldByID[t.ID]; !ok || prev.Amount != t.Amount || !prev.Date.Equal(t.Date) {
			added = append(added, t)
		}
	}
	return removed, added
}

// changedBalance returns what the plan adds to the balance of an account by the end of a day, as a
// person sees it: the entries as they will be, without those that are there now.
func changedBalance(account domain.Account, before, after []domain.Transaction, counts func(domain.Transaction) bool) (money.Money, error) {
	sum := money.Zero(account.Currency)
	add := func(rows []domain.Transaction, sign int64) error {
		for _, t := range rows {
			if t.AccountID != account.ID || !counts(t) {
				continue
			}
			amount, err := t.Amount.Mul(sign * account.InflowSign())
			if err != nil {
				return err
			}
			amount.Currency = account.Currency // copies have the same currency
			if sum, err = sum.Add(amount); err != nil {
				return err
			}
		}
		return nil
	}
	if err := add(after, 1); err != nil {
		return sum, err
	}
	err := add(before, -1)
	return sum, err
}

func (p *plan) effect(account domain.Account, rows []domain.Transaction) (Effect, bool, error) {
	afterRows, beforeDiff, afterDiff, err := p.afterRows(account, rows)
	if err != nil {
		return Effect{}, false, err
	}
	out := Effect{AccountID: account.ID, Account: account.Name, SetByHand: p.setByHand(account, rows), Reopens: p.reopensWith(account, rows, afterRows)}
	change, err := changedBalance(account, beforeDiff, afterDiff, func(t domain.Transaction) bool { return !p.later(t) })
	if err != nil {
		return out, false, err
	}
	planned := change.IsZero()
	if planned {
		if change, err = changedBalance(account, beforeDiff, afterDiff, func(domain.Transaction) bool { return true }); err != nil {
			return out, false, err
		}
		if change.IsZero() {
			return out, false, nil
		}
		out.From = p.firstDay(account, beforeDiff, afterDiff)
	}
	out.Higher = change.IsPositive()
	if out.Change, err = change.AbsChecked(); err != nil {
		return out, false, err
	}
	stored, err := ledger.BalanceThrough(account, rows, p.b.today)
	if err != nil || stored.Currency != account.Currency {
		return Effect{AccountID: out.AccountID, Account: out.Account, Case: Unworkable, Change: out.Change, Higher: out.Higher}, true, nil
	}
	before, err := p.b.held(account.ID, stored)
	if err != nil {
		return out, false, err
	}
	after := before
	if !planned {
		if after, err = before.Add(change); err != nil {
			return out, false, err
		}
	}
	out.Case = effectCase(before, after, planned)
	if out.Case == Owes {
		if before, err = before.NegChecked(); err != nil {
			return out, false, err
		}
		if after, err = after.NegChecked(); err != nil {
			return out, false, err
		}
	}
	out.Before, out.After = before, after
	return out, true, nil
}

func effectCase(before, after money.Money, planned bool) EffectCase {
	switch {
	case planned:
		return Planned
	case !before.IsNegative() && !after.IsNegative():
		return Holds
	case before.IsNegative() && !after.IsPositive():
		return Owes
	}
	return Turns
}

// firstDay returns the first day after today on which the plan changes the balance of an account.
func (p *plan) firstDay(account domain.Account, before, after []domain.Transaction) time.Time {
	var days []time.Time
	for _, t := range slices.Concat(before, after) {
		if t.AccountID == account.ID && p.later(t) {
			days = append(days, dateutil.CalendarDayUTC(t.Date))
		}
	}
	slices.SortFunc(days, time.Time.Compare)
	for _, day := range days {
		change, err := changedBalance(account, before, after, func(t domain.Transaction) bool { return !dateutil.CalendarDayUTC(t.Date).After(day) })
		if err == nil && !change.IsZero() {
			return day
		}
	}
	return time.Time{}
}

// reopens returns the day of the newest statement whose match is not true any more after the plan. The
// accounts area opens it by the same rule when the change is written.
func (p *plan) reopensWith(account domain.Account, before, after []domain.Transaction) time.Time {
	opened, _ := p.matchesWith(account, before, after)
	return opened
}

// matches returns the day of the newest statement whose match the plan opens, and of the newest one that
// the entry that stays is still part of. A day is zero when there is none.
func (p *plan) matches(account domain.Account, before []domain.Transaction) (opened, stays time.Time) {
	after, _, _, err := p.afterRows(account, before)
	if err != nil {
		after = slices.DeleteFunc(slices.Clone(before), func(t domain.Transaction) bool {
			return slices.ContainsFunc(p.before, func(old domain.Transaction) bool { return old.ID == t.ID })
		})
		after = append(after, p.after...)
	}
	return p.matchesWith(account, before, after)
}

func (p *plan) matchesWith(account domain.Account, before, after []domain.Transaction) (opened, stays time.Time) {
	if len(account.Reconciliations) == 0 {
		return opened, stays
	}
	for _, match := range account.Reconciliations {
		day := match.Through()
		switch {
		case reconcile.Holds(account, before, match) && !reconcile.Holds(account, after, match):
			if day.After(opened) {
				opened = day
			}
		case day.After(stays) && slices.ContainsFunc(p.after, func(t domain.Transaction) bool {
			return t.AccountID == account.ID && reconcile.Covers(match, t)
		}):
			stays = day
		}
	}
	return opened, stays
}

// setByHand returns the day somebody last typed in the balance of an account, when that was on or after
// the day of an entry that goes away: the balance was right then, with the entry in it.
func (p *plan) setByHand(account domain.Account, rows []domain.Transaction) time.Time {
	var day time.Time
	matched := slices.ContainsFunc(account.Reconciliations, func(m domain.Reconciliation) bool { return m.At.Equal(account.BalanceAsOf) })
	if !account.BalanceAsOf.IsZero() && !matched {
		day = dateutil.RecordedDay(account.BalanceAsOf, p.b.now)
	}
	for _, t := range rows {
		if at := dateutil.RecordedDay(t.BalanceCheckpointAt, p.b.now); t.IsBalanceCheckpoint() && at.After(day) {
			day = at
		}
	}
	if slices.ContainsFunc(p.before, func(t domain.Transaction) bool {
		return t.AccountID == account.ID && p.gone(t.ID) && !dateutil.CalendarDayUTC(t.Date).After(day)
	}) {
		return day
	}
	return time.Time{}
}

// funds returns the goals that get money back. The goals area does the same when the change is written.
func (p *plan) funds() ([]Fund, error) {
	all, err := kernel.List(p.b.r, kernel.Goals)
	if err != nil {
		return nil, err
	}
	var changes []goals.TransactionChange
	for i, t := range p.before {
		change := goals.TransactionChange{Before: &p.before[i]}
		if at := slices.IndexFunc(p.after, func(a domain.Transaction) bool { return a.ID == t.ID }); at >= 0 {
			change.After = &p.after[at]
		}
		changes = append(changes, change)
	}
	exists := func(id string) bool { _, ok := p.b.accounts[id]; return ok }
	result, err := goals.ApplySpendingAsOf(all, changes, exists, p.b.rates, p.b.today)
	if err != nil {
		return nil, err
	}
	var out []Fund
	for _, goal := range all {
		at := slices.IndexFunc(result.Goals, func(g domain.Goal) bool { return g.ID == goal.ID })
		if at < 0 {
			continue
		}
		back, err := p.taken(goal, 1)
		if err != nil {
			return nil, err
		}
		still, err := p.taken(result.Goals[at], -1)
		if err != nil {
			return nil, err
		}
		if back, err = back.Add(still); err != nil {
			return nil, err
		}
		if back.IsPositive() {
			out = append(out, Fund{GoalID: goal.ID, Name: goal.Name, Back: back})
		}
	}
	return out, nil
}

// taken returns what the ticked entries took from a goal, in its currency, times sign. What was taken in
// a currency without a rate is left out.
func (p *plan) taken(goal domain.Goal, sign int64) (money.Money, error) {
	sum := money.Zero(goal.TargetAmount.Currency)
	for _, entry := range goal.Spent {
		if !slices.ContainsFunc(p.before, func(t domain.Transaction) bool { return t.ID == entry.TransactionID }) ||
			!p.b.rates.Has(entry.Amount.Currency) && entry.Amount.Currency != sum.Currency {
			continue
		}
		amount, err := p.b.rates.Convert(entry.Amount, sum.Currency)
		if err != nil {
			return sum, err
		}
		if amount, err = amount.Mul(sign); err != nil {
			return sum, err
		}
		if sum, err = sum.Add(amount); err != nil {
			return sum, err
		}
	}
	return sum, nil
}
