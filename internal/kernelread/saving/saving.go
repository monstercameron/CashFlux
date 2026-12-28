// SPDX-License-Identifier: MIT

// Package saving reads what the household saves for and what is free for it. Goals, Allocate, Home
// and Budgets call it, so that the month's part of a goal, what is free, and what is left in a month
// are the same amounts on all of them (#570, #584, #591).
package saving

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/safespend"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// usualMonths is how many whole months the usual month is made of.
const usualMonths = 3

// Book is what is saved for and what is free for it, at one moment.
type Book struct {
	// Book has the accounts, the transactions, the rates and today.
	dues.Book
	// All are all goals, in the order the household gives to them.
	All []domain.Goal
	// Waiting are the transfers that somebody decided on and still has to make.
	Waiting []domain.Earmark
	// Goals are the ones about money, worked out, in the same order. One that pays off a debt has what was
	// paid off, and nothing set aside; see safespend.Household.Saving. All has it as it is saved.
	Goals []goalplan.Goal
	// Month is the usual month, and Left what is left in it: the income less the spending and less what
	// bills paid to debts, which is no spending; see debtBills. Left is nil without a usual month, and can
	// be below zero.
	Month cashflow.TypicalMonth
	Left  *money.Money

	netted budgeting.NettedLedger
	// usual holds the transactions within the whole months of Month when Month.Known().
	usual []domain.Transaction
	// moved is what the months of Month together paid on each debt for another one: see movedBills.
	moved map[string]int64
	// balances are those of today, and leaving is what goes out of each account by the end of the month.
	balances, leaving map[string]money.Money
	free              map[string]Account
	// owed are the bills until the end of the month, and asks are the debts that goals look like.
	owed safespend.Owed
	// entered are the bills whose payment is entered for a later day.
	entered []bills.Bill
	asks    map[string]domain.Account
	// categories are the names of the categories, by id.
	categories map[string]string
}

// Account is an account that can hold money for goals.
type Account struct {
	domain.Account
	goalplan.Room
	// Free is what it can still give goals. It is never below zero, and zero when money is set aside
	// there in a currency without a rate.
	Free money.Money
}

// Read loads the book. now is the kernel's clock.
func Read(r kernel.Reader, now time.Time) (Book, error) {
	debts, err := kernelread.ReadDebts(r, now)
	if err != nil {
		return Book{}, err
	}
	return ReadFrom(r, now, debts)
}

// ReadShared is Read for a caller that loaded accounts, transactions and items already.
func ReadShared(r kernel.Reader, now time.Time, accounts []domain.Account, transactions []domain.Transaction, items []domain.Recurring) (Book, error) {
	debts, err := kernelread.ReadDebtsShared(r, now, accounts, transactions, items)
	if err != nil {
		return Book{}, err
	}
	return ReadFrom(r, now, debts)
}

// ReadFrom is Read for a caller that has the debts already.
func ReadFrom(r kernel.Reader, now time.Time, debts *kernelread.Debts) (Book, error) {
	list, err := dues.ReadFromDebts(r, now, debts)
	if err != nil {
		return Book{}, err
	}
	b := Book{Book: list, free: map[string]Account{}}
	if b.All, err = goalbook.All(r, b.Today); err != nil {
		return b, err
	}
	decided, err := kernel.List(r, kernel.Earmarks)
	if err != nil {
		return b, err
	}
	if b.Waiting, err = waiting.Open(decided, b.Accounts, b.Transactions, b.Rates, b.Today); err != nil {
		return b, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return b, err
	}
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return b, err
	}
	b.categories = make(map[string]string, len(categories))
	for _, c := range categories {
		b.categories[c.ID] = c.Name
	}
	return b, b.work(r, links, debts)
}

// With returns the book as it would be with other goals. Accounts and the usual month stay.
func (b Book) With(goals []domain.Goal) (Book, error) {
	b.All = goals
	return b, b.goals()
}

// WithContribution returns the book as if one non-debt goal's monthly contribution changed. It
// reports false when the change needs a full recompute (for example a debt payoff goal, whose
// monthly amount can affect later goals sharing the same debt, or a currency mismatch).
func (b Book) WithContribution(goalID string, monthly money.Money) (Book, bool, error) {
	i := slices.IndexFunc(b.Goals, func(g goalplan.Goal) bool { return g.ID == goalID })
	if i < 0 {
		return Book{}, false, nil
	}
	cur := b.Goals[i]
	if cur.DebtID != "" || cur.Archived || !cur.Known() || (monthly.Currency != "" && monthly.Currency != cur.TargetAmount.Currency) {
		return Book{}, false, nil
	}
	allIdx := slices.IndexFunc(b.All, func(g domain.Goal) bool { return g.ID == goalID })
	if allIdx < 0 {
		return Book{}, false, nil
	}
	raw := b.All[allIdx]
	raw.MonthlyContribution = monthly
	updated, err := goalplan.Of(raw, b.Rates, b.Today)
	if err != nil {
		return Book{}, false, err
	}
	// If the goal's reached/paused status changed (it shouldn't for MonthlyContribution alone), fall back.
	if updated.Archived != cur.Archived || updated.Paused != cur.Paused || updated.Reached() != cur.Reached() || !updated.Known() {
		return Book{}, false, nil
	}
	allCopy := slices.Clone(b.All)
	allCopy[allIdx] = raw
	goalsCopy := slices.Clone(b.Goals)
	goalsCopy[i] = updated
	b.All = allCopy
	b.Goals = goalsCopy
	return b, true, nil
}

func (b *Book) work(r kernel.Reader, links []domain.TxnLink, debts *kernelread.Debts) error {
	var err error
	b.netted = budgeting.NewNettedLedgerAsOf(b.Transactions, b.Today, links)
	if b.Month, err = cashflow.Typical(b.netted, b.Accounts, b.Rates, b.Today, usualMonths, repay.CardBills(debts.Given)); err != nil {
		return err
	}
	if b.Month.Known() {
		b.usual = b.usuallyRows()
		if b.moved, err = b.movedBills(debts.Given); err != nil {
			return err
		}
	}
	if err := kernel.Turn(r); err != nil {
		return err
	}
	if b.leaving, err = b.going(); err != nil {
		return err
	}
	if err := kernel.Turn(r); err != nil {
		return err
	}
	if b.balances, err = debts.Balances(); err != nil {
		return err
	}
	b.SetBalances(b.balances)
	b.entered = debts.Entered()
	owing := safespend.Household{Accounts: b.Accounts, Recurring: b.Items, Settled: b.Settled, Rest: b.Rest, Behind: b.Behind, Entered: b.entered, Rates: b.Rates, Today: b.Today}
	if b.owed, err = owing.Owed(); err != nil {
		return err
	}
	if b.owed.Each, err = owing.EachMonth(); err != nil {
		return err
	}
	return b.goals()
}

// saves works out goals about money in this household.
func (b Book) saves(goals []domain.Goal) ([]goalplan.Goal, error) {
	return safespend.Household{Accounts: b.Accounts, Transactions: b.Transactions, Goals: goals, Waiting: b.Waiting,
		Charges: b.Payable().Charges, Categories: b.categories, Rates: b.Rates, Today: b.Today, Balances: b.balances}.Saving(b.owed)
}

// EnteredBills are the bills whose payment is entered for a later day, each on that day.
func (b *Book) EnteredBills() []bills.Bill { return b.entered }

// goals works out what depends on the goals.
func (b *Book) goals() error {
	b.All = goalplan.Ordered(b.All)
	var err error
	if b.Goals, err = b.saves(b.All); err != nil {
		return err
	}
	if err := b.questions(); err != nil {
		return err
	}
	if b.Left, err = b.left(); err != nil {
		return err
	}
	b.free = map[string]Account{}
	for _, a := range b.Accounts {
		if !goalplan.Holds(a) {
			continue
		}
		balance := b.balances[a.ID]
		if balance.Currency == "" {
			balance = money.Zero(a.Currency)
		}
		out := Account{Account: a}
		if out.Room, err = goalplan.NewRoom(a, balance, b.leaving[a.ID], b.All, b.Rates); err != nil {
			return err
		}
		if out.Free, err = out.Room.Free(); err != nil {
			return err
		}
		b.free[a.ID] = out
	}
	return nil
}

// going adds up what the household's list of dues takes out of each account until the end of the
// month, with what is overdue, and what the transfers take that were decided on Allocate. A transfer
// that pays a debt pays the bill for it too, so that is counted once. A due in a currency without a
// rate is not known in the currency of the account; nobody can say then what is free, so it counts as
// everything there is.
func (b *Book) going() (map[string]money.Money, error) {
	all, err := b.Ahead(dateutil.MonthStart(b.Today).AddDate(0, 1, -1))
	if err != nil {
		return nil, err
	}
	out, forDebt := map[string]money.Money{}, map[[2]string]money.Money{}
	for _, a := range b.Accounts {
		out[a.ID] = money.Zero(a.Currency)
	}
	for _, due := range all {
		account, ok := b.Account(due.AccountID)
		if !ok || !due.Amount.IsNegative() {
			continue
		}
		amount, err := due.Amount.NegChecked()
		if err != nil {
			return nil, err
		}
		amount, err = b.Rates.Convert(amount, account.Currency)
		if currency.NoRate(err) {
			amount = money.New(unknown, account.Currency)
		} else if err != nil {
			return nil, err
		}
		if out[account.ID], err = out[account.ID].Add(amount); err != nil {
			return nil, err
		}
		if due.DebtID == "" {
			continue
		}
		way := [2]string{account.ID, due.DebtID}
		if forDebt[way].Currency == "" {
			forDebt[way] = money.Zero(account.Currency)
		}
		if forDebt[way], err = forDebt[way].Add(amount); err != nil {
			return nil, err
		}
	}
	decided, err := waiting.Leaving(b.Waiting, func(fromID, toID string) money.Money { return forDebt[[2]string{fromID, toID}] })
	if err != nil {
		return nil, err
	}
	for id, amount := range decided {
		so, ok := out[id]
		if !ok {
			continue // The account is gone.
		}
		if out[id], err = so.Add(amount); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// unknown is more than any account holds, and small enough that a year of dues adds up.
const unknown = int64(1) << 52

// Goal returns a goal about money by its id.
func (b Book) Goal(id string) (goalplan.Goal, bool) {
	i := slices.IndexFunc(b.Goals, func(g goalplan.Goal) bool { return g.ID == id })
	if i < 0 {
		return goalplan.Goal{}, false
	}
	return b.Goals[i], true
}

// Holder returns an account that can hold money for goals.
func (b Book) Holder(id string) (Account, bool) { a, ok := b.free[id]; return a, ok }

// Holders returns the accounts that can hold money for goals, by name.
func (b Book) Holders() []Account {
	out := make([]Account, 0, len(b.free))
	for _, a := range b.free {
		out = append(out, a)
	}
	slices.SortFunc(out, func(x, y Account) int { return cmp.Or(cmp.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID)) })
	return out
}

// FreeForGoals returns two figures for a view that are never below zero. spendable is what Home says can be spent:
// what the goals still ask for this month is taken off already. free is the same before that is taken off,
// so it is what can still be set aside for goals. It can be less than the Free of all accounts together,
// because a bill can be due that names none of them.
func (b Book) FreeForGoals(view View) (free, spendable kernel.Total, err error) {
	spend, err := b.ToSpend(view)
	if err != nil {
		return free, spendable, err
	}
	free, spendable = spend.Left, spend.Left
	if free.Amount, err = spend.Left.Amount.Add(spend.Goals.Amount); err != nil {
		return free, spendable, err
	}
	for _, total := range []*kernel.Total{&free, &spendable} {
		total.Amount.Amount = max(total.Amount.Amount, 0)
	}
	return free, spendable, nil
}

// SavedSomewhere reports whether what a goal is said to have in no account is money that somebody has:
// the goal names the account it saves in, and that is no debt. What was paid off a loan is spent.
func (b Book) SavedSomewhere(goal domain.Goal) bool {
	account, ok := b.Account(goal.AccountID)
	return ok && account.Class != domain.ClassLiability
}

// Shares gives what is left in a month to the active goals in their order, each up to its part, and
// returns what each gets, by goal and in its currency. The part of a goal for a debt is what its bills leave
// of it. known is false without a usual month.
func (b Book) Shares() (gets map[string]money.Money, known bool, err error) {
	return b.shares(goalplan.Goal.Asks)
}

// NextShares is Shares for the months after this one, in which a goal asks for more when purchases took
// money out of it this month.
func (b Book) NextShares() (gets map[string]money.Money, known bool, err error) {
	return b.shares(goalplan.Goal.Next)
}

func (b Book) shares(asks func(goalplan.Goal) *money.Money) (gets map[string]money.Money, known bool, err error) {
	gets = map[string]money.Money{}
	if b.Left == nil {
		return gets, false, nil
	}
	var active []goalplan.Goal
	var wants []int64
	for _, g := range b.Goals {
		if part := asks(g); g.Active() && part != nil {
			active, wants = append(active, g), append(wants, part.Amount)
		}
	}
	given, err := b.Sharing(active).Give(b.Left.Amount, wants)
	if err != nil {
		return nil, false, err
	}
	for i, g := range active {
		gets[g.ID] = money.New(given[i], g.TargetAmount.Currency)
	}
	return gets, true, nil
}

// Sharing says what is left each month for goals whose amounts are known.
func (b Book) Sharing(goals []goalplan.Goal) *goalplan.Left {
	if b.Left == nil {
		return nil
	}
	first := b.Left.Amount
	for _, g := range goals {
		// What was set aside this month came out of the same month. What a bill paid is not in it.
		if aside, err := b.Rates.Convert(g.Own(g.Aside), b.Rates.Base); err == nil && aside.IsPositive() {
			first -= min(aside.Amount, max(first, 0))
		}
	}
	convert := func(amount money.Money, code string) (int64, error) {
		converted, err := b.Rates.Convert(amount, code)
		return converted.Amount, err
	}
	return &goalplan.Left{First: first, Amount: b.Left.Amount,
		Value: func(i int, amount int64) (int64, error) {
			return convert(money.New(amount, goals[i].TargetAmount.Currency), b.Rates.Base)
		},
		Part: func(i int, value int64) (int64, error) {
			return convert(money.New(value, b.Rates.Base), goals[i].TargetAmount.Currency)
		}}
}
