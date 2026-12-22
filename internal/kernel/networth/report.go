// SPDX-License-Identifier: MIT

package networth

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// typicalMonths is how many whole months an average month is taken from.
	typicalMonths = 3
	// mostPoints is how many months the history shows before it starts to skip some.
	mostPoints = 36
)

// facts are the records behind one report.
type facts struct {
	now, today time.Time
	view       View
	rates      currency.Rates
	windows    freshness.Windows
	// accounts are those in use, rated those of them with an exchange rate.
	accounts, rated []domain.Account
	transactions    []domain.Transaction
	links           []domain.TxnLink
}

func read(r kernel.Reader, now time.Time, view View) (*facts, error) {
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	f := &facts{
		now: now, today: dateutil.DayStart(now), view: view,
		rates: kernelread.Rates(settings), windows: kernelread.FreshnessWindows(settings),
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	for _, account := range accounts {
		if account.Archived {
			continue
		}
		f.accounts = append(f.accounts, account)
		if f.rates.Has(account.Currency) {
			f.rated = append(f.rated, account)
		}
	}
	if f.transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return nil, err
	}
	f.links, err = kernel.List(r, kernel.TxnLinks)
	return f, err
}

func (f *facts) base(amount int64) money.Money { return money.New(amount, f.rates.Base) }

func (f *facts) report() (Page, error) {
	out := Page{Today: f.today, Empty: len(f.accounts) == 0}
	if out.Empty {
		return out, nil
	}
	out.Window = f.window()
	tomorrow := f.today.AddDate(0, 0, 1)
	var err error
	if out.Points, err = balancesheet.Series(f.rated, f.transactions, moments(out.Window, tomorrow), f.rates); err != nil {
		return Page{}, err
	}
	if out.Bridge, err = attribution.BuildBridge(attribution.Input{
		Accounts: f.rated, Txns: f.transactions, Rates: f.rates,
		Since: out.Window.From, Until: tomorrow, IsAdjustment: ledger.StatedBalances(f.view.Adjustment),
	}); err != nil {
		return Page{}, err
	}
	if out.Cause, err = cause(out.Bridge); err != nil {
		return Page{}, err
	}
	out.Pace = balancesheet.BuildPace(out.Points)
	f.totals(&out)
	listed, err := f.listed(out.Bridge)
	if err != nil {
		return Page{}, err
	}
	now := out.Points[len(out.Points)-1]
	out.Own = f.side(true, now, listed)
	out.Owe = f.side(false, now, listed)
	out.Movers = movers(listed)
	if err := f.assess(&out, now); err != nil {
		return Page{}, err
	}
	return out, nil
}

// window lays the chosen number of months over the calendar. All time opens in the month of the
// first transaction.
func (f *facts) window() Window {
	month := dateutil.MonthStart(f.today)
	out := Window{Months: f.view.Months, Span: f.view.Months, To: f.today}
	if f.view.Months != AllTime {
		out.From = dateutil.AddMonths(month, 1-f.view.Months)
		return out
	}
	first := f.today
	for i := range f.transactions {
		if date := f.transactions[i].Date; !date.IsZero() && date.Before(first) {
			first = date
		}
	}
	out.From = dateutil.MonthStart(first)
	out.Span = (month.Year()-out.From.Year())*12 + int(month.Month()) - int(out.From.Month()) + 1
	return out
}

// moments are the times a balance sheet is drawn up for: the start of each month, or of every few
// months of a long window, and the end of today.
func moments(w Window, tomorrow time.Time) []time.Time {
	step := (w.Span + mostPoints - 1) / mostPoints
	var out []time.Time
	for month := 0; month < w.Span; month += step {
		out = append(out, dateutil.AddMonths(w.From, month))
	}
	return append(out, tomorrow)
}

// cause finds the step that moved most and its part of all movement. Against the net change alone
// it could read as "99%" while two other steps quietly cancel out.
func cause(b attribution.Bridge) (*Cause, error) {
	var gross, most int64
	var out *Cause
	for _, leg := range b.Legs {
		size, err := money.Abs(leg.AmountMinor)
		if err != nil {
			return nil, err
		}
		if leg.Kind == attribution.LegResidual {
			continue
		}
		if gross, err = money.Add(gross, size); err != nil {
			return nil, err
		}
		if size > most {
			most, out = size, &Cause{Leg: leg.Kind}
		}
	}
	if out == nil {
		return nil, nil
	}
	percent, err := money.MulDiv(most, 100, gross, money.RoundTowardZero)
	out.Percent = percent
	return out, err
}

// totals fills in the headline from the last point of the history, and what it leaves out.
func (f *facts) totals(out *Page) {
	_, missing := ledger.Convertible(f.accounts, f.rates)
	now := out.Points[len(out.Points)-1]
	total := func(amount int64) kernel.Total { return kernel.Total{Amount: f.base(amount), Missing: missing} }
	out.Net, out.Assets, out.Debts = total(now.NetMinor), total(now.AssetsMinor), total(now.LiabilitiesMinor)
	for _, account := range f.accounts {
		switch {
		case !account.CountsInNetWorth():
			out.ByChoice = append(out.ByChoice, account.Name)
		case !f.rates.Has(account.Currency):
			out.NoRate = append(out.NoRate, account.Name)
		}
	}
}

// listed describes every account in use.
func (f *facts) listed(b attribution.Bridge) ([]Account, error) {
	balances, err := ledger.BalancesThrough(f.accounts, f.transactions, f.today)
	if err != nil {
		return nil, err
	}
	moves := make(map[string]attribution.AccountMove, len(b.Accounts))
	for _, move := range b.Accounts {
		moves[move.AccountID] = move
	}
	out := make([]Account, 0, len(f.accounts))
	for _, account := range f.accounts {
		row := Account{Account: account}
		if row.Balance, err = balances[account.ID].Mul(account.InflowSign()); err != nil {
			return nil, err
		}
		if move, ok := moves[account.ID]; ok {
			row.Rated, row.Counted, row.Stated = true, move.Counted, move.Stated
			row.Start, row.End, row.Move = f.base(move.Start), f.base(move.End), f.base(move.Move())
			row.Flow, row.Adjusted, row.Worth = f.base(move.Flow), f.base(move.Adjusted), f.base(move.End)
			if owned, _ := balancesheet.SideOf(account, move.End); !owned {
				if row.Worth, err = row.Worth.NegChecked(); err != nil {
					return nil, err
				}
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// side gathers what is owned or what is owed.
func (f *facts) side(owned bool, now balancesheet.Point, listed []Account) Side {
	order, amounts, total := balancesheet.LiabilityBuckets, now.Liabilities, now.LiabilitiesMinor
	if owned {
		order, amounts, total = balancesheet.AssetBuckets, now.Assets, now.AssetsMinor
	}
	out := Side{Total: f.base(total)}
	parts := make([]int64, len(order))
	for i, bucket := range order {
		parts[i] = amounts[bucket]
	}
	for i, percent := range balancesheet.Shares(parts, total) {
		if parts[i] != 0 {
			out.Parts = append(out.Parts, Part{Bucket: order[i], Amount: f.base(parts[i]), Percent: percent})
		}
	}
	for _, account := range listed {
		if here, _ := balancesheet.SideOf(account.Account, account.Balance.Amount); here == owned {
			out.Accounts = append(out.Accounts, account)
		}
	}
	slices.SortFunc(out.Accounts, func(a, b Account) int {
		return cmp.Or(
			first(a.Counted, b.Counted), first(a.Rated, b.Rated),
			cmp.Compare(b.Worth.Amount, a.Worth.Amount), cmp.Compare(a.ID, b.ID))
	})
	worths := make([]int64, len(out.Accounts))
	for i, account := range out.Accounts {
		if account.Counted {
			worths[i] = account.Worth.Amount
		}
	}
	for i, percent := range balancesheet.Shares(worths, total) {
		out.Accounts[i].Percent = percent
	}
	return out
}

// first orders what is true before what is not.
func first(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// movers are the accounts behind the change. What they moved adds up to it, so an account that is
// left out of the figures is not among them.
func movers(listed []Account) []Account {
	var out []Account
	for _, account := range listed {
		if account.Counted && !account.Move.IsZero() {
			out = append(out, account)
		}
	}
	size := func(a Account) uint64 {
		if amount := a.Move.Amount; amount < 0 {
			return -uint64(amount)
		}
		return uint64(a.Move.Amount)
	}
	slices.SortFunc(out, func(a, b Account) int {
		return cmp.Or(cmp.Compare(size(b), size(a)), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// assess works out what the balance sheet says about the household, and how far to trust it.
func (f *facts) assess(out *Page, now balancesheet.Point) error {
	spending, err := cashflow.Typical(budgeting.NewNettedLedger(f.transactions, f.links), f.rates, f.today, typicalMonths)
	if err != nil {
		return err
	}
	out.Typical = Typical{Spending: kernel.Total{Amount: spending.Spending, Missing: spending.Missing}, Months: spending.Months}
	cash := now.Assets[balancesheet.BucketCash]
	out.Cash = f.base(cash)
	out.Health = balancesheet.Assess(now.AssetsMinor, now.LiabilitiesMinor, cash, spending.Spending.Amount)

	counted, _ := ledger.Convertible(f.accounts, f.rates)
	in := balancesheet.QualityInput{
		Accounts: counted, Contributions: map[string]int64{}, Stated: map[string]bool{},
		Base: f.rates.Base, Now: f.now,
		IsStale:          func(a domain.Account) bool { return freshness.IsStale(a, f.windows, f.now) },
		ExcludedByChoice: len(out.ByChoice), ExcludedNoRate: len(out.NoRate),
	}
	for _, move := range out.Bridge.Accounts {
		in.Contributions[move.AccountID], in.Stated[move.AccountID] = move.End, move.Stated
	}
	out.Quality, err = balancesheet.AssessQuality(in)
	return err
}
