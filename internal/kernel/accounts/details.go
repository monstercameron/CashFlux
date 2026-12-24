// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountflow"
	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// soonest is how many coming payments of an account are listed.
const soonest = 3

// Details is everything to know about one account. Amounts of a debt are what is owed, so they are
// positive, and going up is owing more.
type Details struct {
	Row
	// Debt is set when the account is money owed.
	Debt bool
	Form Form
	// Concerns are what needs attention in this account, worst first.
	Concerns []Concern

	Archived bool
	// CanMatch, CanTransfer and CanRemove say what the person can do besides editing, for which
	// there is Form.CanEdit.
	CanMatch    bool
	CanTransfer bool
	CanRemove   bool
	// Mine and Everyones say whether new transactions of the person and of the household start on
	// this account.
	Mine      bool
	Everyones bool

	// Past is the balance at the end of each day up to today, the last one. Ahead starts today and
	// is what is expected of a cash account, or empty when nothing is known.
	Past  []DayBalance
	Ahead []DayBalance
	// Low is the lowest day ahead, or nil when the balance never goes below that of today.
	Low *LowPoint
	// In and Out are the money that came in and went out this month, without transfers. For
	// property and investments Change is what they gained since the end of last month, nil when their
	// records began later.
	In     money.Money
	Out    money.Money
	Change *money.Money
	// LimitUsed is how much of the credit limit is used, in percent, or nil without a limit.
	LimitUsed *int
	// Matched is the day through which the account was matched with statements, or zero.
	Matched time.Time
	// Soon are the next payments of a cash account.
	Soon []Coming
	// Aside is what is set aside in the account.
	Aside     []Aside
	Documents []DocumentRow
}

// DayBalance is a balance at the end of a day.
type DayBalance struct {
	Day    time.Time
	Amount money.Money
}

// LowPoint is the lowest balance ahead. Cause is the largest payment of that day, if it has a name.
type LowPoint struct {
	DayBalance
	Cause string
}

// Coming is money that is expected to come in, or to go out when it is negative.
type Coming struct {
	Name   string
	Day    time.Time
	Amount money.Money
}

// Aside is money set aside in an account for a goal, or for the purpose in Name when there is no
// GoalID.
type Aside struct {
	GoalID string
	Name   string
	Amount money.Money
}

func (s service) Details(ctx context.Context, accountID string, days int) (Details, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Details, error) {
		account, err := kernel.Require(r, kernel.Accounts, accountID)
		if err != nil {
			return Details{}, err
		}
		b, err := readBooks(r, s.k.Now())
		if err != nil {
			return Details{}, err
		}
		out, err := b.details(account, days)
		if err != nil {
			return Details{}, err
		}
		if out.Form, err = form(r, accountID, s.k.Allows(kernel.EditRecords)); err != nil {
			return Details{}, err
		}
		free := out.Form.CanEdit && !account.Archived
		out.CanMatch = free && account.Type.IsReconcilable() && !account.Type.IsValuation()
		out.CanTransfer = free && transfer.CanReceive(account) && b.canTransfer()
		out.CanRemove = out.Form.CanEdit && !used(b.transactions, accountID)
		for _, m := range b.members {
			if m.ID == s.k.Actor().MemberID {
				out.Mine = m.Prefs.DefaultAccountID == accountID
			}
		}
		return out, nil
	})
}

func (b *books) details(account domain.Account, days int) (Details, error) {
	out := Details{Archived: account.Archived, Debt: account.IsLiability()}
	var err error
	if !account.Archived {
		if out.Concerns, err = b.concerns([]domain.Account{account}); err != nil {
			return Details{}, err
		}
	}
	out.Row = b.rows([]domain.Account{account}, out.Concerns)[0]
	if out.Debt {
		out.Row = owed(out.Row)
	}
	settings, err := kernel.Settings(b.r)
	if err != nil {
		return Details{}, err
	}
	out.Everyones = settings.DefaultAccountID == account.ID
	if through, ok := reconcile.Through(account.Reconciliations); ok {
		out.Matched = through
	}
	// Filter transactions once for this account so course and month avoid rescanning the full ledger.
	var own []domain.Transaction
	for _, t := range b.transactions {
		if t.AccountID == account.ID {
			own = append(own, t)
		}
	}
	if out.Row.Amount != nil {
		if err := b.course(account, own, days, &out); err != nil {
			return Details{}, err
		}
	}
	if limit := account.CreditLimit; out.Debt && out.Row.Amount != nil && limit.Currency == account.Currency {
		if percent, ok := ledger.Utilization(max(0, out.Row.Amount.Amount), limit.Amount); ok {
			out.LimitUsed = &percent
		}
	}
	b.month(account, own, &out)
	out.Aside = b.aside(account)
	out.Documents, err = documentRows(b.r, account)
	return out, err
}

// course fills in how the balance came about and where it goes.
func (b *books) course(account domain.Account, own []domain.Transaction, days int, out *Details) error {
	history := accountview.PrepareHistory(account, own)
	if days <= 0 {
		days = 1
		for _, t := range own {
			if !t.Date.After(b.today) {
				days = max(days, dateutil.DaysBetween(t.Date, b.today)+1)
			}
		}
	}
	if !history.Overflowed() {
		began := ledger.Begins([]domain.Account{account}, own, b.now)
		days = min(days, dateutil.DaysBetween(began, b.today)+1)
		for i, minor := range history.Series(b.today, days) {
			out.Past = append(out.Past, DayBalance{Day: b.today.AddDate(0, 0, i+1-days), Amount: b.listed(account, minor)})
		}
	}
	if !transfer.CanSend(account) {
		return nil
	}
	expected, known, err := b.ahead(account, expectDays)
	if err != nil || !known {
		return err
	}
	for _, day := range expected.Days {
		out.Ahead = append(out.Ahead, DayBalance(day))
	}
	if start, err := expected.Low.Amount.Cmp(expected.Days[0].Amount); err != nil {
		return err
	} else if start < 0 {
		out.Low = &LowPoint{DayBalance: DayBalance(expected.Low), Cause: expected.Largest(expected.Low.Day)}
	}
	for _, d := range expected.Events[:min(soonest, len(expected.Events))] {
		coming := Coming{Name: d.Name, Day: d.Day, Amount: d.Amount}
		if d.Value != nil {
			coming.Amount = *d.Value
		}
		out.Soon = append(out.Soon, coming)
	}
	return nil
}

// month fills in what happened since the end of last month.
func (b *books) month(account domain.Account, own []domain.Transaction, out *Details) {
	out.In, out.Out = money.Zero(account.Currency), money.Zero(account.Currency)
	first := dateutil.MonthStart(b.today)
	flow, err := accountflow.PeriodFlowChecked(account, own, first, b.today.AddDate(0, 0, 1))
	if err == nil {
		out.In, out.Out = flow.In, flow.Out
		if account.InflowSign() < 0 {
			out.In, out.Out = flow.Out, flow.In
		}
	}
	if !account.Type.IsValuation() && out.Kind != accountkind.Invested {
		return
	}
	if ledger.Begins([]domain.Account{account}, own, b.now).After(first) {
		return // nobody knows what it was worth when the month began
	}
	before, err := ledger.BalanceThrough(account, own, first.AddDate(0, 0, -1))
	if err != nil || out.Row.Amount == nil {
		return
	}
	if change, err := out.Row.Amount.Sub(b.listed(account, before.Amount)); err == nil {
		out.Change = &change
	}
}

// aside lists what is set aside in an account. Amounts in another currency are left as they are when
// there is no rate.
func (b *books) aside(account domain.Account) []Aside {
	here := func(amount money.Money) money.Money {
		if converted, err := b.rates.Convert(amount, account.Currency); err == nil {
			return converted
		}
		return amount
	}
	var out []Aside
	for _, goal := range b.goals {
		for _, a := range goal.Allocations {
			if a.AccountID == account.ID && !a.Amount.IsZero() && !goal.Archived {
				out = append(out, Aside{GoalID: goal.ID, Name: goal.Name, Amount: here(a.Amount)})
			}
		}
	}
	for _, e := range b.earmarks {
		if e.DestinationID != account.ID || e.Amount.IsZero() {
			continue
		}
		amount := e.Amount
		if amount.Currency == "" {
			amount.Currency = e.Currency
		}
		out = append(out, Aside{Name: e.Note, Amount: here(amount)})
	}
	return out
}
