// SPDX-License-Identifier: MIT

package rules

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// household is everything this area reads.
type household struct {
	ruleapply.Household
	filer *ruleapply.Filer
	// now is when the query or command ran; today and since are the ends of the last 12 months, both included.
	now, today, since time.Time
	// transactions are those until today that the rules look at, the newest first.
	transactions []domain.Transaction
	categories   map[string]domain.Category
	accounts     map[string]string
	members      map[string]string
}

func (h *household) day(t domain.Transaction) time.Time {
	return dateutil.RecordedDay(t.Date, h.now)
}

func load(r kernel.Reader, now time.Time) (*household, error) {
	in, err := kernelread.Rules(r)
	if err != nil {
		return nil, err
	}
	all, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	today := dateutil.CalendarDayUTC(now)
	h := &household{
		Household: in, filer: ruleapply.New(in),
		now: now, today: today, since: yearAgo(today),
		categories: make(map[string]domain.Category, len(in.Categories)),
		accounts:   make(map[string]string, len(in.Accounts)),
		members:    make(map[string]string, len(in.Members)),
	}
	slices.SortFunc(h.Rules, rules.Compare)
	for _, c := range in.Categories {
		h.categories[c.ID] = c
	}
	for _, a := range in.Accounts {
		h.accounts[a.ID] = a.Name
	}
	for _, m := range in.Members {
		h.members[m.ID] = m.Name
	}
	type indexed struct {
		txn domain.Transaction
		day time.Time
	}
	var pending []indexed
	for _, t := range all {
		if !ruleapply.Concerns(t) {
			continue
		}
		day := h.day(t)
		if !day.After(today) {
			pending = append(pending, indexed{txn: t, day: day})
		}
	}
	order := make([]int, len(pending))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int {
		a, b := pending[i], pending[j]
		return cmp.Or(b.day.Compare(a.day), b.txn.Date.Compare(a.txn.Date), strings.Compare(b.txn.ID, a.txn.ID))
	})
	h.transactions = make([]domain.Transaction, len(order))
	for i, idx := range order {
		h.transactions[i] = pending[idx].txn
	}
	return h, nil
}

// with returns the household with other rules.
func (h household) with(rs []rules.Rule) *household {
	h.Rules = rs
	h.filer = ruleapply.New(h.Household)
	return &h
}

// yearAgo returns the first of the last 12 months: this one and the eleven before.
func yearAgo(today time.Time) time.Time {
	return time.Date(today.Year(), today.Month()-11, 1, 0, 0, 0, 0, time.UTC)
}

// lately returns the transactions of the last 12 months, newest first.
func (h *household) lately() []domain.Transaction { return h.from(h.since) }

func (h *household) from(day time.Time) []domain.Transaction {
	end := slices.IndexFunc(h.transactions, func(t domain.Transaction) bool { return h.day(t).Before(day) })
	if end < 0 {
		return h.transactions
	}
	return h.transactions[:end]
}

func (h *household) find(id string) (rules.Rule, bool) {
	i := slices.IndexFunc(h.Rules, func(r rules.Rule) bool { return r.ID == id })
	if i < 0 {
		return rules.Rule{}, false
	}
	return h.Rules[i], true
}

func (h *household) exists(categoryID string) bool {
	_, ok := h.categories[categoryID]
	return ok
}

// shown returns what a transaction is called on a page.
func (h *household) shown(t domain.Transaction) string {
	return cmp.Or(h.filer.Facts(t).Shown, strings.TrimSpace(t.Desc))
}

func (h *household) category(id string) Choice {
	c, ok := h.categories[id]
	return Choice{ID: id, Name: c.Name, Gone: id != "" && !ok}
}

func (h *household) path(id string) Choice {
	c, ok := h.categories[id]
	if !ok {
		return Choice{ID: id, Gone: true}
	}
	return Choice{ID: id, Name: catname.Path(h.Categories, c)}
}

func choice(names map[string]string, id string) Choice {
	name, ok := names[id]
	return Choice{ID: id, Name: name, Gone: id != "" && !ok}
}

func byName(a, b Choice) int {
	switch {
	case catname.Less(a.Name, b.Name):
		return -1
	case catname.Less(b.Name, a.Name):
		return 1
	}
	return strings.Compare(a.ID, b.ID)
}
