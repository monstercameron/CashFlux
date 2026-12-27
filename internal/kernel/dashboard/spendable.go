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
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// dueBill is a payment nobody has dealt with, how many later ones were missed too, and whether somebody has to act to pay it.
type dueBill struct {
	Bill
	missed int
	byHand bool
	// waiting is a payment whose day has passed and that is not late: see bills.Bill.
	waiting bool
}

// billsInView keeps the bills of the accounts in view and recurring payments without an account,
// after bills.Outstanding has deduplicated debt minimums against all recurring items (#885).
func (f *facts) billsInView(list []bills.Bill) []bills.Bill {
	if !f.limited {
		return list
	}
	inView := map[string]bool{"": true}
	for _, account := range f.accounts {
		inView[account.ID] = true
	}
	funded := make(map[string]string, len(f.recurring))
	for _, item := range f.recurring {
		funded[bills.RecurringBill(item.ID)] = item.AccountID
	}
	return slices.DeleteFunc(list, func(bill bills.Bill) bool {
		if id, ok := funded[bill.AccountID]; ok {
			return !inView[id]
		}
		return !inView[bill.AccountID]
	})
}

// outstanding returns late bills and the unpaid ones up to and including until, soonest first.
func (f *facts) outstanding(until time.Time) ([]dueBill, error) {
	book, err := f.savings()
	if err != nil {
		return nil, err
	}
	payable := book.Payable()
	unpaid, err := bills.Outstanding(f.accounts, f.recurring, payable.Settled, f.today, until, f.rates)
	if err != nil {
		return nil, err
	}
	unpaid = f.billsInView(unpaid)
	if unpaid, err = bills.Left(unpaid, payable.Rest); err != nil {
		return nil, err
	}
	if unpaid, err = bills.WithBehind(unpaid, f.accounts, payable.Behind); err != nil {
		return nil, err
	}
	collected := map[string]bool{}
	for _, item := range f.recurring {
		collected[bills.RecurringBill(item.ID)] = item.Autopay || item.Autopost
	}
	out := make([]dueBill, len(unpaid))
	for i, bill := range unpaid {
		out[i] = dueBill{Bill: billRow(bill), missed: bill.Missed, byHand: !collected[bill.AccountID], waiting: bill.Waiting}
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

func (f *facts) billList(limit int) (*Bills, error) {
	spend, err := f.toSpend()
	if err != nil {
		return nil, err
	}
	owed := spend.Owed
	out := &Bills{Until: safespend.Until(f.today), Total: len(owed.Open)}
	for _, bill := range firstOf(owed.Open, limit) {
		out.Rows = append(out.Rows, billRow(bill))
	}
	out.Due = spend.Bills
	return out, nil
}

// late adds up everything that is late, also what is charged to a card.
func (f *facts) late() (Late, error) {
	due, err := f.outstanding(f.today)
	if err != nil {
		return Late{}, err
	}
	var amounts []money.Money
	for _, bill := range due {
		if bill.Days < 0 && !bill.waiting {
			amounts = append(amounts, bill.Amount)
		}
	}
	total, err := f.sum(amounts)
	return Late{Total: total, Count: len(amounts)}, err
}

var states = map[safespend.Verdict]SpendState{
	safespend.Free: Fine, safespend.Spent: Spent, safespend.KeepShort: KeepShort, safespend.GoalsShort: GoalsShort, safespend.AsideShort: AsideShort, safespend.Short: Short,
}

// spendable answers what can be spent until the end of the month.
func (f *facts) spendable() (Spendable, error) {
	spend, err := f.toSpend()
	if err != nil {
		return Spendable{}, err
	}
	out := Spendable{
		State: Unknown, Until: spend.Until, Cash: spend.Cash, Overdrawn: spend.Overdrawn, Late: spend.Late, LateCount: len(spend.Owed.Late), Bills: spend.Bills, BillCount: len(spend.Owed.Open),
		Aside: spend.Aside, Goals: spend.Goals, GoalsFlat: spend.GoalsFlat, Planned: spend.Planned, Left: spend.Left, Loose: spend.Loose, Lacking: money.Zero(f.rates.Base),
		Keep: spend.Keep, KeepLacking: spend.KeepLacking,
	}
	book, err := f.savings()
	if err != nil {
		return Spendable{}, err
	}
	if known, err := book.CashKnown(f.inView()); err != nil || !known {
		return out, err
	}
	billsTotal, err := spend.Bills.Amount.Add(spend.Late.Amount)
	if err != nil {
		return Spendable{}, err
	}
	spokenFor := spend.Goals.Amount
	for _, part := range []money.Money{spend.Aside.Amount, spend.Planned.Amount, spend.Keep} {
		if spokenFor, err = spokenFor.Add(part); err != nil {
			return Spendable{}, err
		}
	}
	out.BillsTotal, out.SpokenFor = billsTotal, spokenFor
	out.State, out.Lacking = states[spend.Verdict], spend.Lacking
	if err := kernel.Turn(f.r); err != nil {
		return Spendable{}, err
	}
	if out.Daily, err = f.daily(); err != nil {
		return Spendable{}, err
	}
	if out.After, err = f.comingAfter(spend); err != nil {
		return Spendable{}, err
	}
	if out.CardsOwed, err = f.cardsOwed(); err != nil {
		return Spendable{}, err
	}
	out.Old, err = f.oldBalances(slices.Concat(spend.Accounts, spend.OverdrawnAccounts))
	return out, err
}

func (f *facts) cardsOwed() (kernel.Total, error) {
	bals, err := f.balances(false)
	if err != nil {
		return kernel.Total{}, err
	}
	var owed []money.Money
	for _, a := range f.accounts {
		if !accountkind.Counts(a) || accountkind.Of(a, f.today) != accountkind.Cards {
			continue
		}
		bal, ok := bals[a.ID]
		if !ok {
			continue
		}
		stated, err := money.Mul(bal.Amount, a.InflowSign())
		if err != nil {
			return kernel.Total{}, err
		}
		if mine, _ := balancesheet.SideOf(a, stated); !mine {
			debt, err := money.New(stated, bal.Currency).NegChecked()
			if err != nil {
				return kernel.Total{}, err
			}
			owed = append(owed, debt)
		}
	}
	return f.sum(owed)
}

// daily is what Planning says about the days until the next income. The forecast is about the cash of the
// whole household, so there is none for one member.
func (f *facts) daily() (*saving.Daily, error) {
	if f.limited {
		return nil, nil
	}
	book, err := f.savings()
	if err != nil {
		return nil, err
	}
	ahead, err := book.Forecast(f.today.AddDate(0, 0, saving.DaysAhead))
	if err != nil {
		return nil, err
	}
	return book.Daily(ahead)
}

// comingAfter returns the bills due in the seven days after spend.Until when Left does not cover them
// or no open income arrives before the first of them.
func (f *facts) comingAfter(spend saving.ToSpend) (*ComingAfter, error) {
	book, err := f.savings()
	if err != nil {
		return nil, err
	}
	payable := book.Payable()
	upcoming, err := (safespend.Household{
		Accounts:  f.household,
		Recurring: f.recurring,
		Settled:   payable.Settled,
		Rest:      payable.Rest,
		Rates:     f.rates,
		Today:     f.today,
	}).Next()
	if err != nil {
		return nil, err
	}
	upcoming = f.billsInView(upcoming)
	if len(upcoming) == 0 {
		return nil, nil
	}
	amounts := make([]money.Money, len(upcoming))
	for i, bill := range upcoming {
		amounts[i] = bill.Amount
	}
	total, err := f.sum(amounts)
	if err != nil {
		return nil, err
	}
	first := upcoming[0]
	for _, bill := range upcoming[1:] {
		if bill.DueDate.After(first.DueDate) {
			break
		}
		if bill.Amount.Currency == first.Amount.Currency && bill.Amount.Amount > first.Amount.Amount {
			first = bill
		}
	}
	covered := total.Complete() && spend.Left.Complete() && spend.Left.Amount.Amount >= total.Amount.Amount
	incomeBefore, err := f.hasIncomeBefore(book, first.DueDate)
	if err != nil {
		return nil, err
	}
	if covered && incomeBefore {
		return nil, nil
	}
	return &ComingAfter{Total: total, Count: len(upcoming), First: billRow(first)}, nil
}

func (f *facts) hasIncomeBefore(book *saving.Book, before time.Time) (bool, error) {
	incomes, err := book.Incomes(before.AddDate(0, 0, -1))
	if err != nil {
		return false, err
	}
	if !f.limited {
		return len(incomes) > 0, nil
	}
	inView := map[string]bool{"": true}
	for _, account := range f.accounts {
		inView[account.ID] = true
	}
	for _, inc := range incomes {
		if inView[inc.AccountID] {
			return true, nil
		}
	}
	return false, nil
}

// savings reads what is saved for and what is due, once.
func (f *facts) savings() (*saving.Book, error) {
	if f.saved == nil {
		book, err := saving.ReadShared(f.r, f.now, f.household, f.all, f.recurring)
		if err != nil {
			return nil, err
		}
		f.saved = &book
		if err := kernel.Turn(f.r); err != nil {
			return nil, err
		}
	}
	return f.saved, nil
}

// toSpend is what every page says about the money there is, for the accounts and goals in view.
func (f *facts) toSpend() (saving.ToSpend, error) {
	if f.spend != nil {
		return *f.spend, nil
	}
	book, err := f.savings()
	if err != nil {
		return saving.ToSpend{}, err
	}
	var view saving.View
	if f.limited {
		view = saving.View{
			Member: true,
			Account: func(id string) bool {
				return slices.ContainsFunc(f.accounts, func(a domain.Account) bool { return a.ID == id })
			},
			Goal: func(goal domain.Goal) bool {
				return slices.ContainsFunc(f.goals, func(g domain.Goal) bool { return g.ID == goal.ID })
			},
		}
	}
	spend, err := book.ToSpend(view)
	if err == nil {
		f.spend = &spend
	}
	return spend, err
}

func (f *facts) sum(amounts []money.Money) (kernel.Total, error) {
	sum := kernel.NewSummerIn(f.rates)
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
