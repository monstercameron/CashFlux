// SPDX-License-Identifier: MIT

package events

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

func (s service) Page(ctx context.Context) (Page, error) {
	page, err := kernel.Query(ctx, s.k, buildPage)
	page.CanEdit = s.k.Allows(kernel.EditRecords)
	return page, err
}

func buildPage(r kernel.Reader) (Page, error) {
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
		rows = append(rows, row)
	}
	return Page{Events: rows}, nil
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
