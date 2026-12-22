// SPDX-License-Identifier: MIT

package dashboard

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// cashAccounts returns the accounts in view whose money can be spent today, and what they hold.
func (f *facts) cashAccounts() (accounts []domain.Account, balances []money.Money, err error) {
	for _, account := range f.accounts {
		if account.IsLiability() {
			continue
		}
		balance, err := ledger.BalanceThrough(account, f.all, f.today)
		if err != nil {
			return nil, nil, err
		}
		if accountkind.Spendable(account, balance.Amount, f.today) {
			accounts, balances = append(accounts, account), append(balances, balance)
		}
	}
	return accounts, balances, nil
}

// dueBill is a payment nobody has dealt with, and whether somebody has to act to pay it.
type dueBill struct {
	Bill
	byHand bool
}

// recurringInView returns the repeating payments of the accounts in view and those without an
// account, which belong to everyone.
func (f *facts) recurringInView() []domain.Recurring {
	if !f.limited {
		return f.recurring
	}
	inView := map[string]bool{"": true}
	for _, account := range f.accounts {
		inView[account.ID] = true
	}
	return slices.DeleteFunc(slices.Clone(f.recurring), func(item domain.Recurring) bool { return !inView[item.AccountID] })
}

// outstanding returns late bills and the unpaid ones up to and including until, soonest first.
func (f *facts) outstanding(until time.Time) ([]dueBill, error) {
	settled, err := kernelread.Settled(f.r)
	if err != nil {
		return nil, err
	}
	recurring := f.recurringInView()
	unpaid, err := bills.Outstanding(f.accounts, recurring, f.all, settled, f.today, until)
	if err != nil {
		return nil, err
	}
	collected := map[string]bool{}
	for _, item := range recurring {
		collected[bills.RecurringBill(item.ID)] = item.Autopay || item.Autopost
	}
	out := make([]dueBill, len(unpaid))
	for i, bill := range unpaid {
		out[i] = dueBill{Bill: billRow(bill), byHand: !collected[bill.AccountID]}
	}
	return out, nil
}

func billRow(bill bills.Bill) Bill {
	row := Bill{ID: bill.AccountID, Name: bill.Name, Due: bill.DueDate, Days: bill.DaysUntil, Amount: bill.Amount}
	if id, repeats := bills.RecurringIDFromAccount(bill.AccountID); repeats {
		row.RecurringID, row.AccountID = id, bill.AnchorAccountID
	} else {
		row.AccountID = bill.AccountID
	}
	return row
}

// monthBills are the payments that Spendable takes off.
func (f *facts) monthBills() []bills.Bill {
	return safespend.Bills(f.accounts, f.recurringInView(), f.today, safespend.Until(f.today).AddDate(0, 0, 1))
}

// billList returns those of the month's payments that nobody has dealt with yet.
func (f *facts) billList(limit int) (*Bills, error) {
	settled, err := kernelread.Settled(f.r)
	if err != nil {
		return nil, err
	}
	out := &Bills{Until: safespend.Until(f.today)}
	var amounts []money.Money
	for _, bill := range bills.FilterPaid(f.monthBills(), nil, f.all) {
		done := false
		for _, id := range bill.Identities() {
			paid, err := settled(id, bill.DueDate)
			if err != nil {
				return nil, err
			}
			done = done || paid
		}
		if done {
			continue
		}
		amounts = append(amounts, bill.Amount)
		if len(out.Rows) < limit {
			out.Rows = append(out.Rows, billRow(bill))
		}
	}
	out.Total = len(amounts)
	out.Due, err = f.sum(amounts)
	return out, err
}

// setAsides returns what the goals in view ask for this month, and the currencies without a rate
// that keep one from being worked out.
func (f *facts) setAsides() (amounts []money.Money, unrated []string, err error) {
	for _, goal := range f.goals {
		amount, err := safespend.SetAsides([]domain.Goal{goal}, f.today)
		if err == nil {
			amounts = append(amounts, amount...)
			continue
		}
		// Something is saved in another currency than the target.
		state := goals.EvaluateGoal(goal, goals.TaskSummary{}, f.rates, f.today)
		without := slices.DeleteFunc(slices.Clone(state.Coverage.UnavailableCurrencies), f.rates.Has)
		switch {
		case state.Err == nil && state.HasMonthlyNeeded:
			amounts = append(amounts, state.MonthlyNeeded)
		case len(without) > 0:
			unrated = union(unrated, without)
		case state.Err != nil:
			return nil, nil, err
		}
	}
	return amounts, unrated, nil
}

// spendable answers what can be spent until the end of the month.
func (f *facts) spendable() (Spendable, error) {
	due := f.monthBills()
	out := Spendable{State: Unknown, Until: safespend.Until(f.today), BillCount: len(due), Lacking: money.Zero(f.rates.Base)}
	accounts, balances, err := f.cashAccounts()
	if err != nil {
		return Spendable{}, err
	}
	amounts := make([]money.Money, len(due))
	for i, bill := range due {
		amounts[i] = bill.Amount
	}
	setAside, unrated, err := f.setAsides()
	if err != nil {
		return Spendable{}, err
	}
	for _, part := range []struct {
		total   *kernel.Total
		amounts []money.Money
	}{{&out.Cash, balances}, {&out.Bills, amounts}, {&out.Goals, setAside}} {
		if *part.total, err = f.sum(part.amounts); err != nil {
			return Spendable{}, err
		}
	}
	out.Goals.Missing = union(out.Goals.Missing, unrated)
	verdict, left, lacking, err := safespend.Judge(out.Cash.Amount.Amount, out.Bills.Amount.Amount, out.Goals.Amount.Amount)
	if err != nil {
		return Spendable{}, err
	}
	out.Left = kernel.Total{
		Amount:  money.New(left, f.rates.Base),
		Missing: union(union(out.Cash.Missing, out.Bills.Missing), out.Goals.Missing),
	}
	if len(accounts) == 0 {
		return out, nil
	}
	out.Lacking.Amount = lacking
	switch verdict {
	case safespend.Free:
		out.State = Fine
	case safespend.Spent:
		out.State = Spent
	case safespend.GoalsShort:
		out.State = GoalsShort
	default:
		out.State = Short
	}
	out.Old, err = f.oldBalances(accounts)
	return out, err
}

func (f *facts) sum(amounts []money.Money) (kernel.Total, error) {
	sum, err := kernel.NewSummer(f.r)
	if err != nil {
		return kernel.Total{}, err
	}
	for _, amount := range amounts {
		if err := sum.Add(amount); err != nil {
			return kernel.Total{}, err
		}
	}
	return sum.Total(), nil
}

// oldBalances returns those of accounts whose balance needs confirming, longest ago first.
func (f *facts) oldBalances(accounts []domain.Account) ([]UnconfirmedRow, error) {
	old, err := f.unconfirmedAccounts()
	if err != nil {
		return nil, err
	}
	var rows []UnconfirmedRow
	for _, account := range old {
		if slices.ContainsFunc(accounts, func(other domain.Account) bool { return other.ID == account.ID }) {
			rows = append(rows, f.unconfirmedRow(account))
		}
	}
	slices.SortStableFunc(rows, func(a, b UnconfirmedRow) int { return a.Since.Compare(b.Since) })
	return rows, nil
}

func (f *facts) unconfirmedRow(account domain.Account) UnconfirmedRow {
	return UnconfirmedRow{ID: account.ID, Name: account.Name, Since: account.BalanceAsOf, Days: freshness.DaysSinceUpdate(account, f.now)}
}

// unconfirmedAccounts returns the accounts whose balance needs confirming and was not dismissed.
func (f *facts) unconfirmedAccounts() ([]domain.Account, error) {
	dismissed, err := stored[freshness.Dismissals](f.r, keyDismissals)
	if err != nil {
		return nil, err
	}
	return freshness.VisibleStaleAccounts(f.household, f.windows, dismissed, f.now), nil
}
