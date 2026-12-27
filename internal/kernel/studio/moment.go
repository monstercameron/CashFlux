// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// moment is the household at one moment, for one reading or command. Every tile, figure and formula of
// an answer comes from the same moment.
type moment struct {
	r kernel.Reader
	// now is the kernel's clock and today a plain day.
	now, today time.Time
	// memberID is the member somebody is looking at, empty for the whole household.
	memberID string

	made     *made.Household
	records  figures.Records
	own      map[string]kernelread.OwnFigure
	builtIn  map[string]figures.About
	rates    currency.Rates
	decimals int

	source       *figures.Source // nil before somebody asks for a figure
	worked       map[figures.Window]*figures.Household
	used         map[string][]Use // filled in by uses
	allLines     *lookback.Book
	linesFrom    time.Time
	linesBounded bool
	acctMap      map[string]domain.Account
	files        map[string]domain.Artifact
	firstDay     time.Time
	hasFirst     bool
}

func read(r kernel.Reader, now time.Time, memberID string) (*moment, error) {
	m := &moment{r: r, now: now, today: dateutil.CalendarDayUTC(now), memberID: memberID, worked: map[figures.Window]*figures.Household{}}
	if memberID != "" {
		if _, err := kernel.Require(r, kernel.Members, memberID); err != nil {
			return nil, err
		}
	}
	var err error
	if m.made, err = made.Read(r); err != nil {
		return nil, err
	}
	var own []kernelread.OwnFigure
	if m.records, m.builtIn, own, err = kernelread.RecordsWithOwn(r, now); err != nil {
		return nil, err
	}
	m.rates = m.records.Data.Rates
	m.decimals = m.rates.TwoDecimals.Decimals(m.rates.Base)
	m.own = make(map[string]kernelread.OwnFigure, len(own))
	for _, figure := range own {
		m.own[figure.Name] = figure
	}
	return m, nil
}

// readTile loads only what a single saved tile needs. Transaction lists and flow charts skip
// ReadDebts, goal plans, bill schedules, and figure descriptions.
func readTile(r kernel.Reader, now time.Time, memberID, tileID string) (*moment, error) {
	m := &moment{r: r, now: now, today: dateutil.CalendarDayUTC(now), memberID: memberID, worked: map[figures.Window]*figures.Household{}}
	if memberID != "" {
		if _, err := kernel.Require(r, kernel.Members, memberID); err != nil {
			return nil, err
		}
	}
	var err error
	if m.made, err = made.Read(r); err != nil {
		return nil, err
	}
	if _, damaged := m.made.UnreadTile(tileID); damaged {
		return m, nil
	}
	if stored, ok := m.made.Tile(tileID); ok {
		draft := fromTile(stored)
		if lightTile(draft) {
			if m.records, err = readLightRecords(r); err != nil {
				return nil, err
			}
			m.rates = m.records.Data.Rates
			m.decimals = m.rates.TwoDecimals.Decimals(m.rates.Base)
			return m, nil
		}
		if exprs := flowExprs(draft); len(exprs) > 0 {
			records, flowOnly, err := kernelread.FlowRecords(r, now, exprs...)
			if err != nil {
				return nil, err
			}
			if flowOnly {
				if records.Data.Categories, err = kernel.List(r, kernel.Categories); err != nil {
					return nil, err
				}
				if records.Data.Members, err = kernel.List(r, kernel.Members); err != nil {
					return nil, err
				}
				m.records = records
				m.rates = m.records.Data.Rates
				m.decimals = m.rates.TwoDecimals.Decimals(m.rates.Base)
				m.builtIn = figures.Described(m.records.Data)
				return m, nil
			}
		}
	}
	var own []kernelread.OwnFigure
	if m.records, m.builtIn, own, err = kernelread.RecordsWithOwn(r, now); err != nil {
		return nil, err
	}
	m.rates = m.records.Data.Rates
	m.decimals = m.rates.TwoDecimals.Decimals(m.rates.Base)
	m.own = make(map[string]kernelread.OwnFigure, len(own))
	for _, figure := range own {
		m.own[figure.Name] = figure
	}
	return m, nil
}

// flowExprs returns all formula expressions evaluated by a Figure or OfFigure-chart tile, or nil
// for any other tile kind. Used to check whether kernelread.FlowRecords suffices.
func flowExprs(d Draft) []string {
	switch d.Kind {
	case Figure:
		if len(d.Lines) == 0 {
			return nil
		}
		out := make([]string, 0, len(d.Lines)*2)
		for _, line := range d.Lines {
			if line.Formula == "" {
				return nil
			}
			out = append(out, line.Formula)
			if line.Target != "" {
				out = append(out, line.Target)
			}
			if line.Below != "" {
				for _, p := range tiles.Pieces(line.Below) {
					if p.Formula {
						out = append(out, p.Text)
					}
				}
			}
		}
		return out
	case Chart:
		if d.Chart.Over == OfFigure && d.Chart.Formula != "" {
			return []string{d.Chart.Formula}
		}
	}
	return nil
}

// lightTile reports whether a tile only reads transactions, accounts, categories, members, links,
// and rates — never formulas, debts, budgets, goals, or bills.
func lightTile(d Draft) bool {
	switch d.Kind {
	case Records:
		return d.List.Of == Transactions
	case Chart:
		switch d.Chart.Over {
		case Flow, Spending, Income, Left, Shares:
			return true
		}
	}
	return false
}

func readLightRecords(r kernel.Reader) (figures.Records, error) {
	var out figures.Records
	household, err := kernel.Settings(r)
	if err != nil {
		return out, err
	}
	out.Data.Rates = kernelread.Rates(household)
	if out.Data.Accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return out, err
	}
	if out.Data.Transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return out, err
	}
	if out.Data.Categories, err = kernel.List(r, kernel.Categories); err != nil {
		return out, err
	}
	if out.Data.Members, err = kernel.List(r, kernel.Members); err != nil {
		return out, err
	}
	out.Links, err = kernel.List(r, kernel.TxnLinks)
	return out, err
}

// figures returns every figure over a stretch of time. A balance is the one at its end, or today's when
// the end is still to come.
func (m *moment) figures(p lookback.Period) (*figures.Household, error) {
	if m.linesBounded && p.DaysBefore().From.Before(m.linesFrom) {
		m.allLines, m.linesBounded, m.source = nil, false, nil
		clear(m.worked)
	}
	w := figures.Window{Today: m.today, From: p.From, To: p.To}
	if p.To.Before(m.today) {
		w.Today = p.To
	}
	if h, ok := m.worked[w]; ok {
		return h, nil
	}
	if m.source == nil {
		var err error
		if m.rates.Base != "" {
			// A book that cannot be made is the error of whoever opens the records.
			m.records.Lines, _ = m.lines(lookback.Asked{})
		}
		if m.memberID == "" {
			m.source, err = figures.Open(m.records)
		} else {
			m.source, err = figures.OpenFor(m.records, m.memberID)
		}
		if err != nil {
			return nil, err
		}
	}
	h, err := m.source.In(w)
	if err != nil {
		return nil, err
	}
	m.worked[w] = h
	return h, nil
}

// period returns the days a tile is about.
func (m *moment) period(t Time, view View) lookback.Period {
	start := dateutil.MonthStart(m.today)
	switch t {
	case ThisMonth:
		return lookback.Period{From: start, To: m.today}
	case LastMonth:
		return lookback.Month(start.AddDate(0, 0, -1))
	case ThisYear:
		return lookback.Period{From: lookback.Year(m.today.Year()).From, To: m.today}
	case AnyTime:
		return lookback.Period{From: m.firstEntry(), To: m.today}
	}
	if view.From.IsZero() && view.To.IsZero() {
		return lookback.Month(m.today)
	}
	from, to := cmp.Or(view.From, view.To), cmp.Or(view.To, view.From)
	if to.Before(from) {
		from, to = to, from
	}
	return lookback.Period{From: dateutil.CalendarDayUTC(from), To: dateutil.CalendarDayUTC(to)}
}

// firstEntry is the day of the oldest transaction, or today.
func (m *moment) firstEntry() time.Time {
	if m.hasFirst {
		return m.firstDay
	}
	first := m.today
	for _, one := range m.records.Data.Transactions {
		if day := dateutil.CalendarDayUTC(one.Date); day.Before(first) {
			first = day
		}
	}
	m.firstDay, m.hasFirst = first, true
	return first
}

// before returns the time a stretch of time is compared with: whole months with whole months, and
// other days with as many just before.
func before(p lookback.Period) lookback.Period {
	if p.From.Day() != 1 || p.To.AddDate(0, 0, 1).Day() != 1 {
		return p.DaysBefore()
	}
	months := (p.To.Year()-p.From.Year())*12 + int(p.To.Month()-p.From.Month()) + 1
	return p.MonthsBack(months, true)
}

// whose says which records count: those of one member alone when only is set, otherwise those of the
// member somebody is looking at and what everybody shares.
type whose struct {
	memberID string
	only     bool
}

func (m *moment) whose(listed string) whose {
	if listed != "" {
		return whose{memberID: listed, only: true}
	}
	return whose{memberID: m.memberID}
}

// owns reports whether a budget, goal or to-do of an owner counts.
func (w whose) owns(ownerID string) bool {
	if w.memberID == "" || ownerID == w.memberID {
		return true
	}
	return !w.only && (ownerID == "" || ownerID == domain.GroupOwnerID)
}

func (w whose) account(a domain.Account) bool {
	return w.memberID == "" || a.OwnerID == w.memberID || !w.only && (a.OwnerID == domain.GroupOwnerID || a.Scope == domain.ScopeShared)
}

// transaction reports whether a transaction counts. One without a person belongs to who has the
// account.
func (w whose) transaction(t domain.Transaction, accounts map[string]domain.Account) bool {
	if w.only && !t.IsUnassigned() {
		return t.HasOwner(w.memberID)
	}
	return w.account(accounts[t.AccountID])
}

func (m *moment) accounts() map[string]domain.Account {
	if m.acctMap != nil {
		return m.acctMap
	}
	out := make(map[string]domain.Account, len(m.records.Data.Accounts))
	for _, account := range m.records.Data.Accounts {
		out[account.ID] = account
	}
	m.acctMap = out
	return out
}

func (m *moment) categoryName(id string) string {
	for _, category := range m.records.Data.Categories {
		if category.ID == id {
			return category.Name
		}
	}
	return ""
}

// lines returns the household's transactions with what each counts for, limited to some of them. All of
// them are counted once, whatever the tiles ask for.
func (m *moment) lines(asked lookback.Asked) (*lookback.Book, error) {
	if m.allLines != nil && m.linesBounded && !asked.From.IsZero() && asked.From.Before(m.linesFrom) {
		m.allLines, m.linesBounded = nil, false
	}
	if m.allLines == nil {
		base := lookback.Asked{}
		if m.linesBounded {
			base.From, base.To = m.linesFrom, m.today
		}
		all, err := lookback.New(m.records.Data.Transactions, m.records.Links, m.rates, m.today, base)
		if err != nil {
			// The amount that is too large may not be among those that are asked for.
			return lookback.New(m.records.Data.Transactions, m.records.Links, m.rates, m.today, asked)
		}
		m.allLines = all
	}
	return m.allLines.Of(asked)
}

// inView limits a question to the accounts of whom somebody is looking at.
func (m *moment) inView() func(accountID string) bool {
	if m.memberID == "" {
		return nil
	}
	accounts, mine := m.accounts(), m.whose("")
	return func(id string) bool { return mine.account(accounts[id]) }
}

// union joins lists of currencies: sorted, without repeats, and nil for none.
func union(lists ...[]string) []string {
	all := slices.Concat(lists...)
	if len(all) == 0 {
		return nil
	}
	slices.Sort(all)
	return slices.Compact(all)
}
