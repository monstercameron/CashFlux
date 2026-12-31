// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/recurringview"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		b, items, err := s.register(r, view)
		if err != nil {
			return Page{}, err
		}
		if err := kernel.Turn(r); err != nil {
			return Page{}, err
		}
		canEdit := s.k.Allows(kernel.EditRecords)
		page := Page{Today: b.Today, Base: b.base(), CanEdit: canEdit, CanTransfer: canEdit && b.canTransfer(), Items: items, CanSearch: len(items) >= searchFrom,
			ToPost: b.unbooked.toPost()}
		if err := b.addUp(&page); err != nil {
			return Page{}, err
		}
		loads := []func() error{
			func() error { return b.coming(r, &page) },
		}
		if !view.SkipGroups {
			loads = append(loads, func() (err error) { page.Groups, err = b.groups(page.Items); return err })
		}
		if !view.SkipAgenda {
			loads = append(loads, func() (err error) { page.Agenda, err = b.agenda(); return err })
		}
		if !view.SkipReview {
			loads = append(loads, func() (err error) { page.Review, err = b.review(r); return err })
		}
		for _, load := range loads {
			if err := kernel.Turn(r); err != nil {
				return Page{}, err
			}
			if err := load(); err != nil {
				return Page{}, err
			}
		}
		page.Empty = len(items) == 0 && len(page.Forecast.Events)+len(page.Forecast.OutsideCash) == 0
		preferences, err := kernelread.Preferences(r)
		page.WeekStart = preferences.WeekStartWeekday()
		return page, err
	})
}

// canTransfer reports whether the household has at least two active accounts that can move money.
func (b records) canTransfer() bool {
	usable := 0
	for _, a := range b.Accounts {
		if !a.Archived && transfer.CanReceive(a) {
			usable++
		}
	}
	return usable > 1
}

// register loads the records and describes the items.
func (s service) register(r kernel.Reader, view View) (register, []Item, error) {
	known, err := s.read(r)
	if err != nil {
		return register{}, nil, err
	}
	if err := kernel.Turn(r); err != nil {
		return register{}, nil, err
	}
	b := register{records: known, view: view, items: map[string]Item{}}
	items, err := b.list(r)
	for _, item := range items {
		b.items[item.ID] = item
	}
	return b, items, err
}

// coming fills in what is ahead: the forecast and what a page says about it.
func (b register) coming(r kernel.Reader, page *Page) error {
	until, err := b.CycleEnd()
	if err != nil {
		return err
	}
	f, err := b.Book.Forecast(until)
	if err != nil {
		return err
	}
	if err := kernel.Turn(r); err != nil {
		return err
	}
	if page.Forecast, err = b.shown(f); err != nil {
		return err
	}
	for _, d := range slices.Concat(page.Forecast.Events, page.Forecast.OutsideCash) {
		if d.State == Overdue {
			page.Overdue = append(page.Overdue, d)
		}
	}
	if err := b.absent(page); err != nil {
		return err
	}
	if page.Opening, err = b.opening(f); err != nil {
		return err
	}
	if page.Ahead, err = b.stretches(f); err != nil {
		return err
	}
	if err := kernel.Turn(r); err != nil {
		return err
	}
	page.Needs, err = b.needs(r)
	if err != nil {
		return err
	}
	if page.Opening.Case != CaseRunsOut && page.Opening.Case != CaseNoCash {
		for _, n := range page.Needs {
			if n.Kind == AccountShort || n.Kind == AccountOverdrawn {
				page.Opening.ShortAccount = n.Name
				page.Opening.ShortAccountAmount = n.Amount.Amount
				page.Opening.ShortAccountDay = n.Day
				break
			}
		}
	}
	return nil
}

// absent fills in the income that has not come in. Like Needs it is about the whole household, whatever the filters.
func (b register) absent(page *Page) error {
	gone, err := b.Absent()
	if err != nil {
		return err
	}
	for _, d := range gone {
		row, err := b.row(d)
		if err != nil {
			return err
		}
		page.Absent = append(page.Absent, row)
	}
	page.AbsentTotal, _, err = b.Sums(gone)
	return err
}

// list describes every item, the soonest due first, and the minimum payments that no item covers.
func (b records) list(r kernel.Reader) ([]Item, error) {
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	budgets, err := kernelread.HeldBudgets(r)
	if err != nil {
		return nil, err
	}
	confirmed, err := confirmedNames(r)
	if err != nil {
		return nil, err
	}
	risen, err := b.risen(b.names())
	if err != nil {
		return nil, err
	}
	formulas := map[string]string{}
	for _, name := range engineenv.RecurringVarBases(b.Items) {
		formulas[name.Recurring.ID] = name.Prefix
	}
	debts := b.DebtAnchors()
	accountNames, categoryNames := map[string]string{}, map[string]string{}
	for _, a := range b.Accounts {
		accountNames[a.ID] = a.Name
	}
	for _, c := range categories {
		categoryNames[c.ID] = c.Name
	}
	out := make([]Item, 0, len(b.Items))
	for _, item := range b.Items {
		next, err := b.next(item)
		if err != nil {
			return nil, err
		}
		name := subscriptions.ConfirmKey(item.Label)
		line := Item{ID: item.ID, Name: item.Label, Amount: item.Amount, Cadence: item.Cadence, NextDue: next,
			Risen: risen[name], AccountID: item.AccountID, Account: accountNames[item.AccountID],
			CategoryID: item.CategoryID, Category: categoryNames[item.CategoryID],
			DebtID: debts[item.ID], Debt: accountNames[debts[item.ID]], Provider: item.Provider,
			Paused: item.Paused, PostsItself: item.Autopost, PaidByBiller: item.Autopay, SetAside: item.Smooths(),
			CancelledOn: item.CancelledOn, FormulaName: formulas[item.ID]}
		if err := b.wait(&line, item, accountNames); err != nil {
			return nil, err
		}
		for _, budget := range budgeting.BudgetsOfBill(item, b.Accounts, categories, budgets) {
			line.Budgets = append(line.Budgets, Choice{ID: budget.ID, Name: budget.Name})
		}
		switch {
		case !item.Amount.IsNegative():
			line.Kind = Income
		case line.DebtID != "":
			line.Kind = DebtPayment
		case dues.IsSubscription(item, line.Category, debts, confirmed):
			line.Kind = Subscription
		default:
			line.Kind = Commitment
		}
		if line.Month, line.Year, err = b.Worth(item.Amount, item.Cadence); err != nil {
			return nil, err
		}
		out = append(out, line)
	}
	minimums, err := b.minimums()
	if err != nil {
		return nil, err
	}
	out = append(out, minimums...)
	slices.SortStableFunc(out, func(a, b Item) int {
		if none := a.NextDue.IsZero(); none != b.NextDue.IsZero() {
			if none {
				return 1
			}
			return -1
		}
		return cmp.Or(a.NextDue.Compare(b.NextDue), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out, nil
}

// names are those by which charges are compared, of all items.
func (b records) names() map[string]bool {
	out := make(map[string]bool, len(b.Items))
	for _, item := range b.Items {
		out[subscriptions.ConfirmKey(item.Label)] = true
	}
	return out
}

// wait says on a line why its item waits, which has no due date then.
func (b records) wait(line *Item, item domain.Recurring, accountNames map[string]string) (err error) {
	if line.Waits, err = b.Waits(item); err != nil {
		return err
	}
	if line.Waits != "" {
		line.NextDue = time.Time{}
	}
	if line.Waits == WaitsArchived {
		line.DebtID, line.Debt = item.PaysAccountID, accountNames[item.PaysAccountID]
	}
	return nil
}

// minimums describes the minimum payments of debts that no item pays, so that what goes out by month
// has what the forecast counts.
func (b records) minimums() ([]Item, error) {
	list, err := b.Minimums()
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, d := range list {
		debt, _ := b.Account(d.DebtID)
		line := Item{ID: d.DebtID, Name: d.Name, Kind: DebtPayment, Amount: d.Amount, Cadence: domain.CadenceMonthly, NextDue: d.Day,
			DebtID: d.DebtID, Debt: debt.Name, PaidByBiller: d.PaidByBiller, Minimum: true}
		if line.Month, line.Year, err = b.Worth(d.Amount, line.Cadence); err != nil {
			return nil, err
		}
		out = append(out, line)
	}
	return out, nil
}

// addUp fills in the totals and each item's share of them. What is paused or was cancelled counts
// nowhere.
func (b records) addUp(page *Page) error {
	var err error
	if page.In, page.Out, err = b.Regular(); err != nil {
		return err
	}
	kinds, counts := map[Kind]*sums{}, map[Kind]int{}
	for _, item := range page.Items {
		if !item.counts() {
			continue
		}
		if kinds[item.Kind] == nil {
			kinds[item.Kind] = b.sums()
		}
		counts[item.Kind]++
		if err := kinds[item.Kind].add(item); err != nil {
			return err
		}
	}
	for _, kind := range []Kind{Income, DebtPayment, Subscription, Commitment} {
		if kinds[kind] != nil {
			reg, err := kinds[kind].regular()
			if err != nil {
				return err
			}
			page.Kinds = append(page.Kinds, KindTotal{Kind: kind, Count: counts[kind], Regular: reg})
		}
	}
	for i, item := range page.Items {
		if !item.counts() || item.Year == nil {
			continue
		}
		whole := page.Out.Year
		if item.Kind == Income {
			whole = page.In.Year
		}
		if len(whole.Missing) > 0 {
			continue
		}
		if page.Items[i].Percent, err = recurringview.Percent(item.Year.Amount, whole.Amount.Amount); err != nil {
			return err
		}
	}
	return nil
}

// dearerMonths is how long a price counts as higher than before, from its first charge on (#766).
const dearerMonths = 12

// risen returns by how many percent the last price change raised a charge, by name, while that is less
// than dearerMonths ago. It looks at the charges with these names only, each a subscriptions.ConfirmKey.
// What was entered for a later day has not been charged yet.
func (b records) risen(names map[string]bool) (map[string]int, error) {
	if len(names) == 0 {
		return map[string]int{}, nil
	}
	var failed error
	matched := make(map[string]bool, 64)
	rated := picked(b.Transactions, func(t *domain.Transaction) bool {
		if failed != nil || !t.IsExpense() {
			return false
		}
		want, seen := matched[t.Desc]
		if !seen {
			want = names[subscriptions.ConfirmKey(t.Desc)]
			matched[t.Desc] = want
		}
		if !want || dateutil.CalendarDayUTC(t.Date).After(b.Today) {
			return false
		}
		value, err := b.Value(t.Amount)
		failed = err
		return value != nil
	})
	if failed != nil {
		return nil, failed
	}
	changes, err := subscriptions.DetectPriceChanges(rated, b.Rates, 3)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, change := range changes {
		if change.PercentChange > 0 && b.Today.Before(dateutil.AddMonthsClamped(dateutil.CalendarDayUTC(change.ChangedAt), dearerMonths)) {
			out[subscriptions.ConfirmKey(change.Name)] = change.PercentChange
		}
	}
	return out, nil
}

// confirmedKey is where the names of the charges that somebody confirmed as subscriptions are
// stored: a JSON list of subscriptions.ConfirmKey.
const confirmedKey = dues.ConfirmedKey

func confirmedNames(r kernel.Reader) (map[string]bool, error) {
	return dues.ConfirmedNames(r)
}
