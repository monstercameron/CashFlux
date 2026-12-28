// SPDX-License-Identifier: MIT

package dashboard

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// cashLine plays the bills that Spendable takes off against the cash there is, day by day. It is
// nil when nothing can be said about the cash in view.
func (f *facts) cashLine(spendable Spendable) (*CashLine, error) {
	if spendable.State == Unknown {
		return nil, nil
	}
	spend, err := f.toSpend()
	if err != nil {
		return nil, err
	}
	startAmount, err := spendable.Cash.Amount.Sub(spendable.Overdrawn.Amount)
	if err != nil {
		return nil, err
	}
	missing := union(spendable.Cash.Missing, spendable.Overdrawn.Missing)
	start := kernel.Total{Amount: startAmount, Missing: missing}
	out := &CashLine{Start: start, Keep: money.Zero(f.rates.Base), Missing: missing}
	if !f.limited {
		if out.Keep, err = dues.Keep(f.r, f.rates); err != nil {
			return nil, err
		}
	}
	if out.Past, err = f.cashBefore(); err != nil {
		return nil, err
	}
	moves := spend.Owed.All()
	balance := start.Amount
	for day := f.today; !day.After(spendable.Until); day = day.AddDate(0, 0, 1) {
		for len(moves) > 0 && !moves[0].DueDate.After(day) {
			if balance, err = out.pay(f, balance, moves[0]); err != nil {
				return nil, err
			}
			moves = moves[1:]
		}
		out.Days = append(out.Days, CashDay{Day: day, Amount: balance})
		if len(out.Days) == 1 || balance.Amount < out.Low.Amount.Amount {
			out.Low = out.Days[len(out.Days)-1]
		}
	}
	out.Tight = dues.TightnessOf(out.Start.Amount.Amount, out.Low.Amount.Amount, out.Keep.Amount)
	out.LowerBefore = firstBelow(out.Past, out.Low.Amount.Amount) >= 0
	out.OnlyLate = onlyLate(out.Moves)
	out.say()
	return out, nil
}

// say picks what somebody has to know first: the day from which on money is missing, or what is left at the end.
func (c *CashLine) say() {
	switch {
	case c.Tight == dues.RunsOut:
		c.Says, c.About = CashRunsOut, c.Days[firstBelow(c.Days, 0)]
	case c.Tight == dues.BelowKeep:
		c.Says, c.About = CashBelowKeep, c.Days[firstBelow(c.Days, c.Keep.Amount)]
	case len(c.Moves) == 0:
		c.Says, c.About = CashNothingDue, c.Days[len(c.Days)-1]
	default:
		c.Says, c.About = CashLasts, c.Days[len(c.Days)-1]
	}
}

// firstBelow returns where the first day is that ends with less than an amount, or -1.
func firstBelow(days []CashDay, least int64) int {
	return slices.IndexFunc(days, func(day CashDay) bool { return day.Amount.Amount < least })
}

// onlyLate returns the late payment when there is exactly one. Somebody can go straight to paying it.
func onlyLate(moves []CashMove) *CashMove {
	late := func(m CashMove) bool { return m.Late }
	first := slices.IndexFunc(moves, late)
	if first < 0 || slices.ContainsFunc(moves[first+1:], late) {
		return nil
	}
	return &moves[first]
}

// cashAccounts returns every counting cash account in view, including overdrawn ones,
// matching the accounts summed into CashLine.Start (spendable cash minus overdrawn cash).
func (f *facts) cashAccounts() []domain.Account {
	var out []domain.Account
	for _, account := range f.accounts {
		if accountkind.Counts(account) && accountkind.Of(account, f.today) == accountkind.Cash {
			out = append(out, account)
		}
	}
	return out
}

// inView says which accounts a forecast is about: nil, for all of the household's, unless the page is about
// some of them.
func (f *facts) inView() func(id string) bool {
	if !f.limited {
		return nil
	}
	allowed := make(map[string]bool, len(f.accounts))
	for _, a := range f.accounts {
		allowed[a.ID] = true
	}
	return func(id string) bool { return allowed[id] }
}

// cashBefore is what the counting cash accounts in view (including overdrawn ones) held on the
// days of this month before today, so the line never jumps when an account crosses zero.
func (f *facts) cashBefore() ([]CashDay, error) {
	accounts := f.cashAccounts()
	if len(accounts) == 0 {
		return nil, nil
	}
	from := balancesheet.Opens(ledger.Begins(accounts, f.all, f.now), f.today, 1)
	days := balancesheet.Moments(from, f.today, 0)
	if len(days) == 0 {
		return nil, nil
	}
	want := make(map[string]int, len(accounts))
	for i, a := range accounts {
		want[a.ID] = i
	}
	running := make([]money.Money, len(accounts))
	conventions := make([]reconcile.Convention, len(accounts))
	pos := make([]int, len(accounts))
	var err error
	for i, account := range accounts {
		conventions[i] = reconcile.ConventionFor(account)
		if running[i], err = ledger.BalanceThrough(account, nil, days[0]); err != nil {
			return nil, err
		}
	}
	// Only what is dated within the line has to be put in order. What came before it is in the balance
	// that it starts with, and what comes after it is not on it.
	type dayDelta struct {
		day    time.Time
		amount money.Money
	}
	byAcct := make([][]dayDelta, len(accounts))
	first, last := days[0], days[len(days)-1]
	for i := range f.all {
		t := &f.all[i]
		idx, ok := want[t.AccountID]
		if !ok {
			continue
		}
		switch day := dateutil.CalendarDayUTC(t.Date); {
		case day.After(last):
		case day.After(first):
			byAcct[idx] = append(byAcct[idx], dayDelta{day: day, amount: t.Amount})
		default:
			if running[idx], err = running[idx].Add(t.Amount); err != nil {
				return nil, err
			}
		}
	}
	for i := range byAcct {
		slices.SortStableFunc(byAcct[i], func(a, b dayDelta) int { return a.day.Compare(b.day) })
	}
	stated := make([]money.Money, len(accounts))
	out := make([]CashDay, 0, len(days))
	for _, day := range days {
		cutoff := dateutil.CalendarDayUTC(day)
		for i := range accounts {
			rows := byAcct[i]
			for pos[i] < len(rows) && !rows[pos[i]].day.After(cutoff) {
				if running[i], err = running[i].Add(rows[pos[i]].amount); err != nil {
					return nil, err
				}
				pos[i]++
			}
			stated[i] = money.New(reconcile.Stated(running[i].Amount, conventions[i]), running[i].Currency)
		}
		held, err := f.sum(stated)
		if err != nil {
			return nil, err
		}
		out = append(out, CashDay{Day: day, Amount: held.Amount})
	}
	return out, nil
}

// pay lists a payment and takes it off. One without an exchange rate is listed and not taken off.
func (c *CashLine) pay(f *facts, balance money.Money, bill bills.Bill) (money.Money, error) {
	amount, err := bill.Amount.NegChecked()
	if err != nil {
		return balance, err
	}
	move := CashMove{RecordID: bill.AccountID, Name: bill.Name, Day: bill.DueDate, Due: bill.DueDate, Amount: amount, Late: bill.DaysUntil < 0 && !bill.Waiting,
		ToDebt: bills.OfDebt(bill.AccountID)}
	if bill.DaysUntil < 0 {
		move.Day = f.today
	}
	c.Moves = append(c.Moves, move)
	value, err := f.sum([]money.Money{bill.Amount})
	if err != nil {
		return balance, err
	}
	c.Missing = union(c.Missing, value.Missing)
	return balance.Sub(value.Amount)
}
