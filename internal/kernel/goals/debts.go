// SPDX-License-Identifier: MIT

package goals

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Debt is a debt that a goal pays off, or may pay off.
type Debt struct {
	AccountID, Name string
	// Owed is what is owed now, in the currency of the debt.
	Owed money.Money
}

func (s service) AnswerDebt(ctx context.Context, goalID, accountID string, yes bool) (Freed, error) {
	var out Freed
	receipt, err := s.change(ctx, "goals.answer-debt", goalID, func(tx *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
		if err := open(goal, Money); err != nil {
			return goal, err
		}
		debt, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return goal, err
		}
		if !debt.IsLiability() {
			return goal, problem("account", ProblemNoDebt, debt.Name)
		}
		if !yes {
			if !slices.Contains(goal.NotDebts, debt.ID) {
				goal.NotDebts = append(slices.Clone(goal.NotDebts), debt.ID)
			}
			if goal.AccountID == debt.ID {
				goal.AccountID = ""
				goal.DebtStart = nil
			}
			return goal, nil
		}
		if err := notOfABill(goal); err != nil {
			return goal, err
		}
		if err := untaken(tx, debt, goal.ID, tx.Today()); err != nil {
			return goal, err
		}
		if out.Amount, err = freed(tx, goal); err != nil {
			return goal, err
		}
		goal = release(goal, tx)
		goal.AccountID = debt.ID
		if goal.DebtStart, err = debtStart(tx, tx, debt); err != nil {
			return goal, err
		}
		goal.NotDebts = slices.DeleteFunc(slices.Clone(goal.NotDebts), func(id string) bool { return id == debt.ID })
		return goal, nil
	})
	if err != nil {
		return Freed{}, err
	}
	out.Receipt = receipt
	return out, nil
}

// release makes free what is set aside for a goal, and writes down that it left.
func release(goal domain.Goal, k today) domain.Goal {
	for _, a := range goal.Allocations {
		if a.Amount.IsPositive() {
			goal = goal.RecordMove(domain.GoalMove{Kind: domain.GoalMoveOut, Day: k.Today(), AccountID: a.AccountID, Amount: a.Amount})
		}
	}
	goal.Allocations = nil
	return goal
}

func holdsAside(goal domain.Goal) bool {
	return slices.ContainsFunc(goal.Allocations, func(a domain.GoalAllocation) bool { return a.Amount.IsPositive() })
}

// debtOf returns the debt that a goal pays off.
func debtOf(r kernel.Reader, goal domain.Goal) (domain.Account, bool, error) {
	if goal.AccountID == "" {
		return domain.Account{}, false, nil
	}
	account, exists, err := kernel.Get(r, kernel.Accounts, goal.AccountID)
	if err != nil || !exists {
		return domain.Account{}, false, err
	}
	debt, pays := goalplan.DebtOf(goal, []domain.Account{account})
	return debt, pays, nil
}

// saves refuses a goal that pays off a debt where money is to be set aside.
func saves(r kernel.Reader, goal domain.Goal) error {
	debt, pays, err := debtOf(r, goal)
	if err == nil && pays {
		err = problem("goal", ProblemPaysDebt, goal.Name, debt.Name)
	}
	return err
}

// untaken refuses a debt that another goal pays off, because one payment would count for both.
func untaken(r kernel.Reader, debt domain.Account, goalID string, day time.Time) error {
	all, err := goalbook.All(r, day)
	if err != nil {
		return err
	}
	for _, other := range payers(debt, all) {
		if other.ID != goalID {
			return problem("account", ProblemDebtTaken, debt.Name, other.Name)
		}
	}
	return nil
}

// payers are the goals that pay off a debt. There is one at most, also after a goal is reopened or comes
// back, and after an account becomes a debt.
func payers(debt domain.Account, goals []domain.Goal) (out []domain.Goal) {
	for _, goal := range goals {
		if _, pays := goalplan.DebtOf(goal, []domain.Account{debt}); pays {
			out = append(out, goal)
		}
	}
	return out
}

// onePayer finds the debts that two goals pay off.
func onePayer(r kernel.Reader, _ kernel.Touched) ([]kernel.Breach, error) {
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	goals, err := kernel.List(r, kernel.Goals)
	if err != nil {
		return nil, err
	}
	var out []kernel.Breach
	for _, debt := range accounts {
		pay := payers(debt, goals)
		for i, one := range pay {
			for _, other := range pay[i+1:] {
				out = append(out, kernel.Breach{
					Problem: kernel.Problem{Field: "account", Code: RuleOnePayer, Args: []any{one.Name, other.Name, debt.Name}},
					Records: []kernel.RecordRef{kernel.RefOf(kernel.Goals, one.ID), kernel.RefOf(kernel.Goals, other.ID), kernel.RefOf(kernel.Accounts, debt.ID)},
				})
			}
		}
	}
	return out, nil
}

// paidAmount returns what was paid off on a debt goal in its own currency (or zero when no exchange
// rate exists), and leaves non-debt goals' CurrentAmount unchanged.
func paidAmount(r kernel.Reader, k today, goal domain.Goal) (money.Money, error) {
	debt, pays, err := debtOf(r, goal)
	if err != nil || !pays {
		return goal.CurrentAmount, err
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return money.Money{}, err
	}
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return money.Money{}, err
	}
	worked, err := goalplan.WithDebts([]domain.Goal{goal}, []domain.Account{debt}, nil, transactions, kernelread.Rates(household), k.Today())
	if err != nil {
		return money.Money{}, err
	}
	amount, _ := goalplan.PaidAmount(worked[0])
	return amount, nil
}

// keepsPaid writes down what was paid off for a goal that is put away: from then on the debt goes its own way.
func keepsPaid(tx *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
	amount, err := paidAmount(tx, tx, goal)
	if err != nil {
		return goal, err
	}
	goal.CurrentAmount = amount
	return goal, nil
}

// debtStart records that a goal begins now to pay off a debt, so that payments made after this count also on
// the same day.
func debtStart(r kernel.Reader, k today, debt domain.Account) (*domain.GoalDebtStart, error) {
	all, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	out := &domain.GoalDebtStart{At: k.Today()}
	for _, t := range all {
		if t.AccountID == debt.ID && dateutil.CalendarDayUTC(t.Date).Equal(out.At) {
			out.Before = append(out.Before, t.ID)
		}
	}
	return out, nil
}

// leaves writes down what a goal has that no longer pays off the debt it did. What was paid off is spent,
// so none of it is in the account that it saves in from now on.
func leaves(tx *kernel.Tx, goal, before domain.Goal) (domain.Goal, error) {
	_, did, err := debtOf(tx, before)
	if err != nil || !did || goal.AccountID == before.AccountID {
		return goal, err
	}
	if _, does, err := debtOf(tx, goal); err != nil || does {
		return goal, err
	}
	amount, err := paidAmount(tx, tx, before)
	goal.DebtStart = nil
	return parted(goal, amount), err
}

func parted(goal domain.Goal, paid money.Money) domain.Goal {
	code := goalCurrency(goal)
	if goal.AccountID != "" || paid.Currency != code {
		goal.CurrentAmount = money.Zero(code)
		return goal
	}
	goal.CurrentAmount = paid
	return goal
}

// debts returns the debt that a goal pays off and the one it looks like.
func (in look) debts(goal domain.Goal) (pays, asks *Debt, err error) {
	named := func(account domain.Account, ok bool) (*Debt, error) {
		if !ok {
			return nil, nil
		}
		owed, err := in.Owed(account)
		owed.Amount = max(owed.Amount, 0)
		return &Debt{AccountID: account.ID, Name: account.Name, Owed: owed}, err
	}
	if pays, err = named(in.Debt(goal)); err == nil {
		asks, err = named(in.AsksFor(goal))
	}
	return pays, asks, err
}

// forDebt reports whether nothing is proposed for a goal, because it pays off a debt or may do so.
func (in look) forDebt(goal domain.Goal) bool {
	_, pays := in.Debt(goal)
	_, asks := in.AsksFor(goal)
	return pays || asks
}

// payable lists the debts that a goal can pay off.
func (in look) payable() []Choice {
	var out []Choice
	for _, a := range in.Accounts {
		if a.IsLiability() && !a.Archived && a.Type != domain.TypeUtilities {
			out = append(out, Choice{ID: a.ID, Name: a.Name})
		}
	}
	return byName(out)
}

// saved returns a goal as it is saved. What Goal says of one that pays off a debt is worked out.
func (in look) saved(id string) (domain.Goal, bool) {
	i := slices.IndexFunc(in.All, func(g domain.Goal) bool { return g.ID == id })
	if i < 0 {
		return domain.Goal{}, false
	}
	return in.All[i], true
}

// payments are the entries of a goal that pays off a debt, latest first. goal is the one that was worked
// out from the debt.
func (in look) payments(goal domain.Goal) []Entry {
	payees := map[string]string{}
	for _, t := range in.Transactions {
		if t.AccountID == goal.AccountID {
			payees[t.ID] = cmp.Or(t.Payee, t.Desc)
		}
	}
	name := in.accountName(goal.AccountID)
	out := make([]Entry, 0, len(goal.Contributions))
	for _, c := range goal.Contributions {
		entry := Entry{ID: idOf(c), Kind: EntryPaid, Day: dateutil.CalendarDayUTC(c.At), Account: name, Amount: c.Amount}
		switch {
		case c.Opening || !strings.HasPrefix(c.ID, goalplan.PaidOff):
			entry.Kind = EntryBefore
		case c.Amount.IsNegative():
			entry.Kind = EntryOwed
		}
		entry.Payee = payees[strings.TrimPrefix(c.ID, goalplan.PaidOff)]
		out = append(out, entry)
	}
	slices.Reverse(out)
	slices.SortStableFunc(out, func(a, b Entry) int { return b.Day.Compare(a.Day) })
	return out[:min(len(out), mostEntries)]
}
