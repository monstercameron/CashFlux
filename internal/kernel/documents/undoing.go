// SPDX-License-Identifier: MIT

package documents

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// An import can also end with an Undo on the Activity page, long after other files were added. Then the same
// holds as when it is taken back: what another file has too stays and passes to that file, and what the import
// had been given by another one goes with it. Without such files an Undo puts back exactly what was there.
// Model: Undo, HandOver and GoneAgain in formal/documents/Import.tla.

// EarlyReactions returns the consequences that have to run before those of every other area: these look at the
// transactions that an Undo leaves, and passOn decides which ones they are.
func EarlyReactions() []kernel.Hook {
	return []kernel.Hook{{Name: "documents.passOn", Tables: []string{kernel.Documents.Table()}, Run: passOn, Mends: true}}
}

// passOn hands the transactions of the imports that an Undo ends to the imports that have them too.
func passOn(tx *kernel.Tx) error {
	if !tx.Undoing() {
		return nil
	}
	deltas, err := kernel.Deltas(tx, kernel.Documents)
	if err != nil {
		return err
	}
	for _, d := range deltas {
		if d.Before == nil {
			continue
		}
		was, found, err := readHead(tx.Before(), d.ID)
		if err != nil {
			return err
		}
		is, _, err := readHead(tx, d.ID)
		if err != nil {
			return err
		}
		if !found || !was.live() || is.live() {
			continue
		}
		in, err := open(tx.Before(), d.ID)
		if err != nil {
			return err
		}
		if err := in.undone(tx); err != nil {
			return err
		}
	}
	return nil
}

// undone finishes an Undo that ends this import. in is the import as it was before.
func (in *imported) undone(tx *kernel.Tx) error {
	own, err := in.had(tx)
	if err != nil {
		return err
	}
	ids := make(map[string]bool, len(own))
	for id := range own {
		ids[id] = true
	}
	heirs, err := heirsOf(tx, in.ID, ids)
	if err != nil {
		return err
	}
	stay := in.staying(heirs)
	if err := keepAsBefore(tx, own, stay); err != nil {
		return err
	}
	if err := in.inherit(tx, heirs, 0); err != nil {
		return err
	}
	if err := in.leave(tx, own, stay); err != nil {
		return err
	}
	if err := in.unsettle(tx, true); err != nil {
		return err
	}
	return endHalves(tx)
}

// endHalves ends the transfers of which this Undo took one side away while the other one stays: the payment of a
// file stays, and the side that somebody had made for it later went with that change.
func endHalves(tx *kernel.Tx) error {
	changed, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	gone := map[string]domain.Transaction{}
	for _, d := range changed {
		if d.After == nil {
			gone[d.ID] = *d.Before
		}
	}
	return disband(tx, gone)
}

// had returns the transactions of this import before the Undo. One that somebody had deleted before this
// import brought it again is not among them: the Undo deletes it again, whatever file has it. Neither is one that the
// Undo leaves there without this import, as it was before.
func (in *imported) had(tx *kernel.Tx) (map[string]domain.Transaction, error) {
	own, deleted := map[string]domain.Transaction{}, kernelread.Gone(tx)
	for _, l := range in.lines {
		if l.Done == nil || l.Done.State != StateNew || l.Done.Kept {
			continue
		}
		for _, id := range l.Done.Booked {
			t, there, err := kernel.Get(tx.Before(), kernel.Transactions, id)
			if err != nil {
				return nil, err
			}
			_, again, err := deleted(id)
			if err != nil {
				return nil, err
			}
			now, stays, err := kernel.Get(tx, kernel.Transactions, id)
			if err != nil {
				return nil, err
			}
			if there && !again && !in.passedOn(t) && (!stays || now.SourceDocID == in.ID) {
				own[id] = t
			}
		}
	}
	return own, nil
}

// staying returns the transactions that stay when these imports get theirs. The other side of a transfer goes along.
func (in *imported) staying(heirs map[string]*imported) map[string]bool {
	stay := map[string]bool{}
	for _, l := range in.lines {
		if l.Done == nil || l.Done.State != StateNew || l.Done.Kept {
			continue
		}
		for _, id := range l.Done.Booked {
			if heirs[id] != nil || heirs[l.Done.TransactionID] != nil {
				stay[id] = true
			}
		}
	}
	return stay
}

// keepAsBefore gives the transactions that stay back what an Undo took from them: themselves, the payment that
// one of them had made the other side of a transfer, and the links between those that are there, such as the
// bill that one pays.
func keepAsBefore(tx *kernel.Tx, own map[string]domain.Transaction, stay map[string]bool) error {
	groups, kept := map[string]bool{}, map[string]bool{}
	for id := range stay {
		if t, ok := own[id]; ok {
			kept[id] = true
			if t.TransferGroupID != "" {
				groups[t.TransferGroupID] = true
			}
		}
	}
	if len(kept) == 0 {
		return nil
	}
	changed, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	for _, d := range changed {
		if d.Before == nil || !kept[d.ID] && (d.After == nil || !groups[d.Before.TransferGroupID]) {
			continue
		}
		kept[d.ID] = true
		if err := kernel.Put(tx, kernel.Transactions, *d.Before); err != nil {
			return err
		}
	}
	return keepLinks(tx, kept)
}

// keepLinks puts the links of these transactions back as they were before the Undo. One with a transaction that
// is gone stays the way the Undo left it.
func keepLinks(tx *kernel.Tx, kept map[string]bool) error {
	links, err := kernel.Deltas(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	of := func(link *domain.TxnLink) bool {
		return link != nil && slices.ContainsFunc(link.TxnIDs, func(id string) bool { return kept[id] })
	}
	for _, d := range links {
		if !of(d.Before) && !of(d.After) {
			continue
		}
		if d.Before == nil {
			if _, err := kernel.Delete(tx, kernel.TxnLinks, d.ID); err != nil {
				return err
			}
			continue
		}
		whole := true
		for _, id := range d.Before.TxnIDs {
			_, there, err := kernel.Get(tx, kernel.Transactions, id)
			if err != nil {
				return err
			}
			whole = whole && there
		}
		if whole {
			if err := kernel.Put(tx, kernel.TxnLinks, *d.Before); err != nil {
				return err
			}
		}
	}
	return nil
}

// leave does what follows when the other transactions are gone with this import. It removes those that are still
// there because another import had passed them to it, so that the change that is undone did not add them. What a
// person changed since stays and belongs to no import any more.
func (in *imported) leave(tx *kernel.Tx, own map[string]domain.Transaction, stay map[string]bool) error {
	gone := map[string]domain.Transaction{}
	removed, changed := 0, 0
	for _, id := range sortedKeys(own) {
		if stay[id] {
			continue
		}
		t, there, err := kernel.Get(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		switch {
		case !there:
			gone[id] = own[id]
		case t.SourceDocID != in.ID:
		case in.printOf(id) != print(t):
			changed++
			t.SourceDocID = ""
			err = kernel.Put(tx, kernel.Transactions, t)
		default:
			removed++
			gone[id] = t
			_, err = kernel.Delete(tx, kernel.Transactions, id)
		}
		if err != nil {
			return err
		}
	}
	if removed > 0 {
		tx.Notify(NoticeTakenBack, removed)
	}
	if changed > 0 {
		tx.Notify(noticeKept, changed)
	}
	return in.settle(tx, gone)
}

// printOf returns what a transaction looked like when this import booked it.
func (in *imported) printOf(id string) string {
	for _, l := range in.lines {
		if l.Done != nil && slices.Contains(l.Done.Booked, id) {
			return l.Done.Print[id]
		}
	}
	return ""
}
