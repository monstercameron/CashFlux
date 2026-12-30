// SPDX-License-Identifier: MIT

package documents

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// Several files can have one payment. The first one books it and the others find it there. When the first
// one is taken back, the payment passes to the next. Two can also have booked it both, each on a device that
// did not know of the other, and somebody joined the two payments in Duplicates: then the file whose payment
// went into the other one has it as well. Model: HandOver in formal/documents/Import.tla.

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

// heirsOf returns, by the id of a transaction, an import that found it there, or whose own transaction was joined
// with it. An Undo may have removed the transactions already.
func heirsOf(tx *kernel.Tx, except string, own map[string]bool) (map[string]*imported, error) {
	out := map[string]*imported{}
	if len(own) == 0 {
		return out, nil
	}
	all, _, err := heads(tx)
	if err != nil {
		return nil, err
	}
	now, err := kernelread.StandsFor(tx, sortedKeys(own)...)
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
			has, err := l.Done.has(now)
			if err != nil {
				return nil, err
			}
			for _, id := range has {
				if own[id] && out[id] == nil {
					out[id] = other
				}
			}
		}
	}
	return out, nil
}

// has returns the transactions that a line of a statement stands for now, first the one on its own account.
func (done *outcome) has(now func(id string) (string, error)) ([]string, error) {
	if done == nil || done.documents() || done.State != StateHere && done.State != StateNew {
		return nil, nil
	}
	ids := []string{done.TransactionID}
	for _, id := range done.Booked {
		if id != done.TransactionID {
			ids = append(ids, id)
		}
	}
	for i, id := range ids {
		var err error
		if ids[i], err = now(id); err != nil {
			return nil, err
		}
	}
	return ids, nil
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
	now, err := kernelread.StandsFor(tx)
	if err != nil {
		return err
	}
	at := -1
	var has []string
	for i := range in.lines {
		if has, err = in.lines[i].Done.has(now); err != nil {
			return err
		}
		if slices.Contains(has, ids[0]) {
			at = i
			break
		}
	}
	if at < 0 {
		return nil
	}
	done := in.lines[at].Done
	if done.State == StateHere {
		done.State, done.Booked, done.Print, done.Joined = StateNew, ids, map[string]string{}, joined
		done.Settled = nil // The payment is the one of this file now, as it is.
		in.Counts.New++
		in.Counts.Here--
	} else {
		// Its own payment was joined with this one, which has its place from now on.
		done.TransactionID, done.Booked = has[0], slices.DeleteFunc(has, func(id string) bool { return id == "" })
		for _, id := range ids {
			if !slices.Contains(done.Booked, id) {
				done.Booked = append(done.Booked, id)
			}
		}
		if done.Joined == nil {
			done.Joined = joined
		}
	}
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
	in, l, err := importOf(tx, t)
	if err != nil {
		return err
	}
	// The side that was booked along with a line has no line of its own to go by.
	unchanged := in != nil && l.Done.TransactionID == t.ID && l.Done.Print[t.ID] == print(t)
	t.TransferAccountID, t.TransferGroupID = "", ""
	if unchanged {
		t = w.asLine(t, l)
		l.Done.Print[t.ID] = print(t)
		if err := in.save(tx); err != nil {
			return err
		}
	}
	return kernel.Put(tx, kernel.Transactions, t)
}

// importOf returns the import that booked a transaction, and the line that it is. Both are nil when no import that is
// there has it.
func importOf(r kernel.Reader, t domain.Transaction) (*imported, *line, error) {
	h, ok, err := readHead(r, t.SourceDocID)
	if err != nil || !ok || !h.live() {
		return nil, nil, err
	}
	in, err := open(r, h.ID)
	if err != nil {
		return nil, nil, err
	}
	at := slices.IndexFunc(in.lines, func(l line) bool { return l.Done != nil && slices.Contains(l.Done.Booked, t.ID) })
	if at < 0 {
		return nil, nil, nil
	}
	return in, &in.lines[at], nil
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
