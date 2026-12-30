// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// oneOffKey is where it is stored which transactions are left out of regular spending.
const oneOffKey = "regularSpendOverrides.v1"

// choose returns the transactions of the refs, each once, as they were shown.
func choose(tx *kernel.Tx, refs []Ref) ([]domain.Transaction, error) {
	if len(refs) == 0 {
		return nil, problem("transactions", ProblemNothingChosen)
	}
	seen := map[string]bool{}
	var out []domain.Transaction
	for _, ref := range refs {
		if seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		t, err := kernel.RequireStamp(tx, kernel.Transactions, ref.ID, ref.Stamp)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// withSides adds the other side of each transfer.
func (b *books) withSides(rows []domain.Transaction) ([]domain.Transaction, error) {
	seen := map[string]bool{}
	for _, t := range rows {
		seen[t.ID] = true
	}
	out := slices.Clone(rows)
	for _, t := range rows {
		other, ok, err := b.otherSide(t.ID)
		if err != nil {
			return nil, err
		}
		if ok && !seen[other.ID] {
			seen[other.ID] = true
			out = append(out, other)
		}
	}
	return out, nil
}

func (s service) Refs(ctx context.Context, transactionIDs []string) ([]Ref, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Ref, error) {
		var out []Ref
		for _, id := range transactionIDs {
			stamp, err := kernel.StampOf(r, kernel.Transactions, id)
			if err != nil {
				return nil, err
			}
			if stamp != "" {
				out = append(out, Ref{ID: id, Stamp: stamp})
			}
		}
		return out, nil
	})
}

func (s service) Remove(ctx context.Context, transactions []Ref) (kernel.Receipt, error) {
	return s.change(ctx, "remove", func(tx *kernel.Tx, b *books) error {
		rows, err := choose(tx, transactions)
		if err != nil {
			return err
		}
		all, err := b.withSides(rows)
		if err != nil {
			return err
		}
		for _, t := range all {
			if _, err := kernel.Delete(tx, kernel.Transactions, t.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

// unlink follows transactions that are gone, became a transfer or turned their direction around: what
// they were linked as is not true any more. The correction of an old debt turns how an entry was written down,
// not what it was, so that its links stay, except those of a refund that turned out to be a purchase. Whoever deletes a transaction, nothing that points at it
// stays. The matches of bills are dropped by the area of bills when a transaction is deleted.
func unlink(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	gone, turned, corrected := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, d := range deltas {
		switch {
		case d.After == nil:
			gone[d.ID] = true
		case d.Before == nil:
		case domain.CorrectsSign(*d.Before, *d.After):
			corrected[d.ID] = true
		case d.After.IsTransfer() && !d.Before.IsTransfer(),
			!d.After.IsTransfer() && d.After.Amount.IsNegative() != d.Before.Amount.IsNegative():
			turned[d.ID] = true
		}
	}
	if err := release(tx, gone, turned); err != nil || len(corrected) == 0 {
		return err
	}
	return dropWrongRefunds(tx, corrected)
}

// dropWrongRefunds deletes the links of refunds among these transactions that no longer hold.
func dropWrongRefunds(tx *kernel.Tx, corrected map[string]bool) error {
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	for _, link := range links {
		if link.Kind != domain.TxnLinkRefundPair || len(link.TxnIDs) != 2 || !corrected[link.TxnIDs[0]] && !corrected[link.TxnIDs[1]] {
			continue
		}
		purchase, _, err := kernel.Get(tx, kernel.Transactions, link.TxnIDs[0])
		if err != nil {
			return err
		}
		refund, _, err := kernel.Get(tx, kernel.Transactions, link.TxnIDs[1])
		if err != nil {
			return err
		}
		if txnlinks.RefundHolds(purchase, refund) {
			continue
		}
		if _, err := kernel.Delete(tx, kernel.TxnLinks, link.ID); err != nil {
			return err
		}
	}
	return nil
}

// freeRefunds takes the amount out of the links of refunds that earlier versions kept with what they had worked out,
// when a payment they are about changes: from then on it follows the payments. One that a person typed stays.
func freeRefunds(tx *kernel.Tx) error {
	payments, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	links, err := kernel.Deltas(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(payments, func(d kernel.Delta[domain.Transaction]) bool {
		return d.Before != nil && (d.After == nil || d.After.Amount != d.Before.Amount)
	}) && !slices.ContainsFunc(links, func(d kernel.Delta[domain.TxnLink]) bool {
		return d.After == nil && d.Before.Kind == domain.TxnLinkRefundPair
	}) {
		return nil
	}
	then, err := kernel.List(tx.Before(), kernel.TxnLinks)
	if err != nil {
		return err
	}
	_, freed, err := kernelread.WorkedOutRefunds(tx.Before(), then)
	if err != nil {
		return err
	}
	for _, id := range freed {
		link, ok, err := kernel.Get(tx, kernel.TxnLinks, id)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		link.Amount = money.Money{}
		if err := kernel.Put(tx, kernel.TxnLinks, link); err != nil {
			return err
		}
	}
	return nil
}

// Forget takes transactions that are gone out of what they were linked with.
func Forget(tx *kernel.Tx, gone map[string]bool) error { return release(tx, gone, nil) }

func release(tx *kernel.Tx, gone, turned map[string]bool) error {
	if len(gone)+len(turned) == 0 {
		return nil
	}
	if err := dropLinks(tx, gone, turned); err != nil {
		return err
	}
	if err := dropDebtPayments(tx, func(id string) bool { return gone[id] || turned[id] }); err != nil {
		return err
	}
	if len(gone) == 0 {
		return nil
	}
	if err := dropOneOffs(tx, gone); err != nil {
		return err
	}
	return dropAsides(tx, gone)
}

// dropLinks takes transactions out of what they were linked with. A purchase of several transactions
// goes on with the rest, as long as there are two.
func dropLinks(tx *kernel.Tx, gone, turned map[string]bool) error {
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	for _, link := range links {
		out := func(id string) bool { return gone[id] || turned[id] && link.Kind != domain.TxnLinkEventTxn }
		if !slices.ContainsFunc(link.TxnIDs, out) {
			continue
		}
		if err := leave(tx, link, out); err != nil {
			return err
		}
	}
	return nil
}

// leave takes transactions out of a link, and deletes the link when too little is left of it.
func leave(tx *kernel.Tx, link domain.TxnLink, out func(string) bool) error {
	rest := slices.DeleteFunc(slices.Clone(link.TxnIDs), out)
	if link.Kind == domain.TxnLinkOrderGroup && len(rest) > 1 {
		link.TxnIDs = rest
		return kernel.Put(tx, kernel.TxnLinks, link)
	}
	_, err := kernel.Delete(tx, kernel.TxnLinks, link.ID)
	return err
}

func dropDebtPayments(tx *kernel.Tx, out func(string) bool) error {
	payments, err := kernel.List(tx, kernel.DebtPayments)
	if err != nil {
		return err
	}
	for _, p := range payments {
		if slices.ContainsFunc(p.TransactionIDs, out) {
			// The division into interest and principal was for the whole of it.
			if _, err := kernel.Delete(tx, kernel.DebtPayments, p.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func dropOneOffs(tx *kernel.Tx, gone map[string]bool) error {
	raw, _, err := kernel.Value(tx, kernel.Values, oneOffKey)
	if err != nil {
		return err
	}
	var left domain.RegularSpendOverrides
	if json.Unmarshal([]byte(raw), &left) != nil {
		return nil // nothing is set, or nobody can read it and it names no transaction any more
	}
	before := len(left.OneOffTransactionIDs)
	left.OneOffTransactionIDs = slices.DeleteFunc(left.OneOffTransactionIDs, func(id string) bool { return gone[id] })
	if len(left.OneOffTransactionIDs) == before {
		return nil
	}
	data, err := json.Marshal(left)
	if err != nil {
		return fmt.Errorf("transactions: write what is left out of regular spending: %w", err)
	}
	return kernel.SetValue(tx, kernel.Values, oneOffKey, string(data))
}

func dropAsides(tx *kernel.Tx, gone map[string]bool) error {
	asides, err := readAsides(tx)
	if err != nil {
		return err
	}
	before := len(asides)
	for id := range gone {
		asides.Reopen(id)
	}
	if len(asides) == before {
		return nil
	}
	return saveAsides(tx, asides)
}
