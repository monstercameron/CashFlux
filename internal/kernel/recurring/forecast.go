// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/recurringview"
)

// A forecast runs up to the next income, but at least shortest days, so that every bill that comes
// monthly is in it, and at most longest. Without income it runs withoutIncome days.
const (
	shortest      = 31
	longest       = 45
	withoutIncome = 30
)

// cycleEnd returns the last day of the forecast the page opens with.
func (b records) cycleEnd() (time.Time, error) {
	ahead, err := b.incomes(b.today.AddDate(0, 0, longest))
	if err != nil {
		return time.Time{}, err
	}
	if len(ahead) == 0 {
		return b.today.AddDate(0, 0, withoutIncome), nil
	}
	if first := b.today.AddDate(0, 0, shortest); ahead[0].Day.Before(first) {
		return first, nil
	}
	return ahead[0].Day, nil
}

// cash adds up the cash and savings there are today, and by how much accounts are overdrawn. Pages
// show the first as it is everywhere, but a forecast that forgot the second would be too hopeful.
func (b records) cash(r kernel.Reader) (cash, overdrawn kernel.Total, err error) {
	balances, err := ledger.BalancesThrough(b.accounts, b.transactions, b.today)
	if err != nil {
		return cash, overdrawn, err
	}
	have, err := kernel.NewSummer(r)
	if err != nil {
		return cash, overdrawn, err
	}
	owe, err := kernel.NewSummer(r)
	if err != nil {
		return cash, overdrawn, err
	}
	for _, account := range b.accounts {
		balance := balances[account.ID]
		if !accountkind.Counts(account) || accountkind.Of(account, b.today) != accountkind.Cash {
			continue
		}
		balance.Amount = reconcile.Stated(balance.Amount, reconcile.ConventionFor(account))
		if accountkind.Spendable(account, balance.Amount, b.today) {
			err = have.Add(balance)
		} else if balance, err = balance.NegChecked(); err == nil {
			err = owe.Add(balance)
		}
		if err != nil {
			return cash, overdrawn, err
		}
	}
	return have.Total(), owe.Total(), nil
}

// forecast plays everything that is known to be due up to a day against the cash there is.
func (b records) forecast(r kernel.Reader, to time.Time) (Forecast, error) {
	out := Forecast{To: to}
	var err error
	if out.Start, out.Overdrawn, err = b.cash(r); err != nil {
		return out, err
	}
	out.Events, err = b.outstanding(to)
	if err != nil {
		return out, err
	}
	incomes, err := b.incomes(to)
	if err != nil {
		return out, err
	}
	if len(incomes) > 0 {
		out.NextIncome = incomes[0].Day
	}
	out.Events = append(out.Events, incomes...)
	slices.SortStableFunc(out.Events, func(a, b Due) int { return a.Day.Compare(b.Day) })
	if out.In, out.Out, err = b.sums(out.Events); err != nil {
		return out, err
	}
	if err := out.play(b.today); err != nil {
		return out, err
	}
	keep, err := b.keep(r)
	if err != nil {
		return out, err
	}
	out.Tight = tightness(out.Start.Amount.Amount-out.Overdrawn.Amount.Amount, out.Low.Amount.Amount, keep)
	return out, nil
}

// sums adds up what comes in and what goes out, both above zero.
func (b records) sums(events []Due) (in, out kernel.Total, err error) {
	incoming, outgoing := total{sum: money.Zero(b.rates.Base)}, total{sum: money.Zero(b.rates.Base)}
	for _, e := range events {
		to := &incoming
		if e.Amount.IsNegative() {
			to = &outgoing
		}
		if err := to.add(e.Value, e.Amount.Currency); err != nil {
			return kernel.Total{}, kernel.Total{}, err
		}
	}
	return incoming.total(), outgoing.total(), nil
}

// play works out the balance of every day.
func (f *Forecast) play(today time.Time) error {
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

// tightness judges the lowest balance against what there was at the start.
func tightness(start, low, keep int64) Tightness {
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

// keep returns what the household wants to have at all times.
func (b records) keep(r kernel.Reader) (int64, error) {
	raw, _, err := kernel.Value(r, kernel.Values, bills.PlanKey)
	if err != nil {
		return 0, err
	}
	plan, err := bills.ParsePlan(raw)
	return plan.MinKeepMinor, err
}

// total adds up converted amounts and names the currencies of those that could not be converted.
type total struct {
	sum     money.Money
	missing []string
}

// add includes the size of an amount.
func (t *total) add(value *money.Money, code string) error {
	if value == nil {
		t.missing = append(t.missing, code)
		return nil
	}
	size, err := value.AbsChecked()
	if err != nil {
		return err
	}
	t.sum, err = t.sum.Add(size)
	return err
}

func (t total) total() kernel.Total {
	slices.SortFunc(t.missing, cmp.Compare)
	return kernel.Total{Amount: t.sum, Missing: slices.Compact(t.missing)}
}
