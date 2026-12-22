// SPDX-License-Identifier: MIT

package dashboard

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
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

// dueBill is a payment nobody has dealt with, how many later ones were missed too, and whether somebody has to act to pay it.
type dueBill struct {
	Bill
	missed int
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
		out[i] = dueBill{Bill: billRow(bill), missed: bill.Missed, byHand: !collected[bill.AccountID]}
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

// owed are the payments that Spendable takes off.
func (f *facts) owed() (safespend.Owed, error) {
	if f.toPay != nil {
		return *f.toPay, nil
	}
	settled, err := kernelread.Settled(f.r)
	if err != nil {
		return safespend.Owed{}, err
	}
	owed, err := safespend.Owe(f.accounts, f.recurringInView(), f.all, settled, f.today)
	if err == nil {
		f.toPay = &owed
	}
	return owed, err
}

func (f *facts) billList(limit int) (*Bills, error) {
	owed, err := f.owed()
	if err != nil {
		return nil, err
	}
	out := &Bills{Until: safespend.Until(f.today), Total: len(owed.Open)}
	for _, bill := range firstOf(owed.Open, limit) {
		out.Rows = append(out.Rows, billRow(bill))
	}
	out.Due, err = f.sum(amountsOf(owed.Open))
	return out, err
}

func amountsOf(list []bills.Bill) []money.Money {
	out := make([]money.Money, len(list))
	for i, bill := range list {
		out[i] = bill.Amount
	}
	return out
}

// late adds up everything that is late, also what is charged to a card.
func (f *facts) late() (Late, error) {
	due, err := f.outstanding(f.today)
	if err != nil {
		return Late{}, err
	}
	var amounts []money.Money
	for _, bill := range due {
		if bill.Days < 0 {
			amounts = append(amounts, bill.Amount)
		}
	}
	total, err := f.sum(amounts)
	return Late{Total: total, Count: len(amounts)}, err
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
	owed, err := f.owed()
	if err != nil {
		return Spendable{}, err
	}
	out := Spendable{State: Unknown, Until: safespend.Until(f.today), LateCount: len(owed.Late), BillCount: len(owed.Open), Lacking: money.Zero(f.rates.Base)}
	accounts, balances, err := f.cashAccounts()
	if err != nil {
		return Spendable{}, err
	}
	setAside, unrated, err := f.setAsides()
	if err != nil {
		return Spendable{}, err
	}
	for _, part := range []struct {
		total   *kernel.Total
		amounts []money.Money
	}{{&out.Cash, balances}, {&out.Late, amountsOf(owed.Late)}, {&out.Bills, amountsOf(owed.Open)}, {&out.Goals, setAside}} {
		if *part.total, err = f.sum(part.amounts); err != nil {
			return Spendable{}, err
		}
	}
	out.Goals.Missing = union(out.Goals.Missing, unrated)
	verdict, left, lacking, err := safespend.Parts{
		Cash: out.Cash.Amount.Amount, Late: out.Late.Amount.Amount, Bills: out.Bills.Amount.Amount, Goals: out.Goals.Amount.Amount,
	}.Judge()
	if err != nil {
		return Spendable{}, err
	}
	out.Left = kernel.Total{
		Amount:  money.New(left, f.rates.Base),
		Missing: union(union(out.Cash.Missing, union(out.Late.Missing, out.Bills.Missing)), out.Goals.Missing),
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
	return UnconfirmedRow{ID: account.ID, Name: account.Name, Since: dateutil.RecordedDay(account.BalanceAsOf, f.now), Days: freshness.DaysSinceUpdate(account, f.now)}
}

// unconfirmedAccounts returns the accounts whose balance needs confirming and was not dismissed.
func (f *facts) unconfirmedAccounts() ([]domain.Account, error) {
	dismissed, err := stored[freshness.Dismissals](f.r, keyDismissals)
	if err != nil {
		return nil, err
	}
	return freshness.VisibleStaleAccounts(f.household, f.windows, dismissed, f.now), nil
}
