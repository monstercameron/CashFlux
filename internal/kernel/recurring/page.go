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
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/pricecreep"
	"github.com/monstercameron/CashFlux/internal/recurringview"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
)

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		b, err := s.read(r)
		if err != nil {
			return Page{}, err
		}
		page := Page{Today: b.Today, Base: b.base(), CanEdit: s.k.Allows(kernel.EditRecords)}
		if page.Items, err = b.list(r); err != nil {
			return Page{}, err
		}
		if err := b.addUp(&page); err != nil {
			return Page{}, err
		}
		until, err := b.CycleEnd()
		if err != nil {
			return Page{}, err
		}
		if page.Forecast, err = b.forecast(until); err != nil {
			return Page{}, err
		}
		for _, d := range page.Forecast.Events {
			if d.State == Overdue {
				page.Overdue = append(page.Overdue, d)
			}
		}
		if page.ToPost, err = b.toPost(); err != nil {
			return Page{}, err
		}
		if page.Agenda, err = b.agenda(view); err != nil {
			return Page{}, err
		}
		page.Review, err = b.review(r)
		return page, err
	})
}

// list describes every item, the soonest due first.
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
		if line.Month, line.Year, err = b.worth(item); err != nil {
			return nil, err
		}
		out = append(out, line)
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		if a.NextDue.IsZero() != b.NextDue.IsZero() {
			return a.CancelledOn.Compare(b.CancelledOn)
		}
		return cmp.Or(a.NextDue.Compare(b.NextDue), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out, nil
}

// worth returns what an item comes to by month and by year in the household's currency.
func (b records) worth(item domain.Recurring) (month, year *money.Money, err error) {
	exact, err := recurringview.Yearly(item.Amount, item.Cadence)
	if err != nil {
		return nil, nil, err
	}
	if year, err = b.Value(exact); err != nil || year == nil {
		return nil, nil, err
	}
	twelfth, err := recurringview.Monthly(*year)
	return &twelfth, year, err
}

// addUp fills in the totals and each item's share of them. What is paused or was cancelled counts
// nowhere.
func (b records) addUp(page *Page) error {
	type sums struct{ month, year total }
	fresh := func() *sums {
		zero := total{sum: money.Zero(b.base())}
		return &sums{month: zero, year: zero}
	}
	incoming, outgoing := fresh(), fresh()
	kinds, counts := map[Kind]*sums{}, map[Kind]int{}
	for _, item := range page.Items {
		if !item.InUse() {
			continue
		}
		side := outgoing
		if item.Kind == Income {
			side = incoming
		}
		if kinds[item.Kind] == nil {
			kinds[item.Kind] = fresh()
		}
		counts[item.Kind]++
		for _, to := range []*sums{side, kinds[item.Kind]} {
			if err := to.month.add(item.Month, item.Amount.Currency); err != nil {
				return err
			}
			if err := to.year.add(item.Year, item.Amount.Currency); err != nil {
				return err
			}
		}
	}
	regular := func(s *sums) Regular { return Regular{Month: s.month.total(), Year: s.year.total()} }
	page.In, page.Out = regular(incoming), regular(outgoing)
	for _, kind := range []Kind{Income, DebtPayment, Subscription, Commitment} {
		if kinds[kind] != nil {
			page.Kinds = append(page.Kinds, KindTotal{Kind: kind, Count: counts[kind], Regular: regular(kinds[kind])})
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
		var err error
		if page.Items[i].Percent, err = recurringview.Percent(item.Year.Amount, whole); err != nil {
			return err
		}
	}
	return nil
}

// risen returns by how many percent the last price change raised a charge, by name.
func (b records) risen() (map[string]int, error) {
	var rated []domain.Transaction
	for _, t := range b.Transactions {
		value, err := b.Value(t.Amount)
		if err != nil {
			return nil, err
		}
		if value != nil {
			rated = append(rated, t)
		}
	}
	changes, err := subscriptions.DetectPriceChanges(rated, b.Rates, 3)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, change := range changes {
		if change.PercentChange > 0 {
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
