// SPDX-License-Identifier: MIT

package dues

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/sweep"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// CourseDays is how far ahead the balance of one account is worked out, on its page and for its spare money.
const CourseDays = 90

// Leaving is what still goes out of an account up to a day, in its currency and not below zero.
type Leaving struct {
	// Dues is what the household's one list of dues takes, with what is overdue and what the app moves by itself. Decided is what the transfers
	// take that were decided on Allocate, less the bills in Dues that they pay. One that is entered for a day of
	// this month is in Dues, and not in Decided too.
	Dues, Decided money.Money
	// Missing are the currencies of dues without an exchange rate, sorted. Nobody can say then what is left.
	Missing []string
}

// Total is Dues and Decided together.
func (l Leaving) Total() (money.Money, error) { return l.Dues.Add(l.Decided) }

// LeavingThisMonth adds up what leaves each account from now until the last day of this month. waits are the
// decisions on Allocate that are open. A transfer that pays a debt pays the bill for it too, so that is
// counted once. Income that is still to come does not count.
func (b Book) LeavingThisMonth(waits []domain.Earmark) (map[string]Leaving, error) {
	out, _, err := b.leaving(waits)
	return out, err
}

// leaving is LeavingThisMonth, with what of it bills take to debts.
func (b Book) leaving(waits []domain.Earmark) (map[string]Leaving, map[way]money.Money, error) {
	end := dateutil.MonthStart(b.Today).AddDate(0, 1, -1)
	all, err := b.coming(end)
	if err != nil {
		return nil, nil, err
	}
	out, forDebt := make(map[string]Leaving, len(b.Accounts)), map[way]money.Money{}
	for _, a := range b.Accounts {
		out[a.ID] = Leaving{Dues: money.Zero(a.Currency), Decided: money.Zero(a.Currency)}
	}
	for _, due := range all {
		account, ok := b.accounts[due.AccountID]
		if !ok || !due.Amount.IsNegative() {
			continue
		}
		so := out[account.ID]
		amount, err := due.Amount.NegChecked()
		if err != nil {
			return nil, nil, err
		}
		amount, err = b.Rates.Convert(amount, account.Currency)
		if currency.NoRate(err) {
			so.Missing = append(so.Missing, due.Amount.Currency)
			out[account.ID] = so
			continue
		}
		if err == nil {
			so.Dues, err = so.Dues.Add(amount)
		}
		if err != nil {
			return nil, nil, err
		}
		out[account.ID] = so
		if due.DebtID == "" {
			continue
		}
		to := way{account.ID, due.DebtID}
		if so, ok := forDebt[to]; ok {
			if amount, err = so.Add(amount); err != nil {
				return nil, nil, err
			}
		}
		forDebt[to] = amount
	}
	decided, err := b.decided(waits, end, forDebt)
	if err != nil {
		return nil, nil, err
	}
	for id, so := range out {
		if amount, ok := decided[id]; ok {
			so.Decided = amount
		}
		so.Missing = distinct(so.Missing)
		out[id] = so
	}
	return out, forDebt, nil
}

// way is a pair of accounts between which money goes.
type way [2]string

// decided adds up what the decisions on Allocate still take out of each account after a day. A transfer that is
// entered for a day until then, or that the app makes by itself, carries one out, as it will on its day, and is counted
// where it is entered. forDebt is
// what bills take to debts anyway, which a decision for the same debt pays too.
func (b Book) decided(waits []domain.Earmark, until time.Time, forDebt map[way]money.Money) (map[string]money.Money, error) {
	booked := b.Transactions
	if len(waits) > 0 {
		moves, err := b.automatically(until)
		if err != nil {
			return nil, err
		}
		booked = slices.Clip(booked)
		for _, m := range moves {
			booked = append(booked, m.rows...)
		}
	}
	open, err := waiting.Open(waits, b.Accounts, booked, b.Rates, until)
	if err != nil {
		return nil, err
	}
	return waiting.Leaving(open, func(fromID, toID string) money.Money { return forDebt[way{fromID, toID}] })
}

func distinct(codes []string) []string {
	slices.Sort(codes)
	return slices.Compact(codes)
}

// Held is what an account holds today and what of it has to stay there, in the smallest units of its currency.
type Held struct {
	Balance int64
	// Reserved is set aside for goals. Coming is for what is still to come: what leaves the account this month,
	// as Goals counts it, or more when the account is expected to go lower than that within CourseDays.
	Reserved, Coming int64
}

// Spare is what can leave the account while it keeps an amount. It is the one answer to that, for the rules of
// Accounts, the monthly transfer and the workflows. It is never negative.
func (h Held) Spare(keep int64) (int64, error) {
	return sweep.Excess(h.Balance, keep, h.Reserved, h.Coming)
}

// Why nobody can say what an account has to spare. It can also be a NoRateError.
var (
	ErrBalance  = errors.New("the balance of the account cannot be worked out")
	ErrReserved = errors.New("what is set aside in the account cannot be worked out")
)

// NoRateError is about something that the account still has to pay in currencies without an exchange rate.
type NoRateError struct{ Missing []string }

func (e *NoRateError) Error() string {
	return "no exchange rate for a coming payment in " + strings.Join(e.Missing, ", ")
}

// HeldIn works out what an account holds and what of it has to stay there for goals and for what is still to
// come. waits are the decisions on Allocate that are open.
func (b Book) HeldIn(account domain.Account, goals []domain.Goal, waits []domain.Earmark) (Held, error) {
	balances, _ := b.today() // those that could not be worked out are missing
	balance, ok := balances[account.ID]
	if !ok {
		return Held{}, ErrBalance
	}
	reserved, err := sweep.Reserved(account, goals, waits, b.Rates)
	if err != nil {
		return Held{}, fmt.Errorf("%w: %w", ErrReserved, err)
	}
	ahead, _, err := b.AccountForecast(account.ID, b.Today.AddDate(0, 0, CourseDays))
	if errors.Is(err, money.ErrOverflow) {
		return Held{}, ErrBalance
	}
	if err != nil {
		return Held{}, err
	}
	month, forDebt, err := b.leaving(waits)
	if err != nil {
		return Held{}, err
	}
	later, err := b.decided(waits, b.Today.AddDate(0, 0, CourseDays), forDebt)
	if err != nil {
		return Held{}, err
	}
	leaves := month[account.ID]
	if missing := distinct(slices.Concat(leaves.Missing, ahead.Out.Missing)); len(missing) > 0 {
		return Held{}, &NoRateError{Missing: missing}
	}
	total, err := leaves.Total()
	if err != nil {
		return Held{}, err
	}
	coming, err := sweep.Coming(balance.Amount, total.Amount, later[account.ID].Amount, ahead.Low.Amount.Amount)
	return Held{Balance: balance.Amount, Reserved: reserved.Amount, Coming: coming}, err
}
