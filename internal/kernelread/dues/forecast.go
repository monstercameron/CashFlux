// SPDX-License-Identifier: MIT

package dues

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/recurringview"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// Forecast plays everything that is known to come up to a day against the household's cash and
// savings, in the household's currency.
func (b Book) Forecast(to time.Time) (Forecast, error) {
	return b.ForecastFor(to, nil)
}

// ForecastFor plays everything that is known to come up to a day against the cash and savings in
// view (all of the household's when inView is nil), in the household's currency.
func (b Book) ForecastFor(to time.Time, inView func(id string) bool) (Forecast, error) {
	out := Forecast{To: to}
	inCash := b.inCash(inView)
	var err error
	if out.Start, out.Overdrawn, err = b.startFor(inCash); err != nil {
		return out, err
	}
	out.Known = b.known(inCash, out.Start, out.Overdrawn)
	all, err := b.Ahead(to)
	if err != nil {
		return out, err
	}
	if all, err = b.acrossCash(all, inCash); err != nil {
		return out, err
	}
	for _, d := range all {
		if of := d.Whose(); inView != nil && of != "" && !inView(of) {
			continue
		}
		if d.OutsideCash {
			out.OutsideCash = append(out.OutsideCash, d)
		} else {
			out.Events = append(out.Events, d)
		}
	}
	for _, d := range out.Events {
		if d.State == Open && d.Amount.IsPositive() {
			out.NextIncome = d.Day
			break
		}
	}
	if err := out.play(b.Today, b.Rates.Base); err != nil {
		return out, err
	}
	keep := b.Keep.Amount
	if inView != nil {
		keep = 0
	}
	out.Tight = TightnessOf(out.Start.Amount.Amount-out.Overdrawn.Amount.Amount, out.Low.Amount.Amount, keep)
	return out, nil
}

// inCash picks the accounts in view (all of the household's when inView is nil) that are part of the cash.
func (b Book) inCash(inView func(id string) bool) func(id string) bool {
	return func(id string) bool { return b.cash[id] && (inView == nil || inView(id)) }
}

// CashKnown reports whether anything can be said about the cash in view (all of the household's when
// inView is nil). It cannot without an account that holds cash, nor when none of those that do has an
// exchange rate and there is money in one: what is due would then be counted against nothing.
func (b Book) CashKnown(inView func(id string) bool) (bool, error) {
	have, overdrawn, err := b.startFor(b.inCash(inView))
	return err == nil && b.known(b.inCash(inView), have, overdrawn), err
}

func (b Book) known(inCash func(id string) bool, have, overdrawn kernel.Total) bool {
	return slices.ContainsFunc(b.Accounts, func(a domain.Account) bool {
		return inCash(a.ID) && (b.Rates.Has(a.Currency) || have.Complete() && overdrawn.Complete())
	})
}

// Moving plays a forecast again with one of its Events on another day. Nothing else changes.
func (b Book) Moving(f Forecast, at int, day time.Time) (Forecast, error) {
	f.Events = slices.Clone(f.Events)
	f.Events[at].Day = day
	byDay(f.Events)
	f.Days = nil
	if err := f.play(b.Today, b.Rates.Base); err != nil {
		return f, err
	}
	f.Tight = TightnessOf(f.Start.Amount.Amount-f.Overdrawn.Amount.Amount, f.Low.Amount.Amount, b.Keep.Amount)
	return f, nil
}

// AccountForecast plays what is known to move one account up to a day against its balance, in the currency of
// the account and with money owed below zero. The transfers that the app makes by itself are in it, see coming.
// Dues that name no account are in no such forecast, and neither is what arrives on a debt when an item pays it. It is
// false when nothing is known to move
// the account, or when its balance cannot be worked out.
func (b Book) AccountForecast(id string, to time.Time) (Forecast, bool, error) {
	account, ok := b.accounts[id]
	if !ok {
		return Forecast{}, false, nil
	}
	balances, _ := b.today() // those that could not be worked out are missing
	balance, ok := balances[id]
	if !ok {
		return Forecast{}, false, nil
	}
	stated := func(stored int64) money.Money {
		return money.New(reconcile.Stated(stored, reconcile.ConventionFor(account)), account.Currency)
	}
	out := Forecast{To: to, Start: kernel.Total{Amount: stated(balance.Amount)}, Overdrawn: kernel.Total{Amount: money.Zero(account.Currency)}}
	var err error
	if out.Start.Amount.IsNegative() {
		if out.Overdrawn.Amount, err = out.Start.Amount.NegChecked(); err != nil {
			return out, false, err
		}
		out.Start.Amount = money.Zero(account.Currency)
	}
	all, err := b.coming(to)
	if err != nil {
		return out, false, err
	}
	n := 0
	for _, d := range all {
		if d.AccountID == id {
			n++
		}
	}
	if n > 0 {
		out.Events = make([]Due, 0, n)
	}
	for _, d := range all {
		if d.AccountID != id {
			continue
		}
		if d.State == Entered {
			amount := stated(d.Amount.Amount)
			d.Value = &amount
		} else if d.Value, err = b.in(d.Amount, account.Currency); err != nil {
			return out, false, err
		}
		out.Events = append(out.Events, d)
	}
	if err := out.play(b.Today, account.Currency); err != nil {
		return out, false, err
	}
	out.Tight = TightnessOf(out.Start.Amount.Amount-out.Overdrawn.Amount.Amount, out.Low.Amount.Amount, 0)
	return out, len(out.Events) > 0, nil
}

// RunsShort says when an account that holds cash is expected to go below zero for the first time up to a day, also one
// that is locked or left out of net worth: its bills have to be paid all the same. One that is overdrawn today is not
// reported, because that is no expectation, and neither is one whose balance grows beyond counting.
func (b Book) RunsShort(id string, to time.Time) (Short, bool, error) {
	if !transfer.CanSend(b.accounts[id]) {
		return Short{}, false, nil
	}
	forecast, known, err := b.AccountForecast(id, to)
	if errors.Is(err, money.ErrOverflow) {
		return Short{}, false, nil
	}
	if err != nil || !known || !forecast.Overdrawn.Amount.IsZero() {
		return Short{}, false, err
	}
	for _, day := range forecast.Days {
		if day.Amount.IsNegative() {
			amount, err := day.Amount.NegChecked()
			return Short{AccountID: id, Account: b.accounts[id].Name, Day: day.Day, Amount: amount, Cause: forecast.Largest(day.Day)}, true, err
		}
	}
	return Short{}, false, nil
}

// CashAccounts returns the accounts whose balances make up the household's cash.
func (b Book) CashAccounts() []domain.Account {
	return slices.DeleteFunc(slices.Clone(b.Accounts), func(a domain.Account) bool { return !b.cash[a.ID] })
}

// startFor adds up the cash and savings in view today, and by how much accounts are overdrawn. Pages
// show the first as it is everywhere, but a forecast that forgot the second would be too hopeful.
func (b Book) startFor(inCash func(id string) bool) (have, overdrawn kernel.Total, err error) {
	balances, err := b.today()
	if err != nil {
		return have, overdrawn, err
	}
	above, err := kernel.NewSummer(b.r)
	if err != nil {
		return have, overdrawn, err
	}
	below, err := kernel.NewSummer(b.r)
	if err != nil {
		return have, overdrawn, err
	}
	for _, account := range b.Accounts {
		if !inCash(account.ID) {
			continue
		}
		balance := balances[account.ID]
		balance.Amount = reconcile.Stated(balance.Amount, reconcile.ConventionFor(account))
		if accountkind.Spendable(account, balance.Amount, b.Today) {
			err = above.Add(balance)
		} else if balance, err = balance.NegChecked(); err == nil {
			err = below.Add(balance)
		}
		if err != nil {
			return have, overdrawn, err
		}
	}
	return above.Total(), below.Total(), nil
}

// Sums adds up what comes in and what goes out in the household's currency, both above zero.
func (b Book) Sums(list []Due) (in, out kernel.Total, err error) { return sums(list, b.Rates.Base) }

func sums(list []Due, code string) (in, out kernel.Total, err error) {
	incoming, outgoing := kernel.Total{Amount: money.Zero(code)}, kernel.Total{Amount: money.Zero(code)}
	for _, d := range list {
		to := &incoming
		if d.Amount.IsNegative() {
			to = &outgoing
		}
		if d.Value == nil {
			to.Missing = append(to.Missing, d.Amount.Currency)
			continue
		}
		size, err := d.Value.AbsChecked()
		if err != nil {
			return in, out, err
		}
		if to.Amount, err = to.Amount.Add(size); err != nil {
			return in, out, err
		}
	}
	for _, t := range []*kernel.Total{&incoming, &outgoing} {
		slices.SortFunc(t.Missing, cmp.Compare)
		t.Missing = slices.Compact(t.Missing)
	}
	return incoming, outgoing, nil
}

// play works out the balance of every day and what the events add up to.
func (f *Forecast) play(today time.Time, code string) error {
	var err error
	if f.In, f.Out, err = sums(f.Events, code); err != nil {
		return err
	}
	start, err := f.Start.Amount.Sub(f.Overdrawn.Amount)
	if err != nil {
		return err
	}
	var moves [][]money.Money
	next := 0
	for day := today; !day.After(f.To); day = day.AddDate(0, 0, 1) {
		var all []money.Money
		for ; next < len(f.Events) && !f.Events[next].Day.After(day); next++ {
			if value := f.Events[next].Value; value != nil {
				all = append(all, *value)
			}
		}
		moves = append(moves, all)
	}
	balances, low, err := recurringview.Balances(start, moves)
	if err != nil {
		return err
	}
	for i, balance := range balances {
		f.Days = append(f.Days, Balance{Day: today.AddDate(0, 0, i), Amount: balance})
	}
	f.Low, f.End = f.Days[low], balances[len(balances)-1]
	return nil
}

// TightnessOf judges the lowest balance against what there was at the start and what is to be kept.
func TightnessOf(start, low, keep int64) Tightness {
	switch {
	case low < 0:
		return RunsOut
	case low < keep:
		return BelowKeep
	case start > 0 && start-low >= start/4+min(start%4, 1):
		return Tight
	default:
		return Calm
	}
}

// A forecast runs up to the next income, but at least shortest days, so that every bill that comes
// monthly is in it, and at most Longest. Without income it runs withoutIncome days.
const (
	shortest      = 31
	Longest       = 45
	withoutIncome = 30
)

// CycleEnd returns the last day of the stretch that Bills and Home look at.
func (b Book) CycleEnd() (time.Time, error) {
	ahead, err := b.Incomes(b.Today.AddDate(0, 0, Longest))
	if err != nil {
		return time.Time{}, err
	}
	if len(ahead) == 0 {
		return b.Today.AddDate(0, 0, withoutIncome), nil
	}
	if first := b.Today.AddDate(0, 0, shortest); ahead[0].Day.Before(first) {
		return first, nil
	}
	return ahead[0].Day, nil
}
