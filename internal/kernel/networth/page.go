// SPDX-License-Identifier: MIT

package networth

import (
	"cmp"
	"math"
	"slices"
	"strings"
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
	out := Page{Today: f.today, Empty: len(f.accounts) == 0, InUse: len(f.accounts), Member: f.member, Members: f.members}
	if out.Empty {
		return out, nil
	}
	counted := ledger.Convertible(f.accounts, f.rates)
	first := ledger.Begins(counted, f.transactions, f.now)
	out.Window = f.window(first)
	bridge, listed, miss, err := f.compare(out.Window.From, f.today)
	if err != nil {
		return Page{}, err
	}
	out.Counted, out.Start = len(counted), f.base(bridge.StartMinor)
	out.Net = kernel.Total{Amount: f.base(bridge.EndMinor), Missing: miss.Net}
	out.Missing = miss.Net
	out.Accounts = slices.SortedFunc(slices.Values(listed), func(a, b Account) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	for _, account := range listed {
		if account.LeftOut != "" {
			out.LeftOut = append(out.LeftOut, account)
		}
	}
	if len(counted) == 0 {
		out.Own.Total = kernel.Total{Amount: f.base(0), Missing: miss.Own}
		out.Owe.Total = kernel.Total{Amount: f.base(0), Missing: miss.Owe}
		out.Reserve.Cash = f.base(0)
		out.Answer, err = f.answer(out)
		return out, err
	}
	out.Steps = f.steps(bridge)
	if out.Answer, err = f.answer(out); err != nil {
		return Page{}, err
	}
	hist, err := f.buildHistory(out.Window, first, counted)
	if err != nil {
		return Page{}, err
	}
	if err := f.balanceSheet(&out, listed, miss, hist.now); err != nil {
		return Page{}, err
	}
	out.Movers = movers(listed)
	f.trust(&out, counted, listed)
	out.Points, out.Missing = hist.points, hist.missing
	out.Course = course(out.Points, out.Window.step())
	if out.Marks, err = f.marks(out.Points); err != nil {
		return Page{}, err
	}
	return out, f.milestonesFrom(&out, first, hist.monthlyDays, hist.monthlySheets)
}

// bridge builds the attribution bridge from the beginning of from to the end of lastDay(to).
func (f *facts) bridge(from, to time.Time) (attribution.Bridge, error) {
	last := f.lastDay(to)
	return attribution.BuildBridge(attribution.Input{
		Accounts: f.rated, Txns: f.transactions, Rates: f.rates,
		Since: from, Until: last.AddDate(0, 0, 1), IsAdjustment: ledger.StatedBalances(f.view.Adjustment),
	})
}

// compare explains the change from the beginning of one day to the beginning of another, or to the
// end of today, and describes every account in use at that time.
func (f *facts) compare(from, to time.Time) (attribution.Bridge, []Account, balancesheet.Missing, error) {
	last := f.lastDay(to)
	balances, err := f.balances(last)
	if err != nil {
		return attribution.Bridge{}, nil, balancesheet.Missing{}, err
	}
	miss, err := balancesheet.MissingFrom(f.accounts, balances, f.rates)
	if err != nil {
		return attribution.Bridge{}, nil, balancesheet.Missing{}, err
	}
	bridge, err := f.bridge(from, to)
	if err != nil {
		return attribution.Bridge{}, nil, balancesheet.Missing{}, err
	}
	listed, err := f.list(balances, bridge)
	if err != nil {
		return attribution.Bridge{}, nil, balancesheet.Missing{}, err
	}
	return bridge, listed, miss, share(listed)
}

// lastDay is the last day of a time that ends when a day begins, or at the end of today.
func (f *facts) lastDay(to time.Time) time.Time {
	if to.Before(f.today) {
		return to.AddDate(0, 0, -1)
	}
	return f.today
}

// balances returns what is in every account at the end of a day. It names an account whose balance
// cannot be worked out.
func (f *facts) balances(day time.Time) (map[string]money.Money, error) {
	balances, err := ledger.BalancesThrough(f.accounts, f.transactions, day)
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
		out.From = balancesheet.Opens(first, f.today, f.view.Months)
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
	return absMagnitude(m.Amount)
}

func absMagnitude(v int64) uint64 {
	if v == math.MinInt64 {
		return 1 << 63
	}
	if v < 0 {
		return absMagnitude(-v)
	}
	return uint64(v)
}

// answer puts the outcome in a few facts.
func (f *facts) answer(page Page) (Answer, error) {
	zero := f.base(0)
	switch {
	case page.Counted == 0 && len(page.Net.Missing) > 0:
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
	if out.Change, err = change.AbsChecked(); err != nil {
		return Answer{}, err
	}
	out.Way = wayOf(change)
	out.Reason, err = reason(out.Way, page.Steps)
	return out, err
}

func wayOf(change money.Money) Way {
	switch {
	case change.IsPositive():
		return Up
	case change.IsNegative():
		return Down
	}
	return Same
}

// reason is the largest step in one direction, nil without one.
func reason(way Way, steps []Step) (*Reason, error) {
	for _, step := range steps {
		if step.Kind != Rounding && way == wayOf(step.Amount) {
			amount, err := step.Amount.AbsChecked()
			return &Reason{Kind: step.Kind, Amount: amount}, err
		}
	}
	return nil, nil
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
			ID: account.ID, Name: account.Name, Kind: accountkind.Of(account, f.today), Owed: !owned, Debt: account.IsLiability(),
			Held: held, Checked: dateutil.RecordedDay(account.BalanceAsOf, f.now),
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

// share works out what part of its side every account is that is in the figures.
func share(listed []Account) error {
	for _, owed := range []bool{false, true} {
		var side []*Account
		var total int64
		for i := range listed {
			account := &listed[i]
			if account.LeftOut != "" || account.Owed != owed {
				continue
			}
			sum, err := money.Add(total, account.Worth.Amount)
			if err != nil {
				return err
			}
			side, total = append(side, account), sum
		}
		slices.SortFunc(side, func(a, b *Account) int { return byWorth(*a, *b) })
		worths := make([]int64, len(side))
		for i, account := range side {
			worths[i] = account.Worth.Amount
		}
		for i, percent := range balancesheet.Shares(worths, total) {
			side[i].Percent = percent
		}
	}
	return nil
}

// byWorth puts the largest first. Of two that are equal the first by name comes first, as on the page of accounts: the
// percent that is left over by rounding goes to that one.
func byWorth(a, b Account) int {
	return cmp.Or(cmp.Compare(b.Worth.Amount, a.Worth.Amount), byName(a, b))
}

func byName(a, b Account) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
}

// movers are the accounts behind the change. What they moved adds up to it, so an account that is
// left out of the figures is not among them.
func movers(listed []Account) []Account {
	out := slices.DeleteFunc(slices.Clone(listed), func(a Account) bool { return a.LeftOut != "" || a.Move.IsZero() })
	slices.SortFunc(out, func(a, b Account) int {
		return cmp.Or(cmp.Compare(size(b.Move), size(a.Move)), byName(a, b))
	})
	return out
}

// balanceSheet fills in the two sides and what they say together from the shared history point.
func (f *facts) balanceSheet(out *Page, listed []Account, miss balancesheet.Missing, now balancesheet.Point) error {
	var err error
	if out.Own, err = f.side(listed, false, kernel.Total{Amount: f.base(now.AssetsMinor), Missing: miss.Own}); err != nil {
		return err
	}
	if out.Owe, err = f.side(listed, true, kernel.Total{Amount: f.base(now.LiabilitiesMinor), Missing: miss.Owe}); err != nil {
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
	slices.SortFunc(accounts, byWorth)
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
	var cashMissing []string
	for _, account := range f.accounts {
		if !accountkind.Counts(account) || f.rates.Has(account.Currency) {
			continue
		}
		row := byID[account.ID]
		stated := row.Held.Amount
		if row.Owed {
			stated = -stated
		}
		if stated != 0 && accountkind.Spendable(account, stated, f.today) {
			cashMissing = append(cashMissing, account.Currency)
		}
	}
	spending, err := cashflow.Typical(budgeting.NewNettedLedgerAsOf(f.spent, f.today, f.links), f.household, f.rates, f.today, typicalMonths, f.onCards)
	if err != nil {
		return err
	}
	missing := slices.Compact(slices.Sorted(slices.Values(slices.Concat(cashMissing, spending.Missing))))
	out.Reserve = Reserve{Cash: cash, Missing: missing, Spending: kernel.Total{Amount: spending.Cost, Missing: spending.Missing}, Months: spending.Months}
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
