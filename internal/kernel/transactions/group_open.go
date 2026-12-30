// SPDX-License-Identifier: MIT

package transactions

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

func (f *filter) groupOpenCount(g bunch) (int, error) {
	sub, ok := groupView(f.view, f.view.By, g.id, g.name)
	if !ok {
		return 0, nil
	}
	sf, err := f.b.filterOf(sub)
	if err != nil {
		return 0, err
	}
	subHits, err := sf.find(sf.days.has)
	return len(subHits), err
}

// groupView returns the view that opening a group shows, or false when the group has no filter.
func groupView(v View, by By, id, name string) (View, bool) {
	v.By = ""
	v.Table = false
	switch {
	case id == GroupTransfers:
		v.Flow = Moved
	case id == GroupCorrections:
		v.Flow = Correction
	case by == ByCategory:
		v.CategoryIDs = []string{id}
	case by == ByAccount:
		v.AccountIDs = []string{id}
	case by == ByShop && name != "":
		v.Shop = id
	default:
		return View{}, false
	}
	return v, true
}

// openCounts says for each group how many transactions opening it shows. It asks the matches that are
// there already, and goes through the household once more only for accounts.
func (f *filter) openCounts(hits []hit, groups []bunch) (map[string]int, error) {
	switch {
	case f.view.By == ByCategory && f.view.Min == nil && f.view.Max == nil:
		return f.openCountsByCategory(hits, groups), nil
	case f.view.By == ByAccount && len(f.view.AccountIDs) == 0:
		return f.openCountsByAccount()
	}
	out := make(map[string]int, len(groups))
	for _, g := range groups {
		if f.view.By == ByShop {
			if g.name != "" || g.id == GroupTransfers || g.id == GroupCorrections {
				out[g.id] = len(g.hits)
			}
			continue
		}
		if len(g.hits) <= groupLimit {
			continue
		}
		n, err := f.groupOpenCount(g)
		if err != nil {
			return nil, err
		}
		out[g.id] = n
	}
	return out, nil
}

// openCountsByCategory counts a match once for each group that shows one of its lines, a parent for the
// categories below it too.
func (f *filter) openCountsByCategory(hits []hit, groups []bunch) map[string]int {
	out := make(map[string]int, len(groups))
	holds := map[string][]string{} // a category, and the groups that show it
	for _, g := range groups {
		if g.id == GroupTransfers || g.id == GroupCorrections {
			out[g.id] = len(g.hits)
			continue
		}
		covered := categorytree.DescendantsOfAll(f.b.categories, []string{g.id})
		covered[g.id] = true
		for id := range covered {
			holds[id] = append(holds[id], g.id)
		}
	}
	last := make(map[string]int, len(groups))
	for i, h := range hits {
		if h.IsTransfer() || h.OnlyCorrects() {
			continue
		}
		for _, l := range h.entry.Lines {
			id := l.CategoryID
			if _, known := f.b.category[id]; !known {
				id = None
			}
			for _, g := range holds[id] {
				if last[g] != i+1 {
					last[g] = i + 1
					out[g]++
				}
			}
		}
	}
	return out
}

// openCountsByAccount counts what an account takes part in: its own entries, what is billed to it and
// what pays its debt. Both sides of a transfer in one account count once.
func (f *filter) openCountsByAccount() (map[string]int, error) {
	out := map[string]int{}
	paidTo, err := f.debtsPaid()
	if err != nil {
		return nil, err
	}
	sides := map[string]map[string]bool{}       // of each account, as bucket.arrives
	sideAccts := map[string]map[string]string{} // account id of each transfer side in sides
	if err := f.b.eachTxn(func(t *domain.Transaction) error {
		if !f.days.has(t.Date) {
			return nil
		}
		_, ok, _, err := f.hitOf(*t, false)
		if err != nil || !ok {
			return err
		}
		ids := []string{t.AccountID}
		if t.BillAccountID != "" && t.BillAccountID != t.AccountID {
			ids = append(ids, t.BillAccountID)
		}
		if !t.IsTransfer() {
			for _, id := range paidTo[t.ID] {
				if !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
		}
		for _, id := range ids {
			out[id]++
			if t.IsTransfer() {
				if sides[id] == nil {
					sides[id] = map[string]bool{}
					sideAccts[id] = map[string]string{}
				}
				sides[id][t.ID] = f.b.arrives(*t)
				sideAccts[id][t.ID] = t.AccountID
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for account, arrives := range sides {
		for id := range arrives {
			if twice, err := f.shownAsOther(id, arrives, sideAccts[account]); err != nil {
				return nil, err
			} else if twice {
				out[account]--
			}
		}
	}
	return out, nil
}

// debtsPaid returns the debts that each entry pays, as recorded with a payment.
func (f *filter) debtsPaid() (map[string][]string, error) {
	payments, err := kernel.List(f.b.r, kernel.DebtPayments)
	out := map[string][]string{}
	for _, p := range payments {
		for _, id := range p.TransactionIDs {
			if !slices.Contains(out[id], p.DebtAccountID) {
				out[id] = append(out[id], p.DebtAccountID)
			}
		}
	}
	return out, err
}
