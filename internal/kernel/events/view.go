// SPDX-License-Identifier: MIT

package events

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (s service) Page(ctx context.Context) (Page, error) {
	today := s.k.Today()
	page, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) { return buildPage(r, today) })
	page.CanEdit = s.k.Allows(kernel.EditRecords)
	return page, err
}

func buildPage(r kernel.Reader, today time.Time) (Page, error) {
	events, err := kernel.List(r, kernel.Events)
	if err != nil {
		return Page{}, err
	}
	// Check accounts and payee aliases without cloning slices so damaged records still fail Page.
	if _, err := kernel.HasAny(r, kernel.Accounts); err != nil {
		return Page{}, err
	}
	if _, err := kernel.HasAny(r, kernel.PayeeAliases); err != nil {
		return Page{}, err
	}
	sortEvents(events, today)
	base, err := kernel.NewSummer(r)
	if err != nil {
		return Page{}, err
	}
	currency := base.Total().Amount.Currency
	if len(events) == 0 {
		return Page{Today: today, Events: []Row{}, Currency: currency}, nil
	}
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return Page{}, err
	}
	categories, err := kernel.ByID(r, kernel.Categories)
	if err != nil {
		return Page{}, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return Page{}, err
	}
	matched, proposed := tallyEvents(events, transactions, categories, links)
	b := &books{r: r}
	rows := make([]Row, 0, len(events))
	for i, event := range events {
		stamp, err := kernel.StampOf(r, kernel.Events, event.ID)
		if err != nil {
			return Page{}, err
		}
		slices.SortFunc(matched[i], func(a, b eventEntry) int { return strings.Compare(a.id, b.id) })
		sum, err := kernel.NewSummer(r)
		if err != nil {
			return Page{}, err
		}
		for _, m := range matched[i] {
			if err := sum.Add(m.amount); err != nil {
				return Page{}, err
			}
		}
		net := sum.Total()
		leftAmount, used, err := b.rest(event.Planned, net)
		if err != nil {
			return Page{}, err
		}
		rows = append(rows, Row{
			Draft: Draft{ID: event.ID, Name: event.Name, FirstDay: event.Start, LastDay: event.End, Note: event.Note, Planned: event.Planned},
			Stamp: stamp, Status: statusOf(event, today), Transactions: len(matched[i]), Net: net, Left: leftAmount, Used: used, Proposed: proposed[i],
		})
	}
	focus, err := focusOn(rows)
	if err != nil {
		return Page{}, err
	}
	return Page{Today: today, Events: rows, Focus: focus, Currency: currency}, nil
}

type eventEntry struct {
	id     string
	amount money.Money
}

// tallyEvents totals matched transactions and counts proposals for every event in one ledger pass
// without copying whole transactions.
func tallyEvents(events []domain.Event, transactions []domain.Transaction, categories map[string]domain.Category, links []domain.TxnLink) ([][]eventEntry, []int) {
	taken, left := members(links, domain.TxnLinkEventTxn), members(links, domain.TxnLinkNotInEvent)
	matched := make([][]eventEntry, len(events))
	proposed := make([]int, len(events))
	for i := range transactions {
		t := &transactions[i]
		if t.IsTransfer() {
			continue
		}
		canPropose := !t.IsBalanceCheckpoint() && categories[t.CategoryID].Kind != domain.KindIncome
		for j, ev := range events {
			switch {
			case taken[ev.ID][t.ID]:
				matched[j] = append(matched[j], eventEntry{id: t.ID, amount: t.Amount})
			case canPropose && !left[ev.ID][t.ID] && ev.Covers(t.Date):
				proposed[j]++
			}
		}
	}
	return matched, proposed
}

func sortEvents(events []domain.Event, today time.Time) {
	statusRank := func(s Status) int {
		switch s {
		case Current:
			return 0
		case Upcoming:
			return 1
		default:
			return 2
		}
	}
	slices.SortStableFunc(events, func(a, b domain.Event) int {
		sa, sb := statusOf(a, today), statusOf(b, today)
		if c := cmp.Compare(statusRank(sa), statusRank(sb)); c != 0 {
			return c
		}
		if sa == Upcoming {
			return cmp.Or(a.Start.Compare(b.Start), strings.Compare(a.Name, b.Name))
		}
		return cmp.Or(b.Start.Compare(a.Start), strings.Compare(a.Name, b.Name))
	})
}

func statusOf(event domain.Event, today time.Time) Status {
	switch {
	case today.Before(event.Start):
		return Upcoming
	case event.Covers(today):
		return Current
	}
	return Past
}

// focusOn picks from rows sorted current first, then soonest upcoming, then latest past.
func focusOn(rows []Row) (*Focus, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	pick := rows[0]
	focus := Focus{ID: pick.ID, Name: pick.Name, Status: pick.Status, FirstDay: pick.FirstDay, Amount: pick.Net, Gained: pick.Net.Amount.Amount > 0,
		Planned: pick.Planned, Left: pick.Left}
	if focus.Gained {
		return &focus, nil
	}
	var err error
	focus.Amount, err = costOf(pick.Net)
	return &focus, err
}

func (b *books) row(event domain.Event, today time.Time) (Row, error) {
	stamp, err := kernel.StampOf(b.r, kernel.Events, event.ID)
	if err != nil {
		return Row{}, err
	}
	count, net, err := b.sum(b.taken[event.ID])
	if err != nil {
		return Row{}, err
	}
	left, used, err := b.rest(event.Planned, net)
	return Row{
		Draft: Draft{ID: event.ID, Name: event.Name, FirstDay: event.Start, LastDay: event.End, Note: event.Note, Planned: event.Planned},
		Stamp: stamp, Status: statusOf(event, today), Transactions: count, Net: net, Left: left, Used: used, Proposed: b.proposed(event),
	}, err
}

// sum adds up transactions. Transfers and what is gone do not count.
func (b *books) sum(chosen map[string]bool) (int, kernel.Total, error) {
	sum, err := kernel.NewSummer(b.r)
	if err != nil {
		return 0, kernel.Total{}, err
	}
	count := 0
	for _, id := range slices.Sorted(maps.Keys(chosen)) {
		t, ok := b.byID[id]
		if !ok || t.IsTransfer() {
			continue
		}
		count++
		if err := sum.Add(t.Amount); err != nil {
			return 0, kernel.Total{}, err
		}
	}
	return count, sum.Total(), nil
}
