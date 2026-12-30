// SPDX-License-Identifier: MIT

package duplicates

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
)

// oneOffKey is where it is stored which transactions are left out of regular spending.
const oneOffKey = "regularSpendOverrides.v1"

// write does what the plan says. What points at an entry that goes away is moved first: other areas
// follow a deleted transaction, and would take the links away with it.
func (p *plan) write(tx *kernel.Tx, copies dedupe.Copies) error {
	for _, t := range p.after {
		if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
			return err
		}
	}
	for _, move := range []func(*kernel.Tx) error{p.moveLinks, p.moveDebts, p.moveContributions, p.moveOneOffs, p.moveDecisions, p.moveSaid, p.moveTasks, p.moveSplits, p.leaveTrail} {
		if err := move(tx); err != nil {
			return err
		}
	}
	for _, t := range p.before {
		if !p.gone(t.ID) {
			continue
		}
		if _, err := kernel.Delete(tx, kernel.Transactions, t.ID); err != nil {
			return err
		}
	}
	var gone, rest []string
	for _, e := range copies.Entries {
		switch {
		case e.ID() == p.stays.ID():
		case slices.ContainsFunc(p.ticked, func(t dedupe.Entry) bool { return t.ID() == e.ID() }):
			gone = append(gone, e.ID())
		default:
			rest = append(rest, e.ID())
		}
	}
	return passApart(tx, p.stays.ID(), gone, rest)
}

// now returns the transaction that has the place of the given one after the plan.
func (p *plan) now(id string) string {
	if into, gone := p.into[id]; gone {
		return into
	}
	return id
}

// moved returns the ids after the plan, each once.
func (p *plan) moved(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id = p.now(id); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func (p *plan) isGone(ids []string) bool { return slices.ContainsFunc(ids, p.gone) }

// involved reports whether one of the transactions is in a ticked entry.
func (p *plan) involved(ids []string) bool {
	return slices.ContainsFunc(ids, func(id string) bool {
		return slices.ContainsFunc(p.ticked, func(e dedupe.Entry) bool { return e.Has(id) })
	})
}

// moveLinks points the links of the ticked entries at the one that stays. A payment pays one due date,
// so only the chosen one is kept.
func (p *plan) moveLinks(tx *kernel.Tx) error {
	var order *domain.TxnLink
	for _, link := range p.links {
		if !p.involved(link.TxnIDs) {
			continue
		}
		next, keep := link, true
		next.TxnIDs = p.moved(link.TxnIDs)
		switch link.Kind {
		case domain.TxnLinkBillMatch:
			keep = p.merged.due != nil && p.merged.due.ID == link.ID
		case domain.TxnLinkEventTxn:
			next.ID = domain.EventLink(link.EventID, next.Primary(), link.CreatedAt).ID
		case domain.TxnLinkRefundPair:
			next, keep = p.refundLink(link)
		case domain.TxnLinkOrderGroup:
			if order != nil { // one purchase now, of all their transactions
				next = *order
				next.TxnIDs = p.moved(append(slices.Clone(order.TxnIDs), link.TxnIDs...))
				if _, err := kernel.Delete(tx, kernel.TxnLinks, link.ID); err != nil {
					return err
				}
			}
			if keep = len(next.TxnIDs) > 1; keep {
				order = &next
			}
		}
		if err := put(tx, link, next, keep); err != nil {
			return err
		}
	}
	return nil
}

// refundLink returns the link of a refund after the plan, and whether it still is one.
func (p *plan) refundLink(link domain.TxnLink) (domain.TxnLink, bool) {
	link.TxnIDs = p.moved(link.TxnIDs)
	if len(link.TxnIDs) != 2 {
		return link, false
	}
	link.ID = domain.RefundLink(link.TxnIDs[0], link.TxnIDs[1], link.CreatedAt).ID
	return link, true
}

// refundLinks returns the links of refunds as they will be, in the order of their ids.
func (p *plan) refundLinks() []domain.TxnLink {
	after := map[string]domain.TxnLink{}
	for _, link := range p.links {
		if link.Kind != domain.TxnLinkRefundPair {
			continue
		}
		if p.involved(link.TxnIDs) {
			next, keep := p.refundLink(link)
			if !keep {
				continue
			}
			link = next
		}
		after[link.ID] = link
	}
	out := make([]domain.TxnLink, 0, len(after))
	for _, id := range slices.Sorted(maps.Keys(after)) {
		out = append(out, after[id])
	}
	return out
}

// put replaces a link. Two entries can have been linked with the same record; one link stays then.
func put(tx *kernel.Tx, link, next domain.TxnLink, keep bool) error {
	if !keep || next.ID != link.ID {
		if _, err := kernel.Delete(tx, kernel.TxnLinks, link.ID); err != nil {
			return err
		}
	}
	if !keep {
		return nil
	}
	return kernel.Put(tx, kernel.TxnLinks, next)
}

// moveDebts keeps the chosen record of a payment on a debt.
func (p *plan) moveDebts(tx *kernel.Tx) error {
	for _, payment := range p.debts {
		if !p.involved(payment.TransactionIDs) {
			continue
		}
		if p.merged.debt == nil || p.merged.debt.ID != payment.ID {
			if _, err := kernel.Delete(tx, kernel.DebtPayments, payment.ID); err != nil {
				return err
			}
			continue
		}
		payment.TransactionIDs = p.moved(payment.TransactionIDs)
		if err := kernel.Put(tx, kernel.DebtPayments, payment); err != nil {
			return err
		}
	}
	return nil
}

func (p *plan) moveContributions(tx *kernel.Tx) error {
	all, err := goalbook.All(tx, tx.Today())
	if err != nil {
		return err
	}
	for _, goal := range all {
		changed := false
		goal.Contributions = slices.Clone(goal.Contributions)
		for i, c := range goal.Contributions {
			if p.gone(c.TxnID) {
				goal.Contributions[i].TxnID, changed = p.now(c.TxnID), true
			}
		}
		if !changed {
			continue
		}
		if err := goalbook.Put(tx, goal); err != nil {
			return err
		}
	}
	return nil
}

func (p *plan) moveOneOffs(tx *kernel.Tx) error {
	text, found, err := kernel.Value(tx, kernel.Values, oneOffKey)
	if err != nil || !found || text == "" {
		return err
	}
	var kept domain.RegularSpendOverrides
	if err := json.Unmarshal([]byte(text), &kept); err != nil {
		return fmt.Errorf("duplicates: read what is left out of regular spending: %w", err)
	}
	if !p.isGone(kept.OneOffTransactionIDs) {
		return nil
	}
	kept.OneOffTransactionIDs = p.moved(kept.OneOffTransactionIDs)
	raw, err := json.Marshal(kept)
	if err != nil {
		return fmt.Errorf("duplicates: write what is left out of regular spending: %w", err)
	}
	return kernel.SetValue(tx, kernel.Values, oneOffKey, string(raw))
}

// moveDecisions keeps what a decision to transfer money knew of: the entry that stays was there already
// when one of its copies was.
func (p *plan) moveDecisions(tx *kernel.Tx) error {
	all, err := kernel.List(tx, kernel.Earmarks)
	if err != nil {
		return err
	}
	for _, e := range all {
		if !p.isGone(e.KnownTxnIDs) {
			continue
		}
		e.KnownTxnIDs = p.moved(e.KnownTxnIDs)
		if err := kernel.Put(tx, kernel.Earmarks, e); err != nil {
			return err
		}
	}
	return nil
}

// moveSaid keeps what was in a balance that somebody said.
func (p *plan) moveSaid(tx *kernel.Tx) error {
	for _, row := range p.stays.Rows() {
		account, err := kernel.Require(tx, kernel.Accounts, row.AccountID)
		if err != nil {
			return err
		}
		if now := p.knowing(account); !slices.EqualFunc(now.SaidBalances, account.SaidBalances, domain.SaidBalance.Is) {
			if err := kernel.Put(tx, kernel.Accounts, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// knowing is an account of which each balance that had one of the copies has the entry that stays.
func (p *plan) knowing(account domain.Account) domain.Account {
	account.SaidBalances = slices.Clone(account.SaidBalances)
	for i, said := range account.SaidBalances {
		if p.isGone(said.KnownTxnIDs) {
			account.SaidBalances[i].KnownTxnIDs = p.moved(said.KnownTxnIDs)
		}
	}
	return account
}

func (p *plan) moveTasks(tx *kernel.Tx) error {
	tasks, err := kernel.List(tx, kernel.Tasks)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.RelatedType != domain.RelatedTransaction || !p.gone(task.RelatedID) {
			continue
		}
		task.RelatedID = p.now(task.RelatedID)
		if err := kernel.Put(tx, kernel.Tasks, task); err != nil {
			return err
		}
	}
	return nil
}

// moveSplits keeps what the household shares with the payment that stays, so that nobody splits it a
// second time. A payment is split once: a second cost loses its payment, as when one is deleted.
func (p *plan) moveSplits(tx *kernel.Tx) error {
	costs, err := kernel.List(tx, kernel.SharedExpenses)
	if err != nil {
		return err
	}
	split := make(map[string]bool)
	for _, cost := range costs {
		split[cost.TransactionID] = true
	}
	for _, cost := range costs {
		into := p.now(cost.TransactionID)
		if cost.TransactionID == "" || into == cost.TransactionID || split[into] {
			continue
		}
		cost.TransactionID, split[into] = into, true
		if err := kernel.Put(tx, kernel.SharedExpenses, cost); err != nil {
			return err
		}
	}
	return nil
}

// leaveTrail notes where the entries went, so that the next file with the same line does not bring them
// back.
func (p *plan) leaveTrail(tx *kernel.Tx) error {
	for _, t := range p.before {
		if !p.gone(t.ID) {
			continue
		}
		text, err := importtrail.Gone{At: tx.Now(), Into: p.now(t.ID)}.Text()
		if err != nil {
			return err
		}
		if err := kernel.SetValue(tx, kernel.Values, importtrail.Name(t.ID), text); err != nil {
			return err
		}
	}
	return nil
}
