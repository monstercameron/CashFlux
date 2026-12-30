// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"strings"
	"time"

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

// chosen returns the transactions with these ids, without those that are gone, or all matches. A list shows a transfer
// in one row, but each account has its own side of it, so both are there.
func (b *books) chosen(view View, ids []string) ([]domain.Transaction, error) {
	if view.Review != NotWaiting {
		return b.chosenReview(view, ids)
	}
	accounts, everyDay := set(view.AccountIDs), func(time.Time) bool { return true }
	if len(ids) > 0 {
		var rows []domain.Transaction
		for _, id := range ids {
			t, ok, err := b.txnByID(id)
			if err != nil {
				return nil, err
			}
			if ok {
				rows = append(rows, t)
			}
		}
		return b.bothSides(rows, accounts, everyDay)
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
	var rows []domain.Transaction
	for _, bunch := range groups {
		for _, h := range bunch.hits {
			rows = append(rows, h.Transaction)
		}
	}
	return b.bothSides(rows, accounts, f.days.has)
}

// chosenReview scopes export strictly to the live review queue for view.
func (b *books) chosenReview(view View, ids []string) ([]domain.Transaction, error) {
	accounts, everyDay := set(view.AccountIDs), func(time.Time) bool { return true }
	waiting, err := b.waitingIDs(view)
	if err != nil {
		return nil, err
	}
	target := waiting
	if len(ids) > 0 {
		allowed := set(waiting)
		target = nil
		for _, id := range ids {
			if allowed[id] {
				target = append(target, id)
			}
		}
	}
	rows := make([]domain.Transaction, 0, len(target))
	for _, id := range target {
		t, ok, err := b.txnByID(id)
		if err != nil {
			return nil, err
		}
		if ok {
			rows = append(rows, t)
		}
	}
	return b.bothSides(rows, accounts, everyDay)
}

// bothSides adds the other side behind each side of a transfer, unless the view is about other accounts or other days:
// the lines of an account are what changed its balance in these days. Without accounts it is about all of them.
func (b *books) bothSides(rows []domain.Transaction, accounts map[string]bool, within func(time.Time) bool) ([]domain.Transaction, error) {
	out := make([]domain.Transaction, 0, len(rows))
	for _, t := range rows {
		out = append(out, t)
		if !t.IsTransfer() {
			continue
		}
		other, ok, err := b.otherSide(t.ID)
		if err != nil {
			return nil, err
		}
		if ok && (accounts == nil || accounts[other.AccountID]) && within(other.Date) {
			out = append(out, other)
		}
	}
	return unique(out), nil
}

// unique leaves out what is in rows already: a split stands in the group of each of its parts, and a person can choose
// both sides of a transfer.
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
		names.Categories[c.ID] = c.Name
		var parts []string
		seen := map[string]bool{}
		for cur, ok := c, true; ok && !seen[cur.ID]; cur, ok = b.category[cur.ParentID] {
			seen[cur.ID] = true
			if cur.Name != "" {
				parts = append(parts, cur.Name)
			}
		}
		slices.Reverse(parts)
		names.CategoryPaths[c.ID] = strings.Join(parts, " / ")
	}
	return names
}
