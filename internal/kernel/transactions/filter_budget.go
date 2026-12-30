// SPDX-License-Identifier: MIT

package transactions

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// budgetScope is what counts toward a budget.
type budgetScope struct {
	domain.Budget
	accounts map[string]domain.Account
	covers   map[string]bool
	ledger   budgeting.NettedLedger
	rows     map[string]bool
	refunds  map[string]bool // linked refund-pair counterparts kept visible under another category
}

// budgetScope returns an empty scope when the budget is gone, so that nothing matches.
func (b *books) budgetScope(id string, within days) (*budgetScope, error) {
	budget, ok, err := kernel.Get(b.r, kernel.Budgets, id)
	if err != nil {
		return nil, err
	}
	scope := &budgetScope{Budget: budget, accounts: b.account, rows: map[string]bool{}}
	if !ok {
		return scope, nil
	}
	scope.covers = categorytree.DescendantsOfAll(b.categories, budget.TrackedCategoryIDs())
	all, err := b.txns()
	if err != nil {
		return nil, err
	}
	scope.ledger = budgeting.WithAccountOwners(budgeting.NewNettedLedgerAsOf(all, b.today, b.links), b.accounts)
	start, end := within.from, within.to
	if end.IsZero() {
		end = time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC)
	}
	exclEnd := end.AddDate(0, 0, 1)
	for _, t := range budgeting.Contributing(budget, scope.ledger, start, exclEnd, scope.tracks) {
		scope.rows[t.ID] = true
	}
	// Fully refunded linked purchases net to zero and are omitted by Contributing on scope.ledger,
	// even though budgets.Why sets HasTransactions=true from the unlinked ledger. Include those
	// omitted rows and their linked refund-pair counterparts so the drill-down reconciles to $0.
	b.addRefundedPairs(scope, all, start, exclEnd)
	return scope, nil
}

func (b *books) addRefundedPairs(scope *budgetScope, all []domain.Transaction, start, end time.Time) {
	partners := refundPartners(b.links)
	if len(partners) == 0 {
		return
	}
	raw := budgeting.WithAccountOwners(budgeting.NewNettedLedger(all), b.accounts)
	rawRows := budgeting.Contributing(scope.Budget, raw, start, end, scope.tracks)
	if len(rawRows) == 0 {
		return
	}
	rawSet := make(map[string]bool, len(rawRows))
	for _, t := range rawRows {
		rawSet[t.ID] = true
	}
	countsInReports := make(map[string]bool, len(partners))
	for i := range all {
		if _, ok := partners[all[i].ID]; ok {
			countsInReports[all[i].ID] = all[i].CountsInReports()
		}
	}
	for _, t := range rawRows {
		if scope.rows[t.ID] {
			continue
		}
		peers := partners[t.ID]
		if len(peers) == 0 {
			continue
		}
		scope.rows[t.ID] = true
		for _, pid := range peers {
			if !countsInReports[pid] {
				continue
			}
			scope.rows[pid] = true
			if !rawSet[pid] {
				if scope.refunds == nil {
					scope.refunds = map[string]bool{}
				}
				scope.refunds[pid] = true
			}
		}
	}
}

func refundPartners(links []domain.TxnLink) map[string][]string {
	var out map[string][]string
	for _, link := range links {
		if link.Kind != domain.TxnLinkRefundPair || len(link.TxnIDs) != 2 {
			continue
		}
		a, b := link.TxnIDs[0], link.TxnIDs[1]
		if a == b {
			continue
		}
		if out == nil {
			out = map[string][]string{}
		}
		out[a] = append(out[a], b)
		out[b] = append(out[b], a)
	}
	return out
}

func (s *budgetScope) tracks(categoryID string) bool {
	return s.TracksCategory(categoryID) || s.covers[categoryID]
}

func (s *budgetScope) line(t domain.Transaction, l counted.Line) bool {
	if s.refunds[t.ID] {
		return true
	}
	return budgeting.CountsLine(s.Budget, t, domain.CategorySplit{CategoryID: l.CategoryID, MemberID: l.Split.MemberID}, s.accounts[t.AccountID], s.covers)
}
