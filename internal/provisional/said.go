// SPDX-License-Identifier: MIT

package provisional

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// IDPrefix starts the id of a correction that nobody asked for: the balance of its day was right without one until
// other entries came. The account and the day follow, so that two devices make the same one.
const IDPrefix = "said-balance-"

// Said returns what the books say that an account held at the end of a day, as if somebody had said it. onTheDay says
// that they said it on the day itself.
func Said(account domain.Account, rows []domain.Transaction, day time.Time, onTheDay bool) (domain.SaidBalance, error) {
	day = dateutil.CalendarDayUTC(day)
	booked, err := ledger.BalanceThrough(account, rows, day)
	if err != nil {
		return domain.SaidBalance{}, err
	}
	out := domain.SaidBalance{Day: day, Minor: reconcile.Stated(booked.Amount, reconcile.ConventionFor(account))}
	if onTheDay {
		typed := typedOn(account, rows, day)
		entered, err := total(typed)
		if err != nil {
			return domain.SaidBalance{}, err
		}
		out.Entered = &entered
		for _, row := range typed {
			out.KnownTxnIDs = append(out.KnownTxnIDs, row.ID)
		}
		slices.Sort(out.KnownTxnIDs)
	}
	return out, nil
}

// OfCorrection returns what the correction of an earlier version says about its day. Nobody knows which entries of the day
// were there by then.
func OfCorrection(account domain.Account, rows []domain.Transaction, day time.Time) (domain.SaidBalance, error) {
	said, err := Said(account, rows, day, true)
	said.KnownTxnIDs = nil
	return said, err
}

// Days returns everything that was said about the balance of an account, oldest first. An earlier version of the app
// kept only the correction. Its day then had the balance that rows give, on the day itself: that is when most say it.
func Days(account domain.Account, rows []domain.Transaction) ([]domain.SaidBalance, error) {
	out := inOrder(account.SaidBalances)
	for _, row := range Of(account, rows) {
		if _, named := On(out, row.Date); named {
			continue
		}
		said, err := OfCorrection(account, rows, row.Date)
		if err != nil {
			return nil, err
		}
		said.Text = row.Desc
		out = append(out, said)
	}
	slices.SortStableFunc(out, func(a, b domain.SaidBalance) int { return a.Day.Compare(b.Day) })
	return out, nil
}

// inOrder returns a list that somebody changed by hand, or that was damaged, as the app writes it: oldest first, each
// day once with what On finds for it, and without days that no calendar of a household has and balances that no account
// can have. The corrections are worked out one after the other, so in another order they would give wrong balances, and
// with a day that is there twice or a balance beyond every sum none, so that no entry could be saved any more.
func inOrder(said []domain.SaidBalance) []domain.SaidBalance {
	out := only(said, func(s domain.SaidBalance) bool {
		return !s.Day.IsZero() && !dateutil.Mistyped(s.Day) && money.Keepable(s.Minor)
	})
	for i, s := range out {
		if s.Entered != nil && !money.Keepable(*s.Entered) {
			out[i].Entered, out[i].KnownTxnIDs = nil, nil
		}
		if len(s.Text) > domain.LongestText {
			out[i].Text = "" // the correction would be an entry that nothing saves
		}
	}
	slices.SortStableFunc(out, func(a, b domain.SaidBalance) int {
		return dateutil.CalendarDayUTC(a.Day).Compare(dateutil.CalendarDayUTC(b.Day))
	})
	return slices.CompactFunc(out, func(a, b domain.SaidBalance) bool { return sameDay(a.Day, b.Day) })
}

// On returns what was said for a day.
func On(said []domain.SaidBalance, day time.Time) (domain.SaidBalance, bool) {
	i := slices.IndexFunc(said, func(s domain.SaidBalance) bool { return sameDay(s.Day, day) })
	if i < 0 {
		return domain.SaidBalance{}, false
	}
	return said[i], true
}

// With returns the list with something said for a day in place of what was said for it before.
func With(said []domain.SaidBalance, now domain.SaidBalance) []domain.SaidBalance {
	out := append(Without(said, now.Day), now)
	slices.SortStableFunc(out, func(a, b domain.SaidBalance) int { return a.Day.Compare(b.Day) })
	return out
}

// Without returns the list without a day, and nil when no other is left.
func Without(said []domain.SaidBalance, day time.Time) []domain.SaidBalance {
	return only(said, func(s domain.SaidBalance) bool { return !sameDay(s.Day, day) })
}

// After returns what was said for later days than one, and nil when there is nothing. A statement that the account
// matches says the rest.
func After(said []domain.SaidBalance, day time.Time) []domain.SaidBalance {
	return only(said, func(s domain.SaidBalance) bool { return s.Day.After(dateutil.CalendarDayUTC(day)) })
}

func only(said []domain.SaidBalance, stays func(domain.SaidBalance) bool) []domain.SaidBalance {
	var out []domain.SaidBalance
	for _, s := range said {
		if stays(s) {
			out = append(out, s)
		}
	}
	return out
}

// Correction is what has to become of a correction. Before is nil when it is a new one, After when none is needed any more.
type Correction struct {
	Before, After *domain.Transaction
}

// Hold returns what has to change about the corrections of an account so that every day has the balance that was said
// for it. The correction of a day is the difference between that balance and what the entries up to the day and the
// earlier corrections give. So an entry that arrives later for an earlier day makes the correction
// that stood in for it smaller by the same amount, and a balance that is said for one day moves no other that was
// named. formal/lean/CashFlux/AccountPages.lean has the proof.
func Hold(account domain.Account, said []domain.SaidBalance, rows []domain.Transaction) ([]Correction, error) {
	var plain []domain.Transaction
	for _, row := range rows {
		if row.AccountID == account.ID && !row.IsBalanceCheckpoint() {
			plain = append(plain, row)
		}
	}
	slices.SortStableFunc(plain, func(a, b domain.Transaction) int {
		return dateutil.CalendarDayUTC(a.Date).Compare(dateutil.CalendarDayUTC(b.Date))
	})
	corrections := map[time.Time][]domain.Transaction{}
	for _, row := range Of(account, rows) {
		day := dateutil.CalendarDayUTC(row.Date)
		corrections[day] = append(corrections[day], row)
	}
	convention, booked := reconcile.ConventionFor(account), int64(0)
	through := account // as its opening balance it has what the entries up to the day before give
	var out []Correction
	for _, s := range inOrder(said) {
		day := dateutil.CalendarDayUTC(s.Day)
		since := plain
		if next := slices.IndexFunc(plain, func(row domain.Transaction) bool { return dateutil.CalendarDayUTC(row.Date).After(day) }); next >= 0 {
			since = plain[:next]
		}
		plain = plain[len(since):]
		recorded, err := ledger.Balance(through, since)
		if err != nil {
			return nil, fmt.Errorf("provisional: the balance of %s on %s: %w", account.ID, day.Format(time.DateOnly), err)
		}
		through.OpeningBalance = recorded
		amount, err := missing(account, recorded.Amount, since, s, convention, booked)
		if err == nil {
			booked, err = money.Add(booked, amount)
		}
		if err != nil {
			return nil, fmt.Errorf("provisional: hold the balance of %s on %s: %w", account.ID, day.Format(time.DateOnly), err)
		}
		there := corrections[day]
		// Two devices with an earlier version could leave several on one day. While they are right together they stay: an
		// Undo brings them back, and they have to be what they were.
		if len(there) > 1 && sumsTo(there, money.New(amount, account.Currency)) {
			continue
		}
		if change := settled(account, s, there, amount); change != (Correction{}) {
			out = append(out, change)
		}
		for i := range there[min(1, len(there)):] {
			out = append(out, Correction{Before: &there[i+1]})
		}
	}
	return out, nil
}

// sumsTo reports whether corrections come to an amount together.
func sumsTo(rows []domain.Transaction, want money.Money) bool {
	sum := money.Zero(want.Currency)
	for _, row := range rows {
		var err error
		if sum, err = sum.Add(row.Amount); err != nil {
			return false
		}
	}
	return sum == want
}

// missing is what the correction of a day has to be. recorded is what the entries up to the day give, since those that
// came after the last day before it, and booked what the earlier corrections come to.
func missing(account domain.Account, recorded int64, since []domain.Transaction, s domain.SaidBalance, convention reconcile.Convention, booked int64) (int64, error) {
	amount, err := reconcile.Correction(recorded, s.Minor, convention)
	if err == nil {
		amount, err = money.Sub(amount, booked)
	}
	if err != nil || s.Entered == nil {
		return amount, err
	}
	later, err := onTop(account, since, s)
	if err != nil {
		return 0, err
	}
	return money.SumMinor(amount, later)
}

// OnTop returns the entries typed for the day of s after somebody said that balance, and whether
// the list can be told apart by id. Older records that saved only a non-zero Entered sum without
// KnownTxnIDs cannot name which entries were already included, so they return ok=false.
func OnTop(account domain.Account, rows []domain.Transaction, s domain.SaidBalance) ([]domain.Transaction, bool) {
	if s.Entered == nil {
		return nil, true
	}
	if len(s.KnownTxnIDs) > 0 {
		return slices.DeleteFunc(typedOn(account, rows, s.Day), func(row domain.Transaction) bool {
			return slices.Contains(s.KnownTxnIDs, row.ID)
		}), true
	}
	if *s.Entered == 0 {
		return typedOn(account, rows, s.Day), true
	}
	return nil, false
}

// onTop is what was typed for the day of a balance after somebody said it. What they knew by then was in it, also when
// it has another amount or day since, or is gone.
func onTop(account domain.Account, rows []domain.Transaction, s domain.SaidBalance) (int64, error) {
	if len(s.KnownTxnIDs) > 0 {
		return total(slices.DeleteFunc(typedOn(account, rows, s.Day), func(row domain.Transaction) bool { return slices.Contains(s.KnownTxnIDs, row.ID) }))
	}
	entered, err := enteredOn(account, rows, s.Day)
	if err != nil {
		return 0, err
	}
	return money.Sub(entered, *s.Entered)
}

// settled says what becomes of the first correction of a day.
func settled(account domain.Account, s domain.SaidBalance, there []domain.Transaction, amount int64) Correction {
	switch {
	case len(there) == 0:
		day := dateutil.CalendarDayUTC(s.Day)
		entry, needed := New(IDPrefix+account.ID+"-"+day.Format(time.DateOnly), account.ID, s.Text, 0, amount, account.Currency, day, day)
		if !needed {
			return Correction{}
		}
		return Correction{After: &entry}
	case amount == 0:
		return Correction{Before: &there[0]}
	case there[0].Amount == money.New(amount, account.Currency):
		return Correction{}
	}
	now := there[0]
	now.Amount = money.New(amount, account.Currency)
	if now.Amount.IsPositive() != there[0].Amount.IsPositive() {
		now.CategoryID = "" // it was one for money that goes the other way
	}
	return Correction{Before: &there[0], After: &now}
}

// typedOn are the entries for a day that somebody typed or the app booked. What a file brought is the bank's, which knew
// it when it said the balance.
func typedOn(account domain.Account, rows []domain.Transaction, day time.Time) []domain.Transaction {
	var out []domain.Transaction
	for _, row := range rows {
		arrived := row.Source == domain.TxnSourceImported || row.Source == domain.TxnSourceScanned
		if row.AccountID == account.ID && !arrived && !row.IsBalanceCheckpoint() && sameDay(row.Date, day) && ledger.Countable(account, row.Amount) {
			out = append(out, row)
		}
	}
	return out
}

func enteredOn(account domain.Account, rows []domain.Transaction, day time.Time) (int64, error) {
	return total(typedOn(account, rows, day))
}

func total(rows []domain.Transaction) (int64, error) {
	amounts := make([]int64, len(rows))
	for i, row := range rows {
		amounts[i] = row.Amount.Amount
	}
	return money.SumMinor(amounts...)
}

func sameDay(a, b time.Time) bool {
	return dateutil.CalendarDayUTC(a).Equal(dateutil.CalendarDayUTC(b))
}

// Follow returns what becomes of the corrections of an account when its entries change from before to after. Whoever shows
// a change beforehand needs it: an entry for a day before one that somebody named does not move the balance of today.
func Follow(account domain.Account, before, after []domain.Transaction) ([]Correction, error) {
	var err error
	if account.SaidBalances, err = Days(account, before); err != nil || len(account.SaidBalances) == 0 {
		return nil, err
	}
	now := make(map[string]int, len(after)) // an account can have thousands of entries, too many to look for each one
	for i := range after {
		now[after[i].ID] = i
	}
	for i := range before {
		if at, there := now[before[i].ID]; there && before[i].AccountID == account.ID {
			account.SaidBalances = Moved(account, before[i], after[at])
		}
	}
	return Hold(account, account.SaidBalances, after)
}

// Moved returns what was said about an account when an entry of it gets another day. When that is the day of a balance and
// the entry was on an earlier one, the balance had it already.
func Moved(account domain.Account, was, is domain.Transaction) []domain.SaidBalance {
	if was.AccountID != account.ID || is.AccountID != account.ID || is.IsBalanceCheckpoint() || !was.Date.Before(is.Date) {
		return account.SaidBalances
	}
	said, there := On(account.SaidBalances, is.Date)
	if !there {
		return account.SaidBalances
	}
	return With(account.SaidBalances, said.Knowing(is.ID))
}

// Kept returns rows with corrections put in place.
func Kept(rows []domain.Transaction, changes []Correction) []domain.Transaction {
	if len(changes) == 0 {
		return rows
	}
	out := slices.Clone(rows)
	for _, c := range changes {
		if c.Before != nil {
			id := c.Before.ID
			out = slices.DeleteFunc(out, func(t domain.Transaction) bool { return t.ID == id })
		}
		if c.After != nil {
			out = append(out, *c.After)
		}
	}
	return out
}
