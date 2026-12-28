// SPDX-License-Identifier: MIT

package assistant

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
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
	links      []domain.TxnLink
	categories []domain.Category
	budgets    []domain.Budget
	names      map[string]string // categories by id
	weekStart  time.Weekday

	budgeted    *measured // once budgetsNow has run
	historyRead bool
	history     []auditlog.Entry
	trail       auditlog.Trail
	firstLoaded bool
	firstDay    time.Time
	hasFirst    bool
	spentFrom   time.Time
	spentTo     time.Time
	troubles    *[]dues.Trouble // read once by troubled
	unmeasured  []string        // the currency of the limits, when largeWith left a payment out for want of a rate
}

func readBooks(r kernel.Reader, now time.Time) (*books, error) {
	b := &books{r: r, now: now, names: map[string]string{}}
	var err error
	if b.Book, err = saving.Read(r, now); err != nil {
		return nil, err
	}
	return finishBooks(b, lookback.Asked{})
}

// readPageBooks loads only what assistant.Page needs (findings, starters, service, conversations),
// skipping saving.Read's cashflow.Typical, balance sweep, goals math, and older lookback buckets.
func readPageBooks(r kernel.Reader, now time.Time) (*books, error) {
	b := &books{r: r, now: now, names: map[string]string{}}
	d, err := dues.Read(r, now)
	if err != nil {
		return nil, err
	}
	goals, err := goalbook.All(r, d.Today)
	if err != nil {
		return nil, err
	}
	b.Book = saving.Book{Book: d, All: goals}
	return finishBooks(b, lookback.Asked{From: dateutil.AddMonthsClamped(b.Today, -unsortedMonths), To: b.Today})
}

// readStarterBooks loads only what PageWithoutFindings needs (service, starters, conversations):
// it skips Goals, Budgets, Preferences, and shrinks lookback to the single month b.starters() reads.
func readStarterBooks(r kernel.Reader, now time.Time) (*books, error) {
	b := &books{r: r, now: now, names: map[string]string{}}
	d, err := dues.Read(r, now)
	if err != nil {
		return nil, err
	}
	b.Book = saving.Book{Book: d}
	if b.links, err = kernel.List(r, kernel.TxnLinks); err != nil {
		return nil, err
	}
	last := lookback.Month(dateutil.AddMonths(dateutil.MonthStart(b.Today), -1))
	if b.spent, err = lookback.New(b.Transactions, b.links, b.Rates, b.Today, lookback.Asked{From: last.From, To: last.To}); err != nil {
		return nil, err
	}
	if b.categories, err = kernel.List(r, kernel.Categories); err != nil {
		return nil, err
	}
	for _, c := range b.categories {
		b.names[c.ID] = c.Name
	}
	return b, nil
}

// talkBooks are the books of a conversation: the moment and the reader, without the household's records.
// Only what looks into those can be asked of them: a message, how its proposal stands, and the service.
func talkBooks(r kernel.Reader, now time.Time) *books {
	b := &books{r: r, now: now}
	b.Today = dateutil.DayStart(now)
	return b
}

func finishBooks(b *books, asked lookback.Asked) (*books, error) {
	var err error
	if b.links, err = kernel.List(b.r, kernel.TxnLinks); err != nil {
		return nil, err
	}
	if b.spent, err = lookback.New(b.Transactions, b.links, b.Rates, b.Today, asked); err != nil {
		return nil, err
	}
	if b.categories, err = kernel.List(b.r, kernel.Categories); err != nil {
		return nil, err
	}
	if b.budgets, err = kernel.List(b.r, kernel.Budgets); err != nil {
		return nil, err
	}
	for _, c := range b.categories {
		b.names[c.ID] = c.Name
	}
	preferences, err := kernelread.Preferences(b.r)
	b.weekStart = preferences.WeekStartWeekday()
	return b, err
}

// readInsightsBooks loads only what assistant.Insights needs (Settings, Transactions, TxnLinks,
// Categories, and a 4-month lookback window plus the earliest transaction day), skipping
// saving.Read's goals, earmarks, dues, balances, and full 10-year lookback construction.
func readInsightsBooks(r kernel.Reader, now time.Time) (*books, bool, error) {
	hasAccounts, err := kernel.HasAny(r, kernel.Accounts)
	if err != nil {
		return nil, false, err
	}
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, false, err
	}
	txns, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return nil, false, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return nil, false, err
	}
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return nil, false, err
	}
	today := dateutil.DayStart(now)
	b := &books{
		r:          r,
		now:        now,
		links:      links,
		categories: categories,
		names:      make(map[string]string, len(categories)),
	}
	b.Today = today
	b.Rates = kernelread.Rates(settings)
	b.Transactions = txns
	for _, c := range categories {
		b.names[c.ID] = c.Name
	}
	b.firstDay, b.hasFirst, b.firstLoaded = earliestDay(txns, today)
	from := dateutil.AddMonths(dateutil.MonthStart(today), -usualMonths).AddDate(0, 0, -paydayDays)
	b.spentFrom, b.spentTo = from, today
	if b.spent, err = lookback.New(txns, links, b.Rates, today, lookback.Asked{From: from, To: today}); err != nil {
		return nil, false, err
	}
	return b, !hasAccounts, nil
}

func earliestDay(txns []domain.Transaction, today time.Time) (time.Time, bool, bool) {
	var first, near time.Time
	for i := range txns {
		t := &txns[i]
		if !near.IsZero() && !t.Date.Before(near) {
			continue
		}
		if day := dateutil.CalendarDayUTC(t.Date); near.IsZero() || day.Before(first) {
			first, near = day, day.AddDate(0, 0, 2)
		}
	}
	return first, !near.IsZero() && !first.After(today), true
}

func (b *books) first() (time.Time, bool) {
	if b.firstLoaded {
		return b.firstDay, b.hasFirst
	}
	return b.spent.First()
}

// recorded reports whether the household wrote down everything from a day on. Days before that say nothing about
// what is usual, and nothing is compared with them.
func (b *books) recorded(from time.Time) bool {
	first, any := b.first()
	return any && cashflow.HasWhole(from, first)
}

// spentOn returns what was spent on a category and the ones below it, on everything without one.
func (b *books) spentOn(categoryID string, days lookback.Period) (kernel.Total, int, error) {
	if categoryID == "" {
		flow, err := b.spent.Flow(days)
		return kernel.Total{Amount: flow.Out.Amount, Missing: flow.Out.NoRate}, flow.Out.Entries, err
	}
	inside := categorytree.Descendants(b.categories, categoryID)
	inside[categoryID] = true
	var (
		asked *lookback.Book
		err   error
	)
	if b.spentFrom.IsZero() || (!days.From.Before(b.spentFrom) && !days.To.After(b.spentTo)) {
		asked, err = b.spent.Of(lookback.Asked{From: days.From, To: days.To, Line: inCategories(inside)})
	} else {
		asked, err = lookback.New(b.Transactions, b.links, b.Rates, b.Today, lookback.Asked{From: days.From, To: days.To, Line: inCategories(inside)})
	}
	if err != nil {
		return kernel.Total{}, 0, err
	}
	flow, err := asked.Flow(days)
	return kernel.Total{Amount: flow.Out.Amount, Missing: flow.Out.NoRate}, flow.Out.Entries, err
}

func inCategories(ids map[string]bool) func(domain.Transaction, counted.Line) bool {
	return func(_ domain.Transaction, line counted.Line) bool { return ids[line.CategoryID] }
}

// worth is the net worth at the end of today, as on its own page.
func (b *books) worth() (kernel.Total, error) {
	total, _, err := b.sheet()
	return total, err
}

// sheet is worth with what it is made of.
func (b *books) sheet() (total kernel.Total, parts Fact, err error) {
	rated := ledger.Convertible(b.Accounts, b.Rates)
	miss, err := balancesheet.MissingThrough(b.Accounts, b.Transactions, b.Today, b.Rates)
	if err != nil {
		return total, parts, err
	}
	points, err := balancesheet.Series(rated, b.Transactions, []time.Time{b.Today.AddDate(0, 0, 1)}, b.Rates)
	if err != nil {
		return total, parts, err
	}
	return kernel.Total{Amount: money.New(points[0].NetMinor, b.Rates.Base), Missing: miss.Net},
		Fact{Kind: SayMadeOf, Amount: money.New(points[0].AssetsMinor, b.Rates.Base), Than: money.New(points[0].LiabilitiesMinor, b.Rates.Base)}, nil
}

// stated is the balance of an account as a person reads it: what is owed is below zero.
func (b *books) stated(account domain.Account) (money.Money, error) {
	balance, err := ledger.BalanceThrough(account, b.Transactions, b.Today)
	if err != nil {
		return money.Money{}, err
	}
	return money.New(reconcile.Stated(balance.Amount, reconcile.ConventionFor(account)), account.Currency), nil
}

// hasBillsUntil reports whether any bill (open, overdue, or behind debt minimum) is due up to day,
// without running dues.Book.Ahead's incomes, entered future transactions, or totals.
func (b *books) hasBillsUntil(day time.Time) (bool, error) {
	open, err := bills.Outstanding(b.Accounts, b.Items, b.Settled, b.Today, day, b.Rates)
	if err != nil {
		return false, err
	}
	if len(open) > 0 {
		return true, nil
	}
	open, err = bills.WithBehind(open, b.Accounts, b.Behind)
	if err != nil {
		return false, err
	}
	return len(open) > 0, nil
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
	going, savers, err := goalplan.Savers(b.Goals, b.Rates)
	if err != nil {
		return nil, err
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
