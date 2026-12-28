// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"errors"
	"slices"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/neededrates"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/taskrecur"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// needOrder is the order of needs of the same level.
var needOrder = []NeedKind{
	NeedOverdrawn, NeedShort, NeedBillLate, NeedOverLimit, NeedOver, NeedTaskLate, NeedBill, NeedIncome, NeedNear, NeedTaskDue, NeedTask,
	NeedRate, NeedBalances, NeedStatement, NeedImport, NeedReview, NeedCopies,
}

// needs lists everything that deserves a look, worst first. Money below zero, now or within the days in which a
// bill is worth a look, cards over their limit and missing exchange rates are always part of it; the rest can be
// switched off. When something cannot be read, the
// error says so and the list holds everything else.
func (f *facts) needs(o NeedOptions) ([]Need, error) {
	var out []Need
	var failed error
	for _, source := range []struct {
		on   bool
		list func() ([]Need, error)
	}{
		{true, f.overdrawn},
		{true, func() ([]Need, error) { return f.shortSoon(o.BillDays) }},
		{true, f.overLimit},
		{true, f.rateNeeds},
		{o.Bills, func() ([]Need, error) { return f.billNeeds(o.BillDays) }},
		{o.Bills, f.incomeNeed},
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

// overdrawn lists the accounts in view that are below zero, the one that lacks the most first.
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
	slices.SortStableFunc(out, func(a, b Need) int { return f.rates.LargerFirst(a.Amount, b.Amount) })
	return out, nil
}

// shortSoon lists the accounts in view that hold cash and will be below zero within some days, as Accounts and Bills
// expect it: the household can have enough and the money lie in another account. A bill that the account cannot pay
// is as bad as one that is late, so it stands before budgets that are over, as on those pages.
func (f *facts) shortSoon(days int) ([]Need, error) {
	book, err := f.savings()
	if err != nil {
		return nil, err
	}
	var out []Need
	for _, account := range f.accounts {
		if !transfer.CanSend(account) {
			continue
		}
		short, ok, err := book.RunsShort(account.ID, f.today.AddDate(0, 0, days))
		if errors.Is(err, money.ErrOverflow) {
			continue // A balance that grows beyond counting does not run short.
		}
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		out = append(out, Need{Kind: NeedShort, Level: Wrong, RecordID: account.ID, Name: account.Name, Amount: short.Amount, Day: short.Day})
	}
	return out, nil
}

// overLimit lists the cards in view that owe more than their limit, the one that is furthest over it first.
func (f *facts) overLimit() ([]Need, error) {
	balances, err := f.balances(false)
	if err != nil {
		return nil, err
	}
	var out []Need
	for _, account := range f.accounts {
		stated := balances[account.ID]
		stated.Amount = reconcile.Stated(stated.Amount, reconcile.ConventionFor(account))
		if by, over := accountkind.OverLimit(account, stated, f.today); over {
			out = append(out, Need{Kind: NeedOverLimit, Level: Wrong, RecordID: account.ID, Name: account.Name, Amount: by})
		}
	}
	slices.SortStableFunc(out, func(a, b Need) int { return f.rates.LargerFirst(a.Amount, b.Amount) })
	return out, nil
}

// rateNeeds lists the currencies that keep something out of the figures on the page, by the rule that the
// alerts and the page of exchange rates follow too.
func (f *facts) rateNeeds() ([]Need, error) {
	spend, err := f.toSpend()
	if err != nil {
		return nil, err
	}
	flow, err := f.flow(dateutil.AddMonths(f.start, 1-cashFlowMonths), f.end)
	if err != nil {
		return nil, err
	}
	book, err := f.savings()
	if err != nil {
		return nil, err
	}
	mine := make(map[string]bool, len(f.goals))
	for _, goal := range f.goals {
		mine[goal.ID] = true
	}
	missing, err := neededrates.Figures{
		Accounts: f.accounts, Goals: slices.DeleteFunc(slices.Clone(book.Goals), func(g goalplan.Goal) bool { return !mine[g.ID] }),
		Budgets: f.budgetsWithoutRate(), Spend: spend.Left.Missing, Flow: flow.Net.Missing,
	}.Missing(f.all, f.rates, f.today)
	if err != nil {
		return nil, err
	}
	var out []Need
	for _, code := range missing {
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

// incomeNeed is the income of the accounts in view that has not come in, as one need. Nothing went wrong that somebody
// has to repair: it asks whether the money came.
func (f *facts) incomeNeed() ([]Need, error) {
	book, err := f.savings()
	if err != nil {
		return nil, err
	}
	absent, err := book.Absent()
	if err != nil {
		return nil, err
	}
	view := bills.ViewOf(f.household, f.recurring, f.inView())
	absent = slices.DeleteFunc(absent, func(d dues.Due) bool { return !view.Item(d.ItemID) })
	switch len(absent) {
	case 0:
		return nil, nil
	case 1:
		d := absent[0]
		return []Need{{Kind: NeedIncome, Level: Now, RecordID: d.ItemID, Name: d.Name, Amount: d.Amount, Day: d.Day, Count: 1}}, nil
	}
	need := Need{Kind: NeedIncome, Level: Now, Count: len(absent)}
	total, _, err := book.Sums(absent)
	if total.Complete() {
		need.Amount = total.Amount
	}
	return []Need{need}, err
}

// budgetNeeds lists the spending budgets that are used up, or nearly.
func (f *facts) budgetNeeds() ([]Need, error) {
	statuses, _ := f.budgetStatuses(f.today, f.end)
	budgeting.SortViewStatuses(statuses, nil, f.rates)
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
		draft, err := kernelread.StatementForm(f.r, account)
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
