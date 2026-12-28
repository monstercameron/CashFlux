// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
)

// draft prepares a command's entry. Its id and time stay the same when the command has to start
// over because other data arrived.
func (k *Kernel) draft(cmd Command, now time.Time) entryDraft {
	d := entryDraft{id: NewID(), at: now, undoes: cmd.undoes}
	if !d.at.After(k.entryAt) {
		d.at = k.entryAt.Add(1)
	}
	if len(cmd.undoes) > 0 {
		d.action = auditlog.ActionUndone
		if cmd.putsBack {
			d.action = auditlog.ActionRedone
		}
		d.id = auditlog.UndoID(d.action, cmd.undoes...)
	}
	return d
}

// Undo reverses a command that was just run, and nothing else. It changes nothing and returns
// ErrConflict if any record the command wrote has been changed since, or if it was undone already.
// When a record that stays would point to one that is gone, the error is also an InvalidError with
// the code of InUse. Reactions do not run; invariants do. Undoing the returned receipt is a redo.
func (k *Kernel) Undo(ctx context.Context, receipt Receipt) (Receipt, error) {
	if !receipt.Changed() {
		return Receipt{}, nil
	}
	if receipt.Final != "" {
		return Receipt{}, &InvalidError{Problems: []Problem{{Code: receipt.Final}}}
	}
	if receipt.part {
		return Receipt{}, fmt.Errorf("%w: %s was made together with others and is undone with them", ErrInternal, receipt.Command)
	}
	cmd := Command{Name: receipt.Command + ".undo", Needs: receipt.needs, putsBack: receipt.takesBack, Whole: receipt.Whole}
	if receipt.EntryID != "" {
		cmd.undoes = []string{receipt.EntryID}
	}
	cmd.Plan = func(tx *Tx) error {
		removed, changes := make(map[recordKey]bool), receipt.Changes
		if receipt.EntryID != "" {
			var err error
			if removed, changes, err = onlyOwn(tx, receipt); err != nil {
				return err
			}
		}
		for _, change := range changes {
			current, err := tx.record(change.Table, change.ID)
			if err != nil {
				return err
			}
			if !sameRecord(current, change.After) {
				return recordError(ErrConflict, change.Table, change.ID)
			}
		}
		if err := tx.reverse(changes); err != nil {
			return err
		}
		found, err := loosened(tx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(found, func(l loose) bool { return !l.absent || removed[l.to] }) {
			return fmt.Errorf("%w: %w", ErrConflict, InUse.err())
		}
		return nil
	}
	return k.Do(ctx, cmd)
}

// onlyOwn checks that a receipt has the last word on its records, and still stands. That they look
// the same is not enough: somebody can have changed them and changed them back (#594). It returns
// the records that were removed since, and the changes to take back. A record that is in the receipt and
// no longer in the entry gave way to what another device had made of it: syncengine.forgetGivenWay.
func onlyOwn(tx *Tx, receipt Receipt) (map[recordKey]bool, []Change, error) {
	entries, err := List(tx, History)
	if err != nil {
		return nil, nil, err
	}
	trail := auditlog.NewTrail(entries)
	own, ok := trail.Entry(receipt.EntryID)
	if !ok {
		return nil, nil, recordError(ErrConflict, historyTable, receipt.EntryID)
	}
	standing, undone := trail.Standing(own.ID)
	if receipt.takesBack && len(own.Undoes) > 0 {
		// The undo itself is still the last word when the change it took back stands undone by it.
		standing, undone = trail.Standing(own.Undoes[0])
		undone = !undone
	}
	if undone || standing.ID != own.ID {
		return nil, nil, recordError(ErrConflict, historyTable, own.ID)
	}
	changes := receipt.Changes
	if !own.Whole && len(own.Changes) > 0 {
		changes = slices.DeleteFunc(slices.Clone(changes), func(change Change) bool {
			return !touches(own, recordKey{change.Table, change.ID}) && len(Describe([]Change{change})) > 0
		})
	}
	removed := make(map[recordKey]bool)
	written := make(map[recordKey]bool, len(changes))
	for _, change := range changes {
		written[recordKey{change.Table, change.ID}] = true
	}
	maps.Copy(written, touchedSince(trail, entries, own))
	for _, e := range entries {
		if !e.Later(own) {
			continue
		}
		if e.Whole && trail.InForce(e) {
			return nil, nil, recordError(ErrConflict, historyTable, e.ID)
		}
		for _, change := range e.Changes {
			key := recordKey{change.Table, change.ID}
			if written[key] && trail.InForce(e) {
				return nil, nil, recordError(ErrConflict, change.Table, change.ID)
			}
			if change.Removed() {
				removed[key] = true
			}
		}
	}
	return removed, changes, nil
}

// touchedSince says of each record of own whether something may have changed it after own. The times do
// not say it alone when earlier versions made the entries, see Tx.after: another device whose clock was
// ahead has entries that are later than now, and so has this one when its clock was set back. But whatever
// came after own began with the record as own left it, and left it like that, or Undo stops because it is
// different. So the later entries were all there before when none of them began with it, or when the last of
// them left something else. formal/activity/HistoryClocks.tla shows that this is enough. What came after own
// and was taken back again has changed nothing.
func touchedSince(trail auditlog.Trail, entries []auditlog.Entry, own auditlog.Entry) map[recordKey]bool {
	touching := make(map[recordKey][]auditlog.Entry)
	for _, e := range entries {
		if !e.Later(own) {
			continue
		}
		for _, change := range e.Changes {
			key := recordKey{change.Table, change.ID}
			touching[key] = append(touching[key], e)
		}
	}
	since := make(map[recordKey]bool)
	for _, change := range own.Changes {
		key := recordKey{change.Table, change.ID}
		later := oldestFirst(touching[key])
		if cancelled(trail, key, later) || !slices.ContainsFunc(later, func(e auditlog.Entry) bool { return changeOf(e, key).Before == change.After }) {
			since[key] = false
			continue
		}
		since[key] = changeOf(later[len(later)-1], key).After == change.After
	}
	return since
}

// reverse stages the opposite of changes. Reactions stay out of it.
func (tx *Tx) reverse(changes []Change) error {
	tx.reversing = true
	for _, change := range changes {
		if err := tx.stage(change.Table, change.ID, change.Before); err != nil {
			return err
		}
	}
	return nil
}

// Reverse undoes an entry of the history, however old, together with those that have to go with it,
// or puts it back when it is undone. It is one command with one entry. agree sees what it will do and
// refuses with an error, for example because the person was shown something else. Whoever may not run
// one of the commands gets ErrForbidden, and an Obstacle gives an InvalidError. agree runs before
// anything is staged, reads what will be from the reversal's After, and must not write.
func (k *Kernel) Reverse(ctx context.Context, entryID string, agree func(tx *Tx, reversal Reversal) error) (Receipt, error) {
	reversal, err := Query(ctx, k, func(r Reader) (Reversal, error) { return ReversalOf(r, k.Now(), entryID) })
	if err != nil {
		return Receipt{}, err
	}
	if reversal.Obstacle != NoObstacle {
		return Receipt{}, reversal.err()
	}
	cmd := Command{Name: "history.undo", Needs: EditOwn, putsBack: reversal.PutsBack}
	for _, e := range reversal.Entries {
		cmd.undoes = append(cmd.undoes, e.ID)
		needs := AccessOf(e, k.Actor())
		if !k.Allows(needs) {
			return Receipt{}, fmt.Errorf("%w (%s)", k.Actor().Refusal(), e.Command)
		}
		// The undo needs what the strictest of them needed, also when it is itself undone.
		if cmd.Needs == EditOwn || needs == ManageMembers {
			cmd.Needs = needs
		}
	}
	cmd.Plan = func(tx *Tx) error {
		now, err := ReversalOf(tx, tx.Now(), entryID)
		if err != nil {
			return err
		}
		same := slices.EqualFunc(now.Entries, reversal.Entries, func(a, b auditlog.Entry) bool { return a.ID == b.ID })
		if !same || now.PutsBack != reversal.PutsBack {
			return recordError(ErrConflict, historyTable, entryID)
		}
		if now.Obstacle != NoObstacle {
			return now.err()
		}
		if err := agree(tx, now); err != nil {
			return err
		}
		if len(tx.order) > 0 {
			return fmt.Errorf("%w: the function that agrees to an undo wrote something", ErrInternal)
		}
		return tx.reverse(opposite(now.Changes))
	}
	return k.Do(ctx, cmd)
}

// opposite returns changes with before and after exchanged.
func opposite(changes []Change) []Change {
	out := make([]Change, len(changes))
	for i, c := range changes {
		out[i] = Change{Table: c.Table, ID: c.ID, Before: c.After, After: c.Before}
	}
	return out
}
