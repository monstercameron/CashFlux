// SPDX-License-Identifier: MIT

package events

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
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
	household, err := kernel.Settings(r)
	if err != nil {
		return Page{}, err
	}
	rates := household.RatesIn(household.BaseCurrency)
	baseCurrency := rates.Base
	if len(events) == 0 {
		return Page{Today: today, Events: []Row{}, Currency: baseCurrency}, nil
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
	day := dateutil.CalendarDayUTC(today)
	counter := kernelread.Counter(transactions, links, rates, day)
	tallies, err := tallyEvents(events, transactions, categories, links, counter, rates, day)
	if err != nil {
		return Page{}, err
	}
	b := &books{r: r, today: day, rates: rates}
	rows := make([]Row, 0, len(events))
	for i, event := range events {
		stamp, err := kernel.StampOf(r, kernel.Events, event.ID)
		if err != nil {
			return Page{}, err
		}
		net := tallies[i].sum.Total()
		leftAmount, used, err := b.rest(event.Planned, net)
		if err != nil {
			return Page{}, err
		}
		rows = append(rows, Row{
			Draft: Draft{ID: event.ID, Name: event.Name, FirstDay: event.Start, LastDay: event.End, Note: event.Note, Planned: event.Planned},
			Stamp: stamp, Status: statusOf(event, today),
			Transactions: tallies[i].count, LeftOut: tallies[i].leftOut, Later: tallies[i].later,
			Net: net, Left: leftAmount, Used: used, Proposed: tallies[i].proposed,
		})
	}
	focus, err := focusOn(rows)
	if err != nil {
		return Page{}, err
	}
	return Page{Today: today, Events: rows, Focus: focus, Currency: baseCurrency}, nil
}

type eventTally struct {
	count, leftOut, later, proposed int
	sum                             *kernel.Summer
}

// tallyEvents totals counted transactions and counts proposals for every event in one ledger pass
// without copying whole transactions.
func tallyEvents(events []domain.Event, transactions []domain.Transaction, categories map[string]domain.Category, links []domain.TxnLink, counter counted.Counter, rates currency.Rates, today time.Time) ([]eventTally, error) {
	taken, left := members(links, domain.TxnLinkEventTxn), members(links, domain.TxnLinkNotInEvent)
	out := make([]eventTally, len(events))
	for i := range out {
		out[i].sum = kernel.NewSummerIn(rates)
	}
	for i := range transactions {
		t := &transactions[i]
		if t.IsTransfer() {
			continue
		}
		canPropose := !t.OnlyCorrects() && categories[t.CategoryID].Kind != domain.KindIncome
		computed := false
		var value money.Money
		var counts bool
		for j, ev := range events {
			switch {
			case taken[ev.ID][t.ID]:
				out[j].count++
				switch {
				case isLater(*t, today):
					out[j].later++
					continue
				case isLeftOut(*t, today):
					out[j].leftOut++
					continue
				}
				if !computed {
					var err error
					value, counts, err = countedAmount(counter, *t, today)
					if err != nil {
						return nil, err
					}
					computed = true
				}
				if counts {
					if err := out[j].sum.Add(value); err != nil {
						return nil, err
					}
				}
			case canPropose && !left[ev.ID][t.ID] && ev.Covers(t.Date):
				out[j].proposed++
			}
		}
	}
	return out, nil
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
		LeftOut: pick.LeftOut, Later: pick.Later, Planned: pick.Planned, Left: pick.Left}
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
	count, leftOut, later, net, err := b.sum(b.taken[event.ID])
	if err != nil {
		return Row{}, err
	}
	left, used, err := b.rest(event.Planned, net)
	return Row{
		Draft: Draft{ID: event.ID, Name: event.Name, FirstDay: event.Start, LastDay: event.End, Note: event.Note, Planned: event.Planned},
		Stamp: stamp, Status: statusOf(event, today),
		Transactions: count, LeftOut: leftOut, Later: later,
		Net: net, Left: left, Used: used, Proposed: b.proposed(event),
	}, err
}

// sum adds up transactions as Transactions counts them. Transfers, what is gone, what is left out
// of reports, balance corrections and entries dated after today do not count.
func (b *books) sum(chosen map[string]bool) (count, leftOut, later int, total kernel.Total, err error) {
	sum := kernel.NewSummerIn(b.rates)
	for _, id := range slices.Sorted(maps.Keys(chosen)) {
		t, ok := b.byID[id]
		if !ok || t.IsTransfer() {
			continue
		}
		count++
		switch {
		case isLater(t, b.today):
			later++
			continue
		case isLeftOut(t, b.today):
			leftOut++
			continue
		}
		amount, counts, err := countedAmount(b.counter, t, b.today)
		if err != nil {
			return 0, 0, 0, kernel.Total{}, err
		}
		if counts {
			if err := sum.Add(amount); err != nil {
				return 0, 0, 0, kernel.Total{}, err
			}
		}
	}
	return count, leftOut, later, sum.Total(), nil
}
