// SPDX-License-Identifier: MIT

package transactions

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// addCounted adds what a hit counts for to a sum. What is dated later does not count yet, and an
// amount without a rate is noted as missing.
func (b *books) addCounted(sum *summer, h hit) error {
	if b.later(h.Transaction) || h.entry.Kind != counted.Spent && h.entry.Kind != counted.Income {
		return nil
	}
	if h.entry.NoRate {
		return sum.add(h.entry.Own)
	}
	return sum.add(h.entry.Value)
}

// answer says what all matches of a view come to.
func (f *filter) answer(hits []hit) (Answer, error) {
	out := Answer{From: f.days.from, To: f.days.to, Span: f.span(), Count: len(hits)}
	if len(hits) == 0 {
		out.Case = NothingListed
		return out, nil
	}
	if err := f.sum(&out, hits); err != nil {
		return Answer{}, err
	}
	var err error
	switch only := f.only(); {
	case only == AboutAccount && f.oneAccount(&out, hits, &err):
	case only == AboutBudget && f.budget.ID != "":
		out.Case = OneBudget
		out.Spent, out.Aside, err = f.b.budgetSpent(f.budget, f.days)
	case only == AboutEvent:
		out.Case = OneEvent
		err = f.oneEvent(&out, hits)
	case f.filtered():
		out.Case = pick(out, Found, FoundBoth, FoundSpent, FoundIn, FoundBack, Found)
	default:
		out.Case = pick(out, Uncounted, SpentAndIn, OnlySpent, OnlyIn, CameBack, OnlyMoved)
	}
	if err != nil {
		return Answer{}, err
	}
	f.also(&out, hits)
	return out, nil
}

// pick chooses the case for what was spent and what came in.
func pick(a Answer, nothing, both, spent, in, back, moved Case) Case {
	hasSpent, hasIn, hasBack, known := !a.Spent.Amount.IsZero(), !a.In.Amount.IsZero(), !a.Back.Amount.IsZero(), len(a.Spent.Missing) == 0
	switch {
	case hasSpent && hasIn:
		return both
	case hasSpent:
		return spent
	case hasIn && hasBack:
		if in == OnlyIn {
			return InAndBack
		}
		return FoundInBack
	case hasIn:
		if in == OnlyIn && !known {
			return OnlyInKnown
		}
		return in
	case hasBack && known:
		return back
	case hasBack && back == CameBack:
		return CameBackKnown
	case hasBack:
		return FoundBackKnown
	case !a.Moved.Amount.IsZero() && len(a.Spent.Missing) == 0 && len(a.In.Missing) == 0:
		return moved
	default:
		return nothing
	}
}

// sum adds up what the hits count for using the already-computed counted entries on each hit,
// matching lookback.Book.Flow(lookback.Period{To: b.today}) without rescanning the full ledger.
func (f *filter) sum(out *Answer, hits []hit) error {
	b := f.b
	moved := b.summer()
	var err error
	in, outSum := money.Zero(b.rates.Base), money.Zero(b.rates.Base)
	inMiss, outMiss := map[string]bool{}, map[string]bool{}
	for _, h := range hits {
		if b.later(h.Transaction) || h.entry.Kind == counted.Nothing {
			out.Uncounted++
			continue
		}
		if h.entry.Kind == counted.Moved {
			size, err := h.entry.Value.AbsChecked()
			if h.entry.NoRate {
				size, err = h.entry.Own.AbsChecked()
			}
			if err == nil {
				err = moved.add(size)
			}
			if err != nil {
				return err
			}
			continue
		}
		if h.entry.Own.IsZero() && h.entry.Value.IsZero() {
			continue
		}
		switch h.entry.Kind {
		case counted.Income:
			if h.entry.NoRate {
				inMiss[h.entry.Own.Currency] = true
				continue
			}
			if in, err = in.Add(h.entry.Value); err != nil {
				return err
			}
		case counted.Spent:
			if h.entry.NoRate {
				outMiss[h.entry.Own.Currency] = true
				continue
			}
			val, err := h.entry.Value.NegChecked()
			if err != nil {
				return err
			}
			if outSum, err = outSum.Add(val); err != nil {
				return err
			}
		}
	}
	out.Moved = moved.total()
	out.In = kernel.Total{Amount: in, Missing: slices.Sorted(maps.Keys(inMiss))}
	sum, err := outSum.NegChecked()
	if err != nil {
		return err
	}
	if err := out.spend(kernel.Total{Amount: sum, Missing: slices.Sorted(maps.Keys(outMiss))}); err != nil {
		return err
	}
	return setNet(out)
}

func setNet(out *Answer) error {
	if out.In.Amount.IsZero() || len(out.Spent.Missing) > 0 || len(out.In.Missing) > 0 {
		return nil
	}
	var (
		net money.Money
		err error
	)
	switch {
	case !out.Spent.Amount.IsZero():
		net, err = out.In.Amount.Sub(out.Spent.Amount)
	case !out.Back.Amount.IsZero():
		net, err = out.In.Amount.Add(out.Back.Amount)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	out.Net = &net
	return nil
}

// spend fills in what was spent, or came back, from a sum that is negative for spending.
func (a *Answer) spend(sum kernel.Total) error {
	a.Spent = kernel.Total{Amount: money.Zero(sum.Amount.Currency), Missing: sum.Missing}
	a.Back = a.Spent
	if sum.Amount.IsPositive() {
		a.Back.Amount = sum.Amount
		return nil
	}
	var err error
	a.Spent.Amount, err = sum.Amount.NegChecked()
	return err
}

// only returns the one record that a view is about, when nothing else but the time is filtered.
func (f *filter) only() AboutKind {
	rest := f.view
	switch {
	case len(rest.AccountIDs) == 1:
		rest.AccountIDs = nil
		if (&filter{view: rest}).filtered() {
			return ""
		}
		return AboutAccount
	case rest.BudgetID != "":
		rest.BudgetID = ""
		if (&filter{view: rest}).filtered() {
			return ""
		}
		return AboutBudget
	case rest.BillID != "":
		rest.BillID = ""
		if (&filter{view: rest}).filtered() {
			return ""
		}
		return AboutBill
	case rest.EventID != "":
		rest.EventID = ""
		if (&filter{view: rest}).filtered() {
			return ""
		}
		return AboutEvent
	}
	return ""
}

// filtered reports whether anything but the time is filtered.
func (f *filter) filtered() bool {
	v := f.view
	return v.Search != "" || v.Shop != "" || v.BankID != "" || v.Kind != "" || v.BudgetID != "" || v.EventID != "" || v.BillID != "" ||
		v.ImportID != "" || v.Elsewhere != "" || v.Side != "" || v.Flow != "" || v.State != "" || v.Source != "" || v.Min != nil || v.Max != nil ||
		len(v.AccountIDs)+len(v.CategoryIDs)+len(v.MemberIDs)+len(v.Tags) > 0
}

func (f *filter) span() Span {
	d, today := f.days, f.b.today
	switch {
	case d.from.IsZero() && d.to.IsZero():
		return Always
	case d.from.IsZero() || !d.from.Equal(dateutil.MonthStart(d.from)) || !d.to.Equal(d.from.AddDate(0, 1, -1)):
		return Between
	case d.from.Equal(dateutil.MonthStart(today)):
		return SoFar
	default:
		return OneMonth
	}
}

// oneAccount answers what an account holds and what went in and out of it. It reports false when the
// account is gone.
func (f *filter) oneAccount(out *Answer, hits []hit, failed *error) bool {
	account, ok := f.b.account[f.view.AccountIDs[0]]
	if !ok {
		return false
	}
	out.Case = OneAccount
	in, gone := money.Zero(account.Currency), money.Zero(account.Currency)
	for _, h := range hits {
		if h.AccountID != account.ID || h.OnlyCorrects() || f.b.later(h.Transaction) || !ledger.Countable(account, h.Amount) {
			continue
		}
		size, err := h.Amount.AbsChecked()
		if err == nil && f.b.arrives(h.Transaction) {
			in, err = in.Add(size)
		} else if err == nil {
			gone, err = gone.Add(size)
		}
		if err != nil {
			*failed = err
			return true
		}
	}
	// Everything here is in the currency of the account, so nothing needs a rate.
	out.In, out.Out = kernel.Total{Amount: in}, kernel.Total{Amount: gone}
	out.Spent.Missing, out.Back.Missing, out.Moved.Missing = nil, nil, nil
	all, err := f.b.txns()
	if err != nil {
		*failed = err
		return true
	}
	stored, err := ledger.BalanceThrough(account, all, f.b.today)
	if err != nil {
		*failed = err
		return true
	}
	balance := money.New(reconcile.Stated(stored.Amount, reconcile.ConventionFor(account)), account.Currency)
	switch {
	case account.IsLiability() && balance.IsPositive():
		out.Favor = true
	case account.IsLiability():
		balance, out.Owed = balance.Abs(), true
	case balance.IsNegative():
		balance, out.Overdrawn = balance.Abs(), true
	case accountkind.Of(account, f.b.today) == accountkind.Property:
		out.Worth = true
	}
	out.Balance = &balance
	return true
}

// budgetSpent returns what matching transactions count toward a budget, in the currency of its
// limit, plus the part paid from money set aside for bills spread over months (Budgets subtracts
// aside from spent).
func (b *books) budgetSpent(scope *budgetScope, within days) (kernel.Total, *money.Money, error) {
	to := scope.Limit.Currency
	if to == "" {
		to = b.rates.Base
	}
	sum, missing := money.Zero(to), map[string]bool{}
	var posted []domain.Transaction
	for _, t := range scope.ledger {
		if !scope.rows[t.ID] || !within.has(t.Date) || b.later(t) {
			continue
		}
		posted = append(posted, t)
		amount, ok, err := budgeting.ContributionChecked(scope.Budget, budgeting.WholeIn(t, b.rates, to), scope.tracks)
		if err != nil {
			return kernel.Total{}, nil, err
		}
		if !ok {
			continue
		}
		converted, err := b.rates.Convert(amount, to)
		if currency.NoRate(err) {
			missing[amount.Currency] = true
			continue
		}
		if err == nil {
			sum, err = sum.Add(converted)
		}
		if err != nil {
			return kernel.Total{}, nil, err
		}
	}
	var aside *money.Money
	if len(posted) > 0 && !within.from.IsZero() && !within.to.IsZero() && sum.Amount > 0 {
		recurrings, err := kernelread.RecurringWithRemoved(b.r)
		if err != nil {
			return kernel.Total{}, nil, err
		}
		categories, err := kernel.List(b.r, kernel.Categories)
		if err != nil {
			return kernel.Total{}, nil, err
		}
		matched, err := kernelread.SpreadMatches(b.r, b.links, recurrings)
		if err != nil {
			return kernel.Total{}, nil, err
		}
		known := budgeting.Known{Accounts: b.accounts, Categories: categories, Matched: matched}
		_, items, err := budgeting.SmoothingLandingItemsWithKnown(scope.Budget, recurrings, posted, known, within.from, within.to.AddDate(0, 0, 1), b.rates)
		if err != nil && !currency.NoRate(err) {
			return kernel.Total{}, nil, err
		}
		if err == nil {
			if paid := b.paidFromAside(scope, posted, matched.ByTxn, items, sum.Amount, to); paid > 0 {
				m := money.New(paid, to)
				aside = &m
			}
		}
	}
	return kernel.Total{Amount: sum, Missing: slices.Sorted(maps.Keys(missing))}, aside, nil
}

// paidFromAside caps each non-Freed landing item at what was actually paid for that bill in posted,
// so Transactions never claims more was paid from set-aside than the payments themselves (F5).
func (b *books) paidFromAside(scope *budgetScope, posted []domain.Transaction, byTxn map[string]bills.DueRef, items []budgeting.CommittedItem, totalSpent int64, to string) int64 {
	paidByBill := map[string]int64{}
	var matchedTotal int64
	for _, t := range posted {
		ref, ok := byTxn[t.ID]
		if !ok {
			continue
		}
		amount, ok, err := budgeting.ContributionChecked(scope.Budget, budgeting.WholeIn(t, b.rates, to), scope.tracks)
		if err != nil || !ok {
			continue
		}
		converted, err := b.rates.Convert(amount, to)
		if err != nil || converted.Amount <= 0 {
			continue
		}
		paidByBill[ref.RecurringID] += converted.Amount
		matchedTotal += converted.Amount
	}
	unmatchedPool := max(totalSpent-matchedTotal, 0)
	var out int64
	for _, item := range items {
		if item.Freed || item.Amount.Amount <= 0 {
			continue
		}
		var capAmt int64
		if paid, hasMatch := paidByBill[item.RecurringID]; hasMatch {
			capAmt = min(item.Amount.Amount, paid)
			paidByBill[item.RecurringID] = paid - capAmt
		} else {
			capAmt = min(item.Amount.Amount, unmatchedPool)
			unmatchedPool -= capAmt
		}
		out += capAmt
	}
	return min(out, totalSpent)
}

// oneEvent answers what an event cost: spending less everything that came in for it.
func (f *filter) oneEvent(out *Answer, hits []hit) error {
	sum := f.b.summer()
	for _, h := range hits {
		if err := f.b.addCounted(sum, h); err != nil {
			return err
		}
	}
	out.In = kernel.Total{Amount: money.Zero(f.b.rates.Base)}
	return out.spend(sum.total())
}

// also adds the one more thing that is most worth saying.
func (f *filter) also(out *Answer, hits []hit) {
	missing := map[string]bool{}
	for _, total := range []kernel.Total{out.Spent, out.In, out.Out, out.Moved} {
		for _, code := range total.Missing {
			missing[code] = true
		}
	}
	out.Missing = slices.Sorted(maps.Keys(missing))
	parts, left, later := 0, 0, 0
	for _, h := range hits {
		switch {
		case f.b.later(h.Transaction):
			later++
		case h.ExcludeFromReports && !h.IsBalanceCheckpoint():
			left++
		}
		if h.part {
			parts++
		}
	}
	out.Later = later
	if out.Case != OneAccount {
		out.LeftOut = left
	}
	switch {
	case len(missing) > 0:
		out.Also = AlsoNoRate
	case parts > 0:
		out.Also = AlsoParts
	case left > 0 && out.Case != OneAccount:
		out.Also, out.AlsoCount = AlsoLeftOut, left
	case later > 0:
		out.Also, out.AlsoCount = AlsoLater, later
	}
}

// balances returns what an account held after each of its transactions.
func (b *books) balances(account domain.Account) (map[string]money.Money, error) {
	held, err := ledger.Balance(account, nil)
	if err != nil {
		return nil, err
	}
	all, err := b.txns()
	if err != nil {
		return nil, err
	}
	rows := slices.DeleteFunc(slices.Clone(all), func(t domain.Transaction) bool { return t.AccountID != account.ID })
	slices.SortStableFunc(rows, func(x, y domain.Transaction) int { return newestFirst(y, x) })
	out := make(map[string]money.Money, len(rows))
	for _, t := range rows {
		if !ledger.Countable(account, t.Amount) {
			continue
		}
		if held, err = held.Add(t.Amount); err != nil {
			return nil, err
		}
		out[t.ID] = money.New(reconcile.Stated(held.Amount, reconcile.ConventionFor(account)), account.Currency)
	}
	return out, nil
}

func monthOf(t time.Time) days { return daysOf(Time{Kind: Month, From: t}, t) }
