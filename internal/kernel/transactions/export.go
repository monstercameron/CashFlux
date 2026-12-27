// SPDX-License-Identifier: MIT

package transactions

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/txncsv"
)

func (s service) Export(ctx context.Context, view View, transactionIDs []string) (File, error) {
	return query(ctx, s, func(b *books) (File, error) {
		rows, err := b.chosen(view, transactionIDs)
		if err != nil {
			return File{}, err
		}
		units, err := kernelread.Units(b.r)
		if err != nil {
			return File{}, err
		}
		data, err := txncsv.Write(rows, b.exportNames(), units)
		return File{Name: "transactions-" + dateutil.FormatDate(b.today) + ".csv", MIME: "text/csv", Data: data}, err
	})
}

// chosen returns the transactions with these ids, without those that are gone, or all matches.
func (b *books) chosen(view View, ids []string) ([]domain.Transaction, error) {
	var rows []domain.Transaction
	if len(ids) > 0 {
		for _, id := range ids {
			t, ok, err := b.txnByID(id)
			if err != nil {
				return nil, err
			}
			if ok {
				rows = append(rows, t)
			}
		}
		return rows, nil
	}
	f, err := b.filterOf(view)
	if err != nil {
		return nil, err
	}
	hits, err := f.find(f.days.has)
	if err != nil {
		return nil, err
	}
	groups, err := f.groups(hits)
	if err != nil {
		return nil, err
	}
	for _, bunch := range groups {
		for _, h := range bunch.hits {
			rows = append(rows, h.Transaction)
		}
	}
	return unique(rows), nil
}

// unique leaves out what is in rows already: a split stands in the group of each of its parts.
func unique(rows []domain.Transaction) []domain.Transaction {
	seen, out := map[string]bool{}, rows[:0]
	for _, t := range rows {
		if !seen[t.ID] {
			seen[t.ID] = true
			out = append(out, t)
		}
	}
	return out
}

func (b *books) exportNames() txncsv.Names {
	names := txncsv.Names{Accounts: map[string]string{}, Categories: map[string]string{}, CategoryPaths: map[string]string{}}
	for _, a := range b.accounts {
		names.Accounts[a.ID] = a.Name
	}
	for _, c := range b.categories {
		names.Categories[c.ID], names.CategoryPaths[c.ID] = c.Name, c.Name
		if parent, ok := b.category[c.ParentID]; ok && parent.Name != "" {
			names.CategoryPaths[c.ID] = parent.Name + " / " + c.Name
		}
	}
	return names
}
