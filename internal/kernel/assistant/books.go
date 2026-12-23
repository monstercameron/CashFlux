// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// books are the household's records and what the other areas make of them, as they stand at one
// moment. The figures come from the functions the pages use, so that an answer cannot differ from
// the page it is about.
type books struct {
	saving.Book
	r          kernel.Reader
	now        time.Time
	spent      *lookback.Book
	categories []domain.Category
	budgets    []domain.Budget
	names      map[string]string // categories by id
	weekStart  time.Weekday

	statuses []budgeting.Status // once budgetStatuses has run
	noRate   map[string]string  // the budgets it could not work out, with the currency that has no rate
}

func readBooks(r kernel.Reader, now time.Time) (*books, error) {
	b := &books{r: r, now: now, names: map[string]string{}}
	var err error
	if b.Book, err = saving.Read(r, now); err != nil {
		return nil, err
	}
	if b.spent, err = kernelread.Lookback(r, b.Today, lookback.Asked{}); err != nil {
		return nil, err
	}
	if b.categories, err = kernel.List(r, kernel.Categories); err != nil {
		return nil, err
	}
	if b.budgets, err = kernel.List(r, kernel.Budgets); err != nil {
		return nil, err
	}
	for _, c := range b.categories {
		b.names[c.ID] = c.Name
	}
	preferences, err := kernelread.Preferences(r)
	b.weekStart = preferences.WeekStartWeekday()
	return b, err
}

// spentOn returns what was spent on a category and the ones below it, on everything without one.
func (b *books) spentOn(categoryID string, days lookback.Period) (kernel.Total, int, error) {
	if categoryID == "" {
		flow, err := b.spent.Flow(days)
		return kernel.Total{Amount: flow.Out.Amount, Missing: flow.Out.NoRate}, flow.Out.Count, err
	}
	inside := categorytree.Descendants(b.categories, categoryID)
	inside[categoryID] = true
	asked, err := kernelread.Lookback(b.r, b.Today, lookback.Asked{Line: inCategories(inside)})
	if err != nil {
		return kernel.Total{}, 0, err
	}
	flow, err := asked.Flow(days)
	return kernel.Total{Amount: flow.Out.Amount, Missing: flow.Out.NoRate}, flow.Out.Count, err
}

func inCategories(ids map[string]bool) func(domain.Transaction, counted.Line) bool {
	return func(_ domain.Transaction, line counted.Line) bool { return ids[line.CategoryID] }
}

// budgetStatuses measures every spending budget over the period of its own that has today, the worst
// first.
func (b *books) budgetStatuses() ([]budgeting.Status, error) {
	if b.noRate != nil {
		return b.statuses, nil
	}
	input, err := kernelread.Budgets(b.r, b.now)
	if err != nil {
		return nil, err
	}
	statuses, noRate := []budgeting.Status(nil), map[string]string{}
	for _, budget := range b.budgets {
		view := budgeting.EvaluateViewBudget(budget, input)
		status := view.Status
		switch {
		case budget.IsSaving():
			continue
		case view.Error != nil:
			code := b.unrated(view)
			if code == "" {
				return nil, view.Error
			}
			noRate[budget.ID] = code
			continue
		}
		status.Budget.Name = b.budgetName(budget)
		statuses = append(statuses, status)
	}
	budgeting.SortViewStatuses(statuses, nil)
	b.statuses, b.noRate = statuses, noRate
	return b.statuses, nil
}

// unrated returns the currency without an exchange rate that is in the way of a budget: its own, or that
// of a payment it counts. It is empty when something else is wrong.
func (b *books) unrated(view budgeting.ViewBudget) string {
	if !errors.Is(view.Error, currency.ErrUnknownRate) && !errors.Is(view.Error, currency.ErrInvalidRate) {
		return ""
	}
	if own := view.Budget.Limit.Currency; !b.Rates.Has(own) {
		return own
	}
	covers := func(id string) bool { return view.Budget.TracksCategory(id) || view.Covers[id] }
	for _, payment := range b.Transactions {
		counts := covers(payment.CategoryID) || slices.ContainsFunc(payment.Splits, func(s domain.CategorySplit) bool { return covers(s.CategoryID) })
		if counts && !b.Rates.Has(payment.Amount.Currency) {
			return payment.Amount.Currency
		}
	}
	return view.Budget.Limit.Currency
}

func (b *books) budgetName(budget domain.Budget) string {
	return cmp.Or(budget.Name, b.names[budget.CategoryID])
}

// worth is the net worth at the end of today, as on its own page.
func (b *books) worth() (kernel.Total, error) {
	rated, missing := ledger.Convertible(b.Accounts, b.Rates)
	points, err := balancesheet.Series(rated, b.Transactions, []time.Time{b.Today.AddDate(0, 0, 1)}, b.Rates)
	if err != nil {
		return kernel.Total{}, err
	}
	return kernel.Total{Amount: money.New(points[0].NetMinor, b.Rates.Base), Missing: missing}, nil
}

// stated is the balance of an account as a person reads it: what is owed is below zero.
func (b *books) stated(account domain.Account) (money.Money, error) {
	balance, err := ledger.BalanceThrough(account, b.Transactions, b.Today)
	if err != nil {
		return money.Money{}, err
	}
	return money.New(reconcile.Stated(balance.Amount, reconcile.ConventionFor(account)), account.Currency), nil
}

// billsUntil lists the bills nobody has paid, up to a day, with those that are late.
func (b *books) billsUntil(day time.Time) ([]dues.Due, kernel.Total, error) {
	all, err := b.Listed(day)
	if err != nil {
		return nil, kernel.Total{}, err
	}
	bills := slices.DeleteFunc(all, func(d dues.Due) bool { return d.BillID == "" })
	_, out, err := b.Sums(bills)
	return bills, out, err
}

// goalMonths returns the month in which each active goal has its target, when every goal gets its part
// and they share what is left as on Goals.
func (b *books) goalMonths() (map[string]time.Time, error) {
	var going []goalplan.Goal
	var savers []goalplan.Saver
	for _, g := range b.Goals {
		if !g.Active() || !g.Known() || g.Part == nil {
			continue
		}
		saver, err := g.Saver(g.Part.Amount)
		if err != nil {
			return nil, err
		}
		going, savers = append(going, g), append(savers, saver)
	}
	paths, err := goalplan.Paths(savers, b.Sharing(going))
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for i, balances := range paths {
		if balances != nil {
			out[going[i].ID] = dateutil.AddMonths(dateutil.MonthStart(b.Today), len(balances)-1)
		}
	}
	return out, nil
}

func problem(field, code string, args ...any) error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: field, Code: code, Args: args}}}
}

func problemOf(code string, args ...any) *kernel.Problem {
	return &kernel.Problem{Code: code, Args: args}
}

// codeOf returns the first problem of an error, nil when it is none.
func codeOf(err error) *kernel.Problem {
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) && len(invalid.Problems) > 0 {
		return &invalid.Problems[0]
	}
	return nil
}

func notFound[T any](c kernel.Collection[T], id string) error {
	return fmt.Errorf("%w (%s %q)", kernel.ErrNotFound, c.Table(), id)
}

func filled(text string) bool { return strings.TrimSpace(text) != "" }
