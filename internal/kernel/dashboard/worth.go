// SPDX-License-Identifier: MIT

package dashboard

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/networthview"
	"github.com/monstercameron/CashFlux/internal/nwchange"
)

const historyMonths = 6

// worth returns the position in view, with the household's beside it when the view is limited.
func (f *facts) worth() (Worth, error) {
	out, err := f.position(f.accounts)
	if err != nil {
		return Worth{}, err
	}
	month := nwchange.MonthToDate(f.today).Since
	history, _, err := f.history(month, historyMonths)
	if err != nil {
		return Worth{}, err
	}
	out.History = history
	start, end := history[len(history)-2].Amount, history[len(history)-1].Amount
	change, err := end.Sub(start)
	if err != nil {
		return Worth{}, err
	}
	out.Month = Movement{From: month, To: f.today, Start: start, End: end, Change: change}
	if f.view.Scope.IsAll() {
		return out, nil
	}
	household, err := f.position(f.household)
	if err != nil {
		return Worth{}, err
	}
	out.Household = &household
	return out, nil
}

// position adds up balances at the end of today.
func (f *facts) position(accounts []domain.Account) (Worth, error) {
	snapshot := networthview.BuildAsOf(accounts, f.all, f.rates, f.today)
	if snapshot.Err != nil {
		return Worth{}, snapshot.Err
	}
	total := func(amount money.Money) kernel.Total {
		return kernel.Total{Amount: amount, Missing: snapshot.MissingCurrencies}
	}
	out := Worth{
		Assets: total(snapshot.Assets), Debts: total(snapshot.Liabilities), Net: total(snapshot.Net),
		NoRate: snapshot.ExcludedAccounts, ByChoice: snapshot.ExcludedByChoice,
	}
	for _, account := range accounts {
		if account.CountsInNetWorth() && account.Currency != f.rates.Base && f.rates.Has(account.Currency) {
			out.Converted = true
		}
	}
	return out, nil
}

// history returns net worth at the start of months up to and including last, then now. Accounts
// without an exchange rate are left out and their currencies listed.
func (f *facts) history(last time.Time, months int) ([]Point, []string, error) {
	accounts, missing := ledger.Convertible(f.accounts, f.rates)
	days := make([]time.Time, 0, months+1)
	for i := months - 1; i >= 0; i-- {
		days = append(days, dateutil.AddMonths(last, -i))
	}
	days = append(days, f.tomorrow())
	amounts, err := ledger.NetWorthSeries(accounts, f.all, days, f.rates)
	if err != nil {
		return nil, nil, err
	}
	points := make([]Point, len(days))
	for i, day := range days {
		points[i] = Point{Day: day, Amount: amounts[i]}
	}
	now := &points[len(points)-1]
	now.Day, now.Now = f.today, true
	return points, missing, nil
}

// trend returns net worth over the last months of the view, with the current figure at the end.
func (f *facts) trend(months int) (*Trend, error) {
	last := dateutil.MonthStart(f.today)
	if !f.current() {
		last = dateutil.MonthStart(f.view.End)
	}
	points, missing, err := f.history(last, months)
	if err != nil {
		return nil, err
	}
	out := &Trend{Points: points, Low: points[0].Amount, High: points[0].Amount, Missing: missing}
	for _, point := range points {
		if point.Amount.Amount < out.Low.Amount {
			out.Low = point.Amount
		}
		if point.Amount.Amount > out.High.Amount {
			out.High = point.Amount
		}
	}
	out.Change, err = points[len(points)-1].Amount.Sub(points[0].Amount)
	return out, err
}
