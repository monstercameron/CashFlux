// SPDX-License-Identifier: MIT

package documents

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Several files can have one payment. The first one books it and the others find it there. When the first
// one is taken back, the payment passes to the next. Model: HandOver in formal/documents/Import.tla.

// heirs returns, by the id of a transaction this import added, the other import that has it too.
func (in *imported) heirs(tx *kernel.Tx) (map[string]*imported, error) {
	own := map[string]bool{}
	for _, l := range in.lines {
		if l.Done == nil || l.Done.State != StateNew {
			continue
		}
		for _, id := range l.Done.Booked {
			t, ok, err := kernel.Get(tx, kernel.Transactions, id)
			if err != nil {
				return nil, err
			}
			if ok && !in.passedOn(t) {
				own[id] = true
			}
		}
	}
	return heirsOf(tx, in.ID, own)
}

// heirsOf returns, by the id of a transaction, an import that found it there.
func heirsOf(tx *kernel.Tx, except string, own map[string]bool) (map[string]*imported, error) {
	out := map[string]*imported{}
	if len(own) == 0 {
		return out, nil
	}
	all, _, err := heads(tx)
	if err != nil {
		return nil, err
	}
	for _, h := range all {
		if h.ID == except || !h.live() {
			continue
		}
		other, err := open(tx, h.ID)
		if err != nil {
			return nil, err
		}
		for _, l := range other.lines {
			if l.Done != nil && l.Done.State == StateHere && !l.Done.documents() && own[l.Done.TransactionID] && out[l.Done.TransactionID] == nil {
				out[l.Done.TransactionID] = other
			}
		}
	}
	return out, nil
}

// inherit gives transactions to the import that has them too. The other side of a transfer goes along,
// unless a file of its own account has it. stay is how many another import has already.
func (in *imported) inherit(tx *kernel.Tx, heirs map[string]*imported, stay int) error {
	sum := stay
	for i := range in.lines {
		was := in.lines[i].Done
		if was == nil || was.State != StateNew || was.Kept {
			continue
		}
		with := []string{was.TransactionID}
		for _, id := range was.Booked {
			switch {
			case id == was.TransactionID:
			case heirs[id] == nil:
				with = append(with, id)
			default:
				sum++
				if err := heirs[id].take(tx, was, nil, id); err != nil {
					return err
				}
			}
		}
		if heir := heirs[was.TransactionID]; heir != nil {
			sum++
			if err := heir.take(tx, was, was.Joined, with...); err != nil {
				return err
			}
		}
	}
	if sum > 0 {
		tx.Notify(NoticePassed, sum)
	}
	return saveAll(tx, heirs)
}

// saveAll saves each of the imports once.
func saveAll(tx *kernel.Tx, heirs map[string]*imported) error {
	saved := map[string]bool{}
	for _, id := range sortedKeys(heirs) {
		heir := heirs[id]
		if saved[heir.ID] {
			continue
		}
		saved[heir.ID] = true
		if err := heir.save(tx); err != nil {
			return err
		}
	}
	return nil
}

// take makes transactions those of this import, the first of which one of its lines had found.
func (in *imported) take(tx *kernel.Tx, was *outcome, joined *joined, ids ...string) error {
	at := slices.IndexFunc(in.lines, func(l line) bool {
		return l.Done != nil && l.Done.State == StateHere && l.Done.TransactionID == ids[0]
	})
	if at < 0 {
		return nil
	}
	done := in.lines[at].Done
	done.State, done.Booked, done.Print, done.Joined = StateNew, ids, map[string]string{}, joined
	in.Counts.New++
	in.Counts.Here--
	for _, id := range ids {
		if print, ok := was.Print[id]; ok {
			done.Print[id] = print
		}
		t, ok, err := kernel.Get(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		if ok {
			t.SourceDocID = in.ID
			if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
				return err
			}
		}
	}
	return nil
}

// disband ends the transfers of which one side is gone and the other one stays, because a file has it. That
// side is then what the file says, as if nobody had known the transfer.
func disband(tx *kernel.Tx, gone map[string]domain.Transaction) error {
	groups := map[string]bool{}
	for _, t := range gone {
		if t.TransferGroupID != "" {
			groups[t.TransferGroupID] = true
		}
	}
	if len(groups) == 0 {
		return nil
	}
	var left []domain.Transaction
	if err := kernel.Each(tx, kernel.Transactions, func(t domain.Transaction) error {
		if groups[t.TransferGroupID] {
			left = append(left, t)
		}
		return nil
	}); err != nil || len(left) == 0 {
		return err
	}
	w, err := readWorld(tx, tx.Now())
	if err != nil {
		return err
	}
	for _, t := range left {
		if err := w.alone(tx, t); err != nil {
			return err
		}
	}
	return nil
}

// alone stores a transaction that was one side of a transfer as a payment of its own. What a person
// changed about it stays.
func (w *world) alone(tx *kernel.Tx, t domain.Transaction) error {
	t.TransferAccountID, t.TransferGroupID = "", ""
	for _, h := range w.heads {
		if h.ID != t.SourceDocID || !h.live() {
			continue
		}
		in, err := open(tx, h.ID)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(in.lines, func(l line) bool { return l.Done != nil && slices.Contains(l.Done.Booked, t.ID) })
		if at < 0 {
			break
		}
		done := in.lines[at].Done
		if before, err := kernel.Require(tx, kernel.Transactions, t.ID); err != nil {
			return err
		} else if done.Print[t.ID] == print(before) {
			t = w.asLine(t, &in.lines[at])
			done.Print[t.ID] = print(t)
			if err := in.save(tx); err != nil {
				return err
			}
		}
		break
	}
	return kernel.Put(tx, kernel.Transactions, t)
}

// asLine is a transaction the way its line would have been booked.
func (w *world) asLine(t domain.Transaction, l *line) domain.Transaction {
	v := verdict{line: l}
	v.said.Day, v.said.Text = l.Done.Day, l.Done.Text
	if l.Done.Amount != nil {
		v.said.Amount = *l.Done.Amount
	}
	v.plan = domain.Transaction{
		ID: t.ID, AccountID: t.AccountID, Date: v.said.Day, Desc: v.said.Text, Amount: t.Amount, Source: t.Source, SourceDocID: t.SourceDocID,
		Cleared: t.Cleared, ClearedAt: t.ClearedAt,
	}
	w.file(&v, w.account[t.AccountID])
	return v.plan
}
