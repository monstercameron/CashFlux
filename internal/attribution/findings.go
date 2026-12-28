// SPDX-License-Identifier: MIT

package attribution

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// accountMove is what one account did in the window. While its transactions are counted the amounts are in
// the account's currency; settle turns them into net-worth terms in the base currency.
type accountMove struct {
	account               domain.Account
	before, after         int64 // the balance strictly before each cutoff
	moved, flow, adjusted int64
	txnIDs                []string
	txnAbs                []int64
}

// countAccounts works out the true net-worth movement from the balances of each account.
func (r *Report) countAccounts(in Input) ([]accountMove, error) {
	moves := make([]accountMove, 0, len(in.Accounts))
	at := make(map[string]int, len(in.Accounts))
	for _, a := range in.Accounts {
		if a.CountsInNetWorth() {
			at[a.ID] = len(moves)
			moves = append(moves, accountMove{account: a, before: a.OpeningBalance.Amount, after: a.OpeningBalance.Amount})
		}
	}
	for i := range in.Txns {
		t := &in.Txns[i]
		if m, ok := at[t.AccountID]; ok {
			if what, err := moves[m].count(t, in); err != nil {
				return nil, fmt.Errorf("attribution: account %s %s: %w", t.AccountID, what, err)
			}
		}
	}
	for i := range moves {
		m := &moves[i]
		if err := m.settle(in); err != nil {
			return nil, err
		}
		var err error
		if r.NetDeltaMinor, err = money.Add(r.NetDeltaMinor, m.moved); err != nil {
			return nil, fmt.Errorf("attribution: net-worth movement total: %w", err)
		}
		if r.AdjustmentsMinor, err = money.Add(r.AdjustmentsMinor, m.adjusted); err != nil {
			return nil, fmt.Errorf("attribution: balance adjustment total: %w", err)
		}
	}
	return moves, nil
}

// count adds one transaction of the account. An error comes with the name of what is too large.
func (m *accountMove) count(t *domain.Transaction, in Input) (what string, err error) {
	amount := t.Amount.Amount
	if t.Date.Before(in.Since) {
		if m.before, err = money.Add(m.before, amount); err != nil {
			return "balance at since", err
		}
	}
	if t.Date.Before(in.Until) {
		if m.after, err = money.Add(m.after, amount); err != nil {
			return "balance at until", err
		}
	}
	if !dateutil.InRange(t.Date, in.Since, in.Until) {
		return "", nil
	}
	size, err := money.Abs(amount)
	if err != nil {
		return "transaction " + t.ID + " magnitude", err
	}
	m.txnIDs, m.txnAbs = append(m.txnIDs, t.ID), append(m.txnAbs, size)
	if in.IsAdjustment(*t) {
		m.adjusted, err = money.Add(m.adjusted, amount)
		return "adjustment flow", err
	}
	m.flow, err = money.Add(m.flow, amount)
	return "ordinary flow", err
}

// settle converts the amounts. What an account adds to net worth is its balance in the direction that
// favours the household (ledger.NetWorth's convention), so a debt that is overpaid counts as money owned.
func (m *accountMove) settle(in Input) error {
	id := m.account.ID
	var err error
	if m.moved, err = money.Sub(m.after, m.before); err != nil {
		return fmt.Errorf("attribution: account %s net-worth delta: %w", id, err)
	}
	for _, part := range []struct {
		name   string
		amount *int64
	}{{"net-worth movement", &m.moved}, {"flow sign", &m.flow}, {"adjustment sign", &m.adjusted}} {
		signed, err := money.Mul(*part.amount, m.account.InflowSign())
		if err != nil {
			return fmt.Errorf("attribution: account %s %s: %w", id, part.name, err)
		}
		converted, err := in.Rates.Convert(money.New(signed, m.account.Currency), in.Rates.Base)
		if err != nil {
			return fmt.Errorf("attribution: account %s: %w", id, err)
		}
		*part.amount = converted.Amount
	}
	if _, err := money.Abs(m.moved); err != nil {
		return fmt.Errorf("attribution: account %s converted movement magnitude: %w", id, err)
	}
	return nil
}

// evTxn is one evidence transaction candidate.
type evTxn struct {
	id          string
	amountMinor int64
	payee       string
	accountID   string
}

// window holds the income and spending behind the totals of a Report.
type window struct {
	income     []evTxn
	byCategory map[string][]evTxn
	spent      map[string]int64 // by category
	largest    evTxn            // the largest expense
}

// countWindow adds up income and spending (PeriodTotals semantics, without the adjustments).
func (r *Report) countWindow(in Input) (window, error) {
	seen := window{byCategory: map[string][]evTxn{}, spent: map[string]int64{}}
	for i := range in.Txns {
		t := &in.Txns[i]
		if !dateutil.InRange(t.Date, in.Since, in.Until) {
			continue
		}
		r.TxnCount++
		if t.IsTransfer() || !t.CountsInReports() || in.IsAdjustment(*t) {
			continue
		}
		if err := r.countCashFlow(&seen, t, in); err != nil {
			return window{}, err
		}
	}
	return seen, nil
}

func (r *Report) countCashFlow(seen *window, t *domain.Transaction, in Input) error {
	worth, err := in.Rates.Convert(t.Amount, in.Rates.Base)
	if err != nil {
		return fmt.Errorf("attribution: txn %s: %w", t.ID, err)
	}
	// Manual entries often carry only Desc ("Car payment"), and a large-expense finding with a blank
	// subject reads broken.
	ev := evTxn{id: t.ID, amountMinor: worth.Amount, payee: cmp.Or(t.Payee, t.Desc), accountID: t.AccountID}
	switch {
	case t.IsExpense(), t.IsMoneyBack(): // Money back is negative spending.
		spent, err := money.Neg(worth.Amount)
		if err != nil {
			return fmt.Errorf("attribution: txn %s converted magnitude: %w", t.ID, err)
		}
		if r.SpendingMinor, err = money.Add(r.SpendingMinor, spent); err != nil {
			return fmt.Errorf("attribution: spending total: %w", err)
		}
		if seen.spent[t.CategoryID], err = money.Add(seen.spent[t.CategoryID], spent); err != nil {
			return fmt.Errorf("attribution: category %s spending total: %w", t.CategoryID, err)
		}
		seen.byCategory[t.CategoryID] = append(seen.byCategory[t.CategoryID], ev)
		if spent > abs64(seen.largest.amountMinor) {
			seen.largest = ev
		}
	case t.IsIncome():
		if r.IncomeMinor, err = money.Add(r.IncomeMinor, worth.Amount); err != nil {
			return fmt.Errorf("attribution: income total: %w", err)
		}
		seen.income = append(seen.income, ev)
	}
	return nil
}

// newPayees returns the expenses at merchants that were never paid before the window. It is an
// expense-side awareness signal (SMART-T19's fraud/novelty rationale); a new income source is already
// the income finding's story.
func newPayees(in Input) ([]evTxn, error) {
	payeeOf := func(t *domain.Transaction) string { return strings.ToLower(strings.TrimSpace(t.Payee)) }
	first := map[string]time.Time{}
	for i := range in.Txns {
		t := &in.Txns[i]
		if payee := payeeOf(t); payee != "" && !t.IsTransfer() && !in.IsAdjustment(*t) {
			if day, known := first[payee]; !known || t.Date.Before(day) {
				first[payee] = t.Date
			}
		}
	}
	var out []evTxn
	for i := range in.Txns {
		t := &in.Txns[i]
		if !dateutil.InRange(t.Date, in.Since, in.Until) || !t.IsExpense() || in.IsAdjustment(*t) {
			continue
		}
		if payee := payeeOf(t); payee == "" || first[payee].Before(in.Since) {
			continue
		}
		worth, err := in.Rates.Convert(t.Amount, in.Rates.Base)
		if err != nil {
			return nil, fmt.Errorf("attribution: txn %s: %w", t.ID, err)
		}
		if _, err := money.Abs(worth.Amount); err != nil {
			return nil, fmt.Errorf("attribution: new-payee txn %s magnitude: %w", t.ID, err)
		}
		out = append(out, evTxn{id: t.ID, amountMinor: worth.Amount, payee: t.Payee})
	}
	return out, nil
}

// headline is the net-worth movement with all its parts.
func (r *Report) headline(flow int64) []Item {
	if r.NetDeltaMinor == 0 && r.TxnCount == 0 {
		return nil
	}
	parts := append([]Part{{Kind: PartFlow, AmountMinor: flow}}, nonZero(
		Part{Kind: PartAdjustments, AmountMinor: r.AdjustmentsMinor}, Part{Kind: PartOther, AmountMinor: r.OtherMinor})...)
	return []Item{{Kind: KindNetWorth, AmountMinor: r.NetDeltaMinor, Parts: parts, Count: r.TxnCount}}
}

func nonZero(parts ...Part) []Part {
	return slices.DeleteFunc(parts, func(p Part) bool { return p.AmountMinor == 0 })
}

// topAccount is the account that moved the most.
func topAccount(moves []accountMove) []Item {
	if len(moves) == 0 {
		return nil
	}
	top := slices.MinFunc(moves, func(a, b accountMove) int {
		return cmp.Or(larger(a.moved, b.moved), cmp.Compare(a.account.ID, b.account.ID))
	})
	if top.moved == 0 {
		return nil
	}
	return []Item{{
		Kind: KindAccount, AccountID: top.account.ID, AccountName: top.account.Name, AmountMinor: top.moved,
		Parts: nonZero(Part{Kind: PartFlow, AmountMinor: top.flow}, Part{Kind: PartAdjustments, AmountMinor: top.adjusted}),
		Count: len(top.txnIDs), TxnIDs: topEvidenceIDs(top.txnIDs, top.txnAbs),
	}}
}

// spentAndEarned are the top category, the income and an unusually large expense.
func (r *Report) spentAndEarned(seen window) []Item {
	var items []Item
	if id, spent := maxCategory(seen.spent); spent > 0 {
		behind := seen.byCategory[id]
		items = append(items, Item{Kind: KindCategory, CategoryID: id, AmountMinor: -spent, Count: len(behind), TxnIDs: topEvidence(behind)})
	}
	if r.IncomeMinor > 0 {
		items = append(items, Item{Kind: KindIncome, AmountMinor: r.IncomeMinor, Count: len(seen.income), TxnIDs: topEvidence(seen.income)})
	}
	if large := seen.largest; large.id != "" && r.SpendingMinor > 0 &&
		float64(abs64(large.amountMinor)) >= LargeTxnShare*float64(r.SpendingMinor) {
		items = append(items, Item{
			Kind: KindLargeTxn, Payee: large.payee, AccountID: large.accountID,
			AmountMinor: large.amountMinor, Count: 1, TxnIDs: []string{large.id},
		})
	}
	return items
}

// topPayee names the new merchant that was paid the most, and counts all of them.
func topPayee(fresh []evTxn) []Item {
	if len(fresh) == 0 {
		return nil
	}
	top := slices.MinFunc(fresh, byImpact)
	return []Item{{Kind: KindNewPayee, Payee: top.payee, AmountMinor: top.amountMinor, Count: len(fresh), TxnIDs: []string{top.id}}}
}

// byImpact orders evidence by its size, the largest first.
func byImpact(a, b evTxn) int {
	return cmp.Or(larger(a.amountMinor, b.amountMinor), cmp.Compare(a.id, b.id))
}

// topEvidence returns up to evidenceCap txn ids, largest magnitude first.
func topEvidence(evs []evTxn) []string {
	sorted := slices.Clone(evs)
	slices.SortStableFunc(sorted, byImpact)
	out := make([]string, min(len(sorted), evidenceCap))
	for i := range out {
		out[i] = sorted[i].id
	}
	return out
}

// topEvidenceIDs is topEvidence over parallel id/magnitude slices.
func topEvidenceIDs(ids []string, mags []int64) []string {
	evs := make([]evTxn, len(ids))
	for i := range ids {
		evs[i] = evTxn{id: ids[i], amountMinor: mags[i]}
	}
	return topEvidence(evs)
}

// maxCategory returns the category with the largest spend (ties broken by the
// lexically-smallest id so the result is deterministic).
func maxCategory(spend map[string]int64) (string, int64) {
	bestID, best := "", int64(0)
	for _, id := range slices.Sorted(maps.Keys(spend)) {
		if spend[id] > best {
			bestID, best = id, spend[id]
		}
	}
	return bestID, best
}
