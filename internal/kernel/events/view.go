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
	transactions, err := kernel.ByID(r, kernel.Transactions)
	if err != nil {
		return Page{}, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return Page{}, err
	}
	slices.SortStableFunc(events, func(a, b domain.Event) int {
		return cmp.Or(b.Start.Compare(a.Start), strings.Compare(a.Name, b.Name))
	})
	tagged := members(links)
	rows := make([]Row, 0, len(events))
	for _, event := range events {
		row, err := buildRow(r, event, tagged[event.ID], transactions)
		if err != nil {
			return Page{}, err
		}
		row.Status = statusOf(event, today)
		rows = append(rows, row)
	}
	focus, err := focusOn(rows)
	return Page{Today: today, Events: rows, Focus: focus}, err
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

// focusOn picks from rows sorted latest first.
func focusOn(rows []Row) (*Focus, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	pick := rows[0]
	for _, row := range rows {
		if row.Status == Current {
			pick = row
			break
		}
		// Going backwards in time, the last upcoming event met is the next one to start.
		if row.Status == Upcoming {
			pick = row
		}
	}
	focus := Focus{ID: pick.ID, Name: pick.Name, Status: pick.Status, FirstDay: pick.FirstDay, Amount: pick.Net, Gained: pick.Net.Amount.Amount > 0}
	if !focus.Gained {
		cost, err := pick.Net.Amount.NegChecked()
		if err != nil {
			return nil, err
		}
		focus.Amount.Amount = cost
	}
	return &focus, nil
}

func buildRow(r kernel.Reader, event domain.Event, tagged map[string]bool, transactions map[string]domain.Transaction) (Row, error) {
	stamp, err := kernel.StampOf(r, kernel.Events, event.ID)
	if err != nil {
		return Row{}, err
	}
	sum, err := kernel.NewSummer(r)
	if err != nil {
		return Row{}, err
	}
	row := Row{
		Draft: Draft{ID: event.ID, Name: event.Name, FirstDay: event.Start, LastDay: event.End, Note: event.Note},
		Stamp: stamp,
	}
	for _, id := range slices.Sorted(maps.Keys(tagged)) {
		txn, ok := transactions[id]
		if !ok || txn.IsTransfer() {
			continue
		}
		row.Transactions++
		if err := sum.Add(txn.Amount); err != nil {
			return Row{}, err
		}
	}
	row.Net = sum.Total()
	return row, nil
}

// members returns the tagged transactions of every event.
func members(links []domain.TxnLink) map[string]map[string]bool {
	out := make(map[string]map[string]bool)
	for _, link := range links {
		id := link.Primary()
		if link.Kind != domain.TxnLinkEventTxn || link.EventID == "" || id == "" {
			continue
		}
		if out[link.EventID] == nil {
			out[link.EventID] = make(map[string]bool)
		}
		out[link.EventID][id] = true
	}
	return out
}
