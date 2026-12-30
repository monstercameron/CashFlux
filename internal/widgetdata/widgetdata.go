// SPDX-License-Identifier: MIT

// Package widgetdata is the pure data logic behind custom-page widgets: turning a
// widget's binding + the dataset into the rows a List shows, the formatted text a
// KPI shows, and the month window a Chart plots. It has no platform or UI
// dependencies, so the real logic a user sees — newest-first ordering, row caps,
// money/percent/currency formatting — unit-tests on native Go. The wasm renderers
// in internal/screens are thin shells over these functions.
package widgetdata

import (
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetspec"
)

// DefaultListRows is how many rows a List widget shows by default.
const DefaultListRows = 5

// Row is one label/value pair a List widget renders. Sub is an optional muted
// second line (e.g. a transaction's date) so rows that share a label — the
// sample's repeated "Side-project revenue" — aren't indistinguishable.
type Row struct {
	Label string
	Value string
	Sub   string
}

// Data is the dataset a List widget reads from, plus the rate table used by any
// money aggregation.
type Data struct {
	Transactions []domain.Transaction
	Accounts     []domain.Account
	Budgets      []domain.Budget
	Goals        []domain.Goal
	Tasks        []domain.Task
	Recurring    []domain.Recurring // for SourceBills (L63 GAP-A)
	Rates        currency.Rates
	Now          time.Time // reference time for SourceBills due-date calculation
}

// ListRows returns up to n rows for the given source. ok is false for an unknown
// source (the widget should prompt the user to pick one). n <= 0 falls back to the
// default. Transactions are returned newest-first; the input slices are not
// mutated. Deterministic for a given Data.
func ListRows(source string, d Data, n int) (rows []Row, ok bool) {
	if n <= 0 {
		n = DefaultListRows
	}
	switch source {
	case widgetspec.SourceTransactions:
		hasToday := !d.Now.IsZero()
		today := dateutil.CalendarDayUTC(d.Now)
		txns := make([]domain.Transaction, 0, len(d.Transactions))
		for _, t := range d.Transactions {
			if hasToday && dateutil.CalendarDayUTC(t.Date).After(today) {
				continue
			}
			txns = append(txns, t)
		}
		sort.SliceStable(txns, func(i, j int) bool { return txns[i].Date.After(txns[j].Date) })
		for i, t := range txns {
			if i >= n {
				break
			}
			sub := ""
			if !t.Date.IsZero() {
				sub = t.Date.Format("Jan 2, 2006")
			}
			rows = append(rows, Row{Label: firstNonEmpty(t.Desc, t.Payee), Value: d.Rates.TwoDecimals.Format(t.Amount), Sub: sub})
		}
	case widgetspec.SourceAccounts:
		for _, a := range d.Accounts {
			if a.Archived {
				continue
			}
			if len(rows) >= n {
				break
			}
			bal, err := ledger.BalanceThrough(a, d.Transactions, d.Now)
			if err != nil {
				continue
			}
			if a.InflowSign() < 0 {
				if neg, negErr := bal.NegChecked(); negErr == nil {
					bal = neg
				}
			}
			rows = append(rows, Row{Label: a.Name, Value: d.Rates.TwoDecimals.Format(bal)})
		}
	case widgetspec.SourceBudgets:
		for i, b := range d.Budgets {
			if i >= n {
				break
			}
			rows = append(rows, Row{Label: b.Name, Value: d.Rates.TwoDecimals.Format(b.Limit)})
		}
	case widgetspec.SourceGoals:
		for i, g := range d.Goals {
			if i >= n {
				break
			}
			rows = append(rows, Row{Label: g.Name, Value: strconv.Itoa(goals.Percent(g)) + "%"})
		}
	case widgetspec.SourceTasks:
		for i, tk := range d.Tasks {
			if i >= n {
				break
			}
			rows = append(rows, Row{Label: tk.Title, Value: string(tk.Status)})
		}
	case widgetspec.SourceBills:
		// Upcoming bills: account-due-day bills + negative recurring items, soonest
		// first. "Due today" / "in N days" / "due <date>" as the value. Uses the
		// Data.Now reference time; falls back to the real clock when zero.
		now := d.Now
		if now.IsZero() {
			now = time.Now()
		}
		upcoming := bills.UpcomingAll(d.Accounts, d.Recurring, now, d.Rates)
		for i, b := range upcoming {
			if i >= n {
				break
			}
			var when string
			switch b.DaysUntil {
			case 0:
				when = "due today"
			case 1:
				when = "due tomorrow"
			default:
				when = "due in " + strconv.Itoa(b.DaysUntil) + " days"
			}
			rows = append(rows, Row{Label: b.Name, Value: when})
		}
	default:
		return nil, false
	}
	return rows, true
}

// KPIText formats a KPI's numeric value for display per its format: currency
// renders in the base currency (rounded to the nearest minor unit — a bare
// truncation could drop a cent), otherwise number/percent via widgetspec.Format.
func KPIText(value float64, format, base string, units currency.Units) string {
	// "money" is accepted as an alias: ScalarBind's docs used the word before
	// the canonical token ("currency") was pinned, and specs written from the
	// docs silently rendered bare numbers.
	if format == widgetspec.FormatCurrency || format == "money" {
		return units.Format(money.New(int64(math.Round(value*float64(units.Whole(base)))), base))
	}
	return widgetspec.Format(value, format)
}

// ChartWindow returns the exclusive cutoffs for a `months`-long net-worth trend
// ending at `now` (capped at the day after `now` so later-dated transactions in
// the current month are excluded). Subtracting one day gives the calendar day
// each cutoff represents. Pure given now.
func ChartWindow(now time.Time, months int) []time.Time {
	if months < 1 {
		months = 1
	}
	start := dateutil.MonthStart(now)
	tomorrow := dateutil.CalendarDayUTC(now).AddDate(0, 0, 1)
	cutoffs := make([]time.Time, 0, months)
	for i := 0; i < months; i++ {
		c := dateutil.AddMonths(start, i-(months-2))
		if c.After(tomorrow) {
			c = tomorrow
		}
		cutoffs = append(cutoffs, c)
	}
	return cutoffs
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
