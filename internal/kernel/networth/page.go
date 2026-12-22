// SPDX-License-Identifier: MIT

package networth

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (f *facts) page() (Page, error) {
	out := Page{Today: f.today, Empty: len(f.accounts) == 0, InUse: len(f.accounts)}
	if out.Empty {
		return out, nil
	}
	balances, err := f.balances()
	if err != nil {
		return Page{}, err
	}
	counted, missing := ledger.Convertible(f.accounts, f.rates)
	first, recorded := ledger.FirstDay(counted, f.transactions)
	if !recorded || first.After(f.today) {
		first = f.today
	}
	out.Window = f.window(first)
	bridge, err := attribution.BuildBridge(attribution.Input{
		Accounts: f.rated, Txns: f.transactions, Rates: f.rates,
		Since: out.Window.From, Until: f.today.AddDate(0, 0, 1), IsAdjustment: ledger.StatedBalances(f.view.Adjustment),
	})
	if err != nil {
		return Page{}, err
	}
	out.Counted, out.Start = len(counted), f.base(bridge.StartMinor)
	out.Net = kernel.Total{Amount: f.base(bridge.EndMinor), Missing: missing}
	listed, err := f.list(balances, bridge)
	if err != nil {
		return Page{}, err
	}
	for _, account := range listed {
		if account.LeftOut != "" {
			out.LeftOut = append(out.LeftOut, account)
		}
	}
	if len(counted) == 0 {
		out.Answer, err = f.answer(out, missing)
		return out, err
	}
	out.Steps = f.steps(bridge)
	if out.Answer, err = f.answer(out, missing); err != nil {
		return Page{}, err
	}
	if err := f.balanceSheet(&out, listed, missing); err != nil {
		return Page{}, err
	}
	out.Movers = movers(listed)
	f.trust(&out, counted, listed)
	if out.Points, err = f.points(out.Window, counted); err != nil {
		return Page{}, err
	}
	return out, f.milestones(&out, first, counted)
}

// balances returns what is in every account at the end of today. It names an account whose balance
// cannot be worked out.
func (f *facts) balances() (map[string]money.Money, error) {
	balances, err := ledger.BalancesThrough(f.accounts, f.transactions, f.today)
	if err == nil {
		return balances, nil
	}
	var problems kernel.Problems
	for _, account := range f.accounts {
		if _, ok := balances[account.ID]; !ok {
			problems.Add("accounts", ProblemBalance, account.Name)
		}
	}
	return nil, cmp.Or(problems.Err(), err)
}

// window lays the chosen number of months over the calendar, from the first record on.
func (f *facts) window(first time.Time) Window {
	out := Window{Months: f.view.Months, From: first, To: f.today}
	if f.view.Months != AllTime {
		if from := dateutil.AddMonths(dateutil.MonthStart(f.today), 1-f.view.Months); from.After(first) {
			out.From = from
		}
	}
	return out
}

var stepKinds = map[attribution.LegKind]StepKind{
	attribution.LegMoneyKept: Kept, attribution.LegMarketMovement: Market, attribution.LegDebtPaidDown: Paid,
	attribution.LegNewDebt: Borrowed, attribution.LegRevaluation: Values, attribution.LegResidual: Rounding,
}

// steps are the legs of the bridge that have an amount, largest first.
func (f *facts) steps(b attribution.Bridge) []Step {
	var out []Step
	for _, leg := range b.Legs {
		if leg.AmountMinor == 0 {
			continue
		}
		step := Step{Kind: stepKinds[leg.Kind], Amount: f.base(leg.AmountMinor)}
		for _, part := range leg.Contributors {
			step.Accounts = append(step.Accounts, StepAccount{AccountID: part.AccountID, Name: part.AccountName, Amount: f.base(part.AmountMinor)})
		}
		out = append(out, step)
	}
	slices.SortStableFunc(out, func(a, b Step) int { return cmp.Compare(size(b.Amount), size(a.Amount)) })
	return out
}

// size is an amount without its sign. Unlike the amount, it always fits.
func size(m money.Money) uint64 {
	if m.Amount < 0 {
		return -uint64(m.Amount)
	}
	return uint64(m.Amount)
}

// answer puts the outcome in a few facts.
func (f *facts) answer(page Page, missing []string) (Answer, error) {
	zero := f.base(0)
	switch {
	case page.Counted == 0 && len(missing) > 0:
		return Answer{Way: NoRates, Amount: zero, Change: zero}, nil
	case page.Counted == 0:
		return Answer{Way: NoneCounted, Amount: zero, Change: zero}, nil
	}
	net, err := page.Net.Amount.AbsChecked()
	if err != nil {
		return Answer{}, err
	}
	out := Answer{Way: Same, Below: page.Net.Amount.IsNegative(), Amount: net, Change: zero}
	if !page.Window.From.Before(page.Today) {
		out.Way = Started
		return out, nil
	}
	change, err := page.Net.Amount.Sub(page.Start)
	if err != nil {
		return Answer{}, err
	}
	switch {
	case change.IsPositive():
		out.Way = Up
	case change.IsNegative():
		out.Way = Down
	}
	if out.Change, err = change.AbsChecked(); err != nil {
		return Answer{}, err
	}
	for _, step := range page.Steps {
		if step.Kind != Rounding && (out.Way == Up && step.Amount.IsPositive() || out.Way == Down && step.Amount.IsNegative()) {
			amount, err := step.Amount.AbsChecked()
			out.Reason = &Reason{Kind: step.Kind, Amount: amount}
			return out, err
		}
	}
	return out, nil
}

// list describes every account in use.
func (f *facts) list(balances map[string]money.Money, b attribution.Bridge) ([]Account, error) {
	moves := make(map[string]attribution.AccountMove, len(b.Accounts))
	for _, move := range b.Accounts {
		moves[move.AccountID] = move
	}
	out := make([]Account, 0, len(f.accounts))
	for _, account := range f.accounts {
		stated, err := balances[account.ID].Mul(account.InflowSign())
		if err != nil {
			return nil, err
		}
		held, err := stated.AbsChecked()
		if err != nil {
			return nil, err
		}
		owned, _ := balancesheet.SideOf(account, stated.Amount)
		row := Account{
			ID: account.ID, Name: account.Name, Kind: accountkind.Of(account, f.today), Owed: !owned,
			Held: held, Checked: account.BalanceAsOf,
		}
		move, rated := moves[account.ID]
		switch {
		case !accountkind.Counts(account):
			row.LeftOut = ByChoice
		case !rated:
			row.LeftOut = NoRate
		default:
			row.Old = accountkind.Confirmable(account) && freshness.IsStale(account, f.windows, f.now)
		}
		if rated {
			row.Start, row.Flow, row.Adjusted = f.base(move.Start), f.base(move.Flow), f.base(move.Adjusted)
			row.End, row.Move, row.Stated = f.base(move.End), f.base(move.Move()), move.Stated
			if row.Worth, err = row.End.AbsChecked(); err != nil {
				return nil, err
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// movers are the accounts behind the change. What they moved adds up to it, so an account that is
// left out of the figures is not among them.
func movers(listed []Account) []Account {
	out := slices.DeleteFunc(slices.Clone(listed), func(a Account) bool { return a.LeftOut != "" || a.Move.IsZero() })
	slices.SortFunc(out, func(a, b Account) int {
		return cmp.Or(cmp.Compare(size(b.Move), size(a.Move)), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// balanceSheet fills in the two sides and what they say together.
func (f *facts) balanceSheet(out *Page, listed []Account, missing []string) error {
	sheet, err := balancesheet.Series(f.rated, f.transactions, []time.Time{f.today.AddDate(0, 0, 1)}, f.rates)
	if err != nil {
		return err
	}
	now := sheet[0]
	total := func(amount int64) kernel.Total { return kernel.Total{Amount: f.base(amount), Missing: missing} }
	if out.Own, err = f.side(listed, false, total(now.AssetsMinor)); err != nil {
		return err
	}
	if out.Owe, err = f.side(listed, true, total(now.LiabilitiesMinor)); err != nil {
		return err
	}
	if now.AssetsMinor > 0 {
		percent, err := money.MulDiv(now.LiabilitiesMinor, 100, now.AssetsMinor, money.RoundHalfAwayFromZero)
		if err != nil {
			return err
		}
		out.DebtPercent = &percent
	}
	return f.reserve(out, listed)
}

// side gathers the accounts that are owned, or those that are owed, by kind.
func (f *facts) side(listed []Account, owed bool, total kernel.Total) (Side, error) {
	accounts := slices.DeleteFunc(slices.Clone(listed), func(a Account) bool { return a.LeftOut != "" || a.Owed != owed })
	slices.SortFunc(accounts, func(a, b Account) int {
		return cmp.Or(cmp.Compare(b.Worth.Amount, a.Worth.Amount), cmp.Compare(a.ID, b.ID))
	})
	worths := make([]int64, len(accounts))
	for i, account := range accounts {
		worths[i] = account.Worth.Amount
	}
	for i, percent := range balancesheet.Shares(worths, total.Amount.Amount) {
		accounts[i].Percent = percent
	}
	out := Side{Total: total}
	var amounts []int64
	for _, kind := range accountkind.All() {
		part := Part{Kind: kind, Amount: f.base(0)}
		for _, account := range accounts {
			if account.Kind != kind || account.Worth.IsZero() {
				continue
			}
			sum, err := part.Amount.Add(account.Worth)
			if err != nil {
				return Side{}, err
			}
			part.Amount, part.Accounts = sum, append(part.Accounts, account)
		}
		if !part.Amount.IsZero() {
			out.Parts, amounts = append(out.Parts, part), append(amounts, part.Amount.Amount)
		}
	}
	for i, percent := range balancesheet.Shares(amounts, total.Amount.Amount) {
		out.Parts[i].Percent = percent
	}
	return out, nil
}

// reserve compares the money that can be spent now with what an average month costs.
func (f *facts) reserve(out *Page, listed []Account) error {
	byID := make(map[string]Account, len(listed))
	for _, account := range listed {
		byID[account.ID] = account
	}
	cash := f.base(0)
	var err error
	for _, account := range f.rated {
		if end := byID[account.ID].End; accountkind.Spendable(account, end.Amount, f.today) {
			if cash, err = cash.Add(end); err != nil {
				return err
			}
		}
	}
	spending, err := cashflow.Typical(budgeting.NewNettedLedger(f.transactions, f.links), f.accounts, f.rates, f.today, typicalMonths)
	if err != nil {
		return err
	}
	out.Reserve = Reserve{Cash: cash, Spending: kernel.Total{Amount: spending.Cost, Missing: spending.Missing}, Months: spending.Months}
	out.Reserve.Tenths, out.Reserve.Known, err = cashflow.MonthsCovered(cash, spending.Cost)
	return err
}

// trust says what the figures rest on.
func (f *facts) trust(out *Page, counted []domain.Account, listed []Account) {
	for _, account := range counted {
		if account.Currency != f.rates.Base && !slices.Contains(out.Converted, account.Currency) {
			out.Converted = append(out.Converted, account.Currency)
		}
	}
	slices.Sort(out.Converted)
	for _, account := range listed {
		if account.Old {
			out.Old = append(out.Old, account)
		}
	}
	// The zero time of an account that was never checked comes first.
	slices.SortStableFunc(out.Old, func(a, b Account) int { return a.Checked.Compare(b.Checked) })
	var largest *Account
	owned := 0
	for i := range out.Own.Parts {
		owned += len(out.Own.Parts[i].Accounts)
		if first := &out.Own.Parts[i].Accounts[0]; largest == nil || first.Worth.Amount > largest.Worth.Amount {
			largest = first
		}
	}
	if third, err := money.CeilDiv(out.Own.Total.Amount.Amount, 3); err == nil && owned > 1 && largest.Worth.Amount >= third {
		held := *largest
		out.Largest, out.LargestOld = &held, held.Old
	}
}
