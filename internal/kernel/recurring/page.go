// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/pricecreep"
	"github.com/monstercameron/CashFlux/internal/recurringview"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
)

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		b, items, err := s.register(r, view)
		if err != nil {
			return Page{}, err
		}
		page := Page{Today: b.Today, Base: b.base(), CanEdit: s.k.Allows(kernel.EditRecords), Items: items, CanSearch: len(items) >= searchFrom}
		if err := b.addUp(&page); err != nil {
			return Page{}, err
		}
		for _, load := range []func() error{
			func() error { return b.coming(r, &page) },
			func() (err error) { page.Groups, err = b.groups(page.Items); return err },
			func() (err error) { page.ToPost, err = b.toPost(); return err },
			func() (err error) { page.Agenda, err = b.agenda(); return err },
			func() (err error) { page.Review, err = b.review(r); return err },
		} {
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

// register loads the records and describes the items.
func (s service) register(r kernel.Reader, view View) (register, []Item, error) {
	known, err := s.read(r)
	if err != nil {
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
	if page.Forecast, err = b.shown(f); err != nil {
		return err
	}
	for _, d := range page.Forecast.Events {
		if d.State == Overdue {
			page.Overdue = append(page.Overdue, d)
		}
	}
	if page.Opening, err = b.opening(f); err != nil {
		return err
	}
	if page.Ahead, err = b.stretches(f); err != nil {
		return err
	}
	page.Needs, err = b.needs(r)
	return err
}

// list describes every item, the soonest due first, and the minimum payments that no item covers.
func (b records) list(r kernel.Reader) ([]Item, error) {
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	budgets, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return nil, err
	}
	confirmed, err := confirmedNames(r)
	if err != nil {
		return nil, err
	}
	risen, err := b.risen()
	if err != nil {
		return nil, err
	}
	formulas := map[string]string{}
	for _, name := range engineenv.RecurringVarBases(b.Items) {
		formulas[name.Recurring.ID] = name.Prefix
	}
	debts := bills.LiabilityAnchors(b.Accounts, b.Items, b.Today, b.Today.AddDate(0, 0, dues.Longest))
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
		if budget, ok := pricecreep.BudgetFor(item, b.Accounts, categories, budgets); ok {
			line.BudgetID, line.Budget = budget.ID, budget.Name
		}
		switch {
		case !item.Amount.IsNegative():
			line.Kind = Income
		case line.DebtID != "":
			line.Kind = DebtPayment
		case subscriptions.IsSubscriptionCommitment(item.Label, line.Category, confirmed):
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
		if a.NextDue.IsZero() != b.NextDue.IsZero() {
			return a.CancelledOn.Compare(b.CancelledOn)
		}
		return cmp.Or(a.NextDue.Compare(b.NextDue), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out, nil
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
		if !item.InUse() {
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
			page.Kinds = append(page.Kinds, KindTotal{Kind: kind, Count: counts[kind], Regular: kinds[kind].regular()})
		}
	}
	for i, item := range page.Items {
		if !item.InUse() || item.Year == nil {
			continue
		}
		whole := page.Out.Year.Amount.Amount
		if item.Kind == Income {
			whole = page.In.Year.Amount.Amount
		}
		if page.Items[i].Percent, err = recurringview.Percent(item.Year.Amount, whole); err != nil {
			return err
		}
	}
	return nil
}

// dearerMonths is how long a price counts as higher than before, from its first charge on (#766).
const dearerMonths = 12

// risen returns by how many percent the last price change raised a charge, by name, while that is less
// than dearerMonths ago. What was entered for a later day has not been charged yet.
func (b records) risen() (map[string]int, error) {
	var rated []domain.Transaction
	for _, t := range b.Transactions {
		value, err := b.Value(t.Amount)
		if err != nil {
			return nil, err
		}
		if value != nil && !dateutil.CalendarDayUTC(t.Date).After(b.Today) {
			rated = append(rated, t)
		}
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
const confirmedKey = "cashflux:subs:confirmed"

func confirmedNames(r kernel.Reader) (map[string]bool, error) {
	raw, ok, err := kernel.Value(r, kernel.Values, confirmedKey)
	out := map[string]bool{}
	if err != nil || !ok || raw == "" {
		return out, err
	}
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil {
		return nil, fmt.Errorf("recurring: read the confirmed subscriptions: %w", err)
	}
	for _, name := range names {
		out[name] = true
	}
	return out, nil
}
