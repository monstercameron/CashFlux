// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/taskrecur"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// needOrder is the order of needs of the same level.
var needOrder = []NeedKind{
	NeedOverdrawn, NeedBillLate, NeedOver, NeedTaskLate, NeedBill, NeedNear, NeedTaskDue, NeedTask,
	NeedRate, NeedBalances, NeedStatement, NeedImport, NeedReview, NeedCopies,
}

// needs lists everything that deserves a look, worst first. Money below zero and missing exchange
// rates are always part of it; the rest can be switched off. When something cannot be read, the
// error says so and the list holds everything else.
func (f *facts) needs(o NeedOptions) ([]Need, error) {
	var out []Need
	var failed error
	for _, source := range []struct {
		on   bool
		list func() ([]Need, error)
	}{
		{true, f.overdrawn},
		{true, f.rateNeeds},
		{o.Bills, func() ([]Need, error) { return f.billNeeds(o.BillDays) }},
		{o.Budgets, f.budgetNeeds},
		{o.Tasks, f.taskNeeds},
		{o.Balances, f.balanceNeeds},
		{o.Unfinished, f.unfinished},
	} {
		if source.on {
			if err := kernel.Turn(f.r); err != nil {
				return nil, err
			}
			found, err := source.list()
			out, failed = append(out, found...), errors.Join(failed, err)
		}
	}
	slices.SortStableFunc(out, func(a, b Need) int {
		return cmp.Or(
			cmp.Compare(a.Level, b.Level),
			cmp.Compare(slices.Index(needOrder, a.Kind), slices.Index(needOrder, b.Kind)),
			a.Day.Compare(b.Day),
		)
	})
	return out, failed
}

// overdrawn lists the accounts in view that are below zero.
func (f *facts) overdrawn() ([]Need, error) {
	balances, err := f.balances(false)
	if err != nil {
		return nil, err
	}
	var out []Need
	for _, account := range f.accounts {
		if account.IsLiability() {
			continue
		}
		balance := balances[account.ID]
		if !balance.IsNegative() {
			continue
		}
		if balance, err = balance.NegChecked(); err != nil {
			return nil, err
		}
		out = append(out, Need{Kind: NeedOverdrawn, Level: Wrong, RecordID: account.ID, Name: account.Name, Amount: balance})
	}
	return out, nil
}

// rateNeeds lists the currencies that keep something out of the figures on the page.
func (f *facts) rateNeeds() ([]Need, error) {
	worth, err := balancesheet.MissingThrough(f.accounts, f.all, f.today, f.rates)
	if err != nil {
		return nil, err
	}
	missing := map[string]bool{}
	for _, code := range slices.Concat(worth.Net, f.budgetsWithoutRate()) {
		missing[code] = true
	}
	for _, goal := range f.goals {
		if !goal.IsFinancial() || goal.Archived {
			continue
		}
		// Within one currency a goal needs no rate. What it asks for each month is in f.toSpend.
		parts := []money.Money{goal.TargetAmount, goal.CurrentAmount}
		for _, a := range goal.Allocations {
			parts = append(parts, a.Amount)
		}
		for _, part := range parts {
			if !part.IsZero() && part.Currency != goal.TargetAmount.Currency {
				missing[part.Currency], missing[goal.TargetAmount.Currency] = true, true
			}
		}
	}
	if spend, err := f.toSpend(); err != nil {
		return nil, err
	} else {
		for _, code := range spend.Left.Missing {
			missing[code] = true
		}
	}
	flow, err := f.flow(dateutil.AddMonths(f.start, 1-cashFlowMonths), f.end)
	if err != nil {
		return nil, err
	}
	for _, code := range flow.Net.Missing {
		missing[code] = true
	}
	maps.DeleteFunc(missing, func(code string, _ bool) bool { return code == "" || f.rates.Has(code) })
	var out []Need
	for _, code := range slices.Sorted(maps.Keys(missing)) {
		out = append(out, Need{Kind: NeedRate, Level: Soon, Name: code})
	}
	return out, nil
}

// billNeeds lists late bills and the next payment of every bill that is due within some days.
func (f *facts) billNeeds(days int) ([]Need, error) {
	due, err := f.outstanding(f.today.AddDate(0, 0, days))
	if err != nil {
		return nil, err
	}
	var out []Need
	listed := map[string]bool{}
	for _, bill := range due {
		need := Need{Kind: NeedBill, Level: Soon, RecordID: bill.ID, Name: bill.Name, Amount: bill.Amount, Day: bill.Due}
		switch {
		case listed[bill.ID], bill.waiting: // Nobody has to act yet, and its money is held back.
			continue
		case bill.Days < 0:
			need.Kind, need.Level, need.Missed = NeedBillLate, Wrong, bill.missed
		case bill.Days <= 1 && bill.byHand:
			need.Level = Now
		}
		listed[bill.ID] = true
		out = append(out, need)
	}
	return out, nil
}

// budgetNeeds lists the spending budgets that are used up, or nearly.
func (f *facts) budgetNeeds() ([]Need, error) {
	statuses, _ := f.budgetStatuses(f.today, f.end)
	budgeting.SortViewStatuses(statuses, nil)
	var out []Need
	for _, status := range statuses {
		if status.Budget.IsSaving() || status.State != budgeting.StateOver && status.State != budgeting.StateNear {
			continue
		}
		row, err := budgetRow(status)
		if err != nil {
			return nil, err
		}
		left := dateutil.DaysBetween(f.today, status.End)
		need := Need{Kind: NeedOver, Level: Wrong, RecordID: row.ID, Name: row.Name, Amount: row.Lacking, DaysLeft: left - 1}
		if row.Lacking.IsZero() {
			need.Kind, need.Level, need.DaysLeft = NeedNear, Soon, left
			if need.Amount, err = status.Limit.Sub(status.Spent); err != nil {
				return nil, err
			}
		}
		out = append(out, need)
	}
	return out, nil
}

// taskNeeds lists to-dos that are late, near their day, or important.
func (f *facts) taskNeeds() ([]Need, error) {
	byID := map[string]domain.Task{}
	for _, task := range f.tasks {
		byID[task.ID] = task
	}
	var out []Need
	for _, task := range f.openTasks() {
		need := Need{Level: Soon, RecordID: task.ID, Name: task.Title, Day: task.Due, Household: true}
		switch {
		case task.Late:
			need.Kind, need.Level = NeedTaskLate, Wrong
		case taskrecur.ReminderDue(byID[task.ID], f.now):
			need.Kind = NeedTaskDue
		case task.Important:
			need.Kind = NeedTask
		default:
			continue
		}
		out = append(out, need)
	}
	return out, nil
}

func (f *facts) balanceNeeds() ([]Need, error) {
	old, err := f.oldBalances(f.accounts)
	if err != nil || len(old) == 0 {
		return nil, err
	}
	return []Need{{Kind: NeedBalances, Level: Soon, Count: len(old)}}, nil
}

// unfinished lists work that waits: statements, an import, transactions to review and likely copies.
func (f *facts) unfinished() ([]Need, error) {
	var out []Need
	for _, account := range f.accounts {
		draft, _, err := kernel.Value(f.r, kernel.Values, reconcile.DraftKey(account.ID))
		if err != nil {
			return nil, err
		}
		if draft != "" {
			out = append(out, Need{Kind: NeedStatement, Level: Soon, RecordID: account.ID, Name: account.Name})
		}
	}
	raw, _, err := kernel.Value(f.r, kernel.Values, keyImport)
	if err != nil {
		return nil, err
	}
	if rows, err := strconv.Atoi(raw); err == nil && rows > 0 {
		out = append(out, Need{Kind: NeedImport, Level: Soon, Count: rows})
	}
	resolutions, err := storedIn[reviewqueue.Resolutions](f.r, kernel.SettingValues, keyReviews)
	if err != nil {
		return nil, err
	}
	if waiting := f.waiting(resolutions); waiting > 0 {
		out = append(out, Need{Kind: NeedReview, Level: Soon, Count: waiting})
	}
	if f.limited {
		return out, nil
	}
	if err := kernel.Turn(f.r); err != nil {
		return nil, err
	}
	copies, err := kernelread.KeptCopies(f.r)
	if err != nil {
		return nil, err
	}
	copies = slices.DeleteFunc(kernelread.Open(copies), func(c dedupe.Copies) bool { return !c.Likely })
	if len(copies) > 0 {
		out = append(out, Need{Kind: NeedCopies, Level: Soon, Count: len(copies)})
	}
	return out, nil
}

// waiting counts what Review of Transactions lists for the accounts in view.
func (f *facts) waiting(asides reviewqueue.Resolutions) int {
	exists := make(map[string]bool, len(f.categories))
	for _, c := range f.categories {
		exists[c.ID] = true
	}
	orphans := transferpair.Orphans(f.all, transferpair.NewSides(f.all, f.rates, f.household...), f.household)
	waits := kernelread.Waiting{Exists: func(id string) bool { return exists[id] }, Orphans: orphans, Asides: asides, Now: f.now}
	n := 0
	for _, t := range f.transactions {
		if waits.Has(t) {
			n++
		}
	}
	return n
}
