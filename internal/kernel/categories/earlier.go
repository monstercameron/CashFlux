// SPDX-License-Identifier: MIT

package categories

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// doubleBudgets returns the names of live budgets that count the same spending after a change and did not before.
func doubleBudgets(b *books, all []domain.Category, afterOf func(domain.Budget) (domain.Budget, error)) ([]string, error) {
	budgets, err := kernelread.LiveBudgets(b.r)
	if err != nil {
		return nil, err
	}
	before, after := make([]map[string]bool, len(budgets)), make([]map[string]bool, len(budgets))
	for i, budget := range budgets {
		before[i] = covers(b.all, budget)
		next, err := afterOf(budget)
		if err != nil {
			return nil, err
		}
		after[i] = covers(all, next)
	}
	twice := map[string]domain.Budget{}
	for i, one := range budgets {
		for j, other := range budgets[:i] {
			if apart(one, other) || meet(before[i], before[j]) || !meet(after[i], after[j]) {
				continue
			}
			twice[one.ID], twice[other.ID] = one, other
		}
	}
	var out []string
	for _, budget := range slices.SortedFunc(maps.Values(twice), func(x, y domain.Budget) int { return inOrder(x.Name, y.Name, x.ID, y.ID) }) {
		out = append(out, budget.Name)
	}
	return out, nil
}

// afterEdit returns the category list as it would stand after saving draft on old.
func (b *books) afterEdit(old domain.Category, draft Draft) []domain.Category {
	changed := map[string]domain.Category{old.ID: filled(old, draft)}
	for _, c := range b.along(old, draft.Kind) {
		changed[c.ID] = c
	}
	out := make([]domain.Category, len(b.all))
	for i, c := range b.all {
		if next, ok := changed[c.ID]; ok {
			c = next
		}
		out[i] = c
	}
	return out
}

// afterMergeTxns returns a copy of b.transactions with merged category ids replaced as moveRows does.
func (m *merging) afterMergeTxns() []domain.Transaction {
	target, hasTarget := m.byID[m.into.ID]
	if m.isNew {
		target, hasTarget = m.into, true
	}
	out := slices.Clone(m.transactions)
	for i, t := range out {
		if !slices.Contains(named(t), m.from.ID) {
			continue
		}
		if t.IsTransfer() {
			t.ClearTransferExtras()
		} else {
			if t.CategoryID == m.from.ID {
				if t.HasSplits() || (hasTarget && !t.CategoryFits(target.Kind)) {
					t.CategoryID = ""
				} else {
					t.CategoryID = m.into.ID
				}
			}
			if len(t.Splits) > 0 {
				t.Splits = slices.Clone(t.Splits)
				for j := range t.Splits {
					if t.Splits[j].CategoryID == m.from.ID {
						if hasTarget && !t.CategoryFits(target.Kind) {
							t.Splits[j].CategoryID = ""
						} else {
							t.Splits[j].CategoryID = m.into.ID
						}
					}
				}
			}
		}
		out[i] = t
	}
	return out
}

type monthSpend struct {
	amount  int64
	missing map[string]bool
}

// earlierBudgets returns budgets (including ended ones, for months before they ended) whose spending
// in at least one finished month changes after applying the proposed category tree (and optional
// rewritten transactions for a merge).
func earlierBudgets(b *books, afterCats []domain.Category, afterTxns []domain.Transaction, afterOf func(domain.Budget) (domain.Budget, error)) ([]EarlierBudget, error) {
	budgets, err := kernelread.BudgetsWithRemoved(b.r)
	if err != nil || len(budgets) == 0 {
		return nil, err
	}
	settings, err := kernel.Settings(b.r)
	if err != nil {
		return nil, err
	}
	links, err := kernel.List(b.r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	accounts, err := kernel.ByID(b.r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	rates := settings.RatesIn(settings.BaseCurrency)
	thisMonth := monthStart(b.today)
	beforeCounter := counted.NewAsOf(b.transactions, links, rates, b.today)
	afterCounter := beforeCounter
	txnsAfter := b.transactions
	if afterTxns != nil {
		afterCounter = counted.NewAsOf(afterTxns, links, rates, b.today)
		txnsAfter = afterTxns
	}
	var out []EarlierBudget
	for _, bud := range budgets {
		if bud.Direction == domain.DirectionSave {
			continue
		}
		next, err := afterOf(bud)
		if err != nil {
			return nil, err
		}
		beforeCov := covers(b.all, bud)
		afterCov := covers(afterCats, next)
		if afterTxns == nil && maps.Equal(beforeCov, afterCov) {
			continue
		}
		beforeBy, err := spendByMonth(b.transactions, beforeCounter, bud, beforeCov, accounts, thisMonth)
		if err != nil {
			return nil, err
		}
		afterBy, err := spendByMonth(txnsAfter, afterCounter, next, afterCov, accounts, thisMonth)
		if err != nil {
			return nil, err
		}
		if changed, ok := latestDiff(bud.Name, rates.Base, beforeBy, afterBy); ok {
			out = append(out, changed)
		}
	}
	slices.SortFunc(out, func(x, y EarlierBudget) int { return inOrder(x.Name, y.Name, "", "") })
	return out, nil
}

func monthStart(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func spendByMonth(txns []domain.Transaction, counter counted.Counter, bud domain.Budget, cov map[string]bool, accounts map[string]domain.Account, thisMonth time.Time) (map[time.Time]monthSpend, error) {
	out := map[time.Time]monthSpend{}
	start := time.Time{}
	if !bud.EffectiveFrom.IsZero() {
		start = monthStart(bud.EffectiveFrom)
	}
	end := thisMonth
	if !bud.EndedOn.IsZero() {
		if ended := monthStart(bud.EndedOn); ended.Before(end) {
			end = ended
		}
	}
	for i := range txns {
		t := &txns[i]
		m := monthStart(t.Date)
		if !m.Before(end) || (!start.IsZero() && m.Before(start)) {
			continue
		}
		entry, err := counter.Count(*t)
		if err != nil {
			return nil, err
		}
		if entry.Kind != counted.Spent {
			continue
		}
		acct := accounts[t.AccountID]
		for _, line := range entry.Lines {
			if !cov[line.CategoryID] {
				continue
			}
			if bud.Scope == domain.ScopeIndividual && bud.OwnerID != "" && !t.LineBelongsTo(line.Split, acct, bud.OwnerID) {
				continue
			}
			s := out[m]
			if entry.NoRate {
				if s.missing == nil {
					s.missing = map[string]bool{}
				}
				s.missing[entry.Own.Currency] = true
			} else {
				delta, err := money.Sub(s.amount, line.Value.Amount)
				if err != nil {
					return nil, err
				}
				s.amount = delta
			}
			out[m] = s
		}
	}
	return out, nil
}

func latestDiff(name, base string, before, after map[time.Time]monthSpend) (EarlierBudget, bool) {
	months := map[time.Time]bool{}
	for m := range before {
		months[m] = true
	}
	for m := range after {
		months[m] = true
	}
	sorted := slices.SortedFunc(maps.Keys(months), time.Time.Compare)
	for i := len(sorted) - 1; i >= 0; i-- {
		m := sorted[i]
		b, a := before[m], after[m]
		if b.amount == a.amount && maps.Equal(b.missing, a.missing) {
			continue
		}
		missing := map[string]bool{}
		maps.Copy(missing, b.missing)
		maps.Copy(missing, a.missing)
		return EarlierBudget{
			Name:    name,
			Month:   m,
			Before:  money.New(b.amount, base),
			After:   money.New(a.amount, base),
			Missing: slices.Sorted(maps.Keys(missing)),
		}, true
	}
	return EarlierBudget{}, false
}
