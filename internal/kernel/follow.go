// SPDX-License-Identifier: MIT

package kernel

import (
	"fmt"
	"slices"
	"time"
)

// Follow runs do, which is work that a reaction adds to a command, and then the reactions that had their turn before
// that one, as if do were the next command: they get only what do changed. Without it nobody would look at that,
// because each reaction runs once, and running one again on everything would count the rest twice.
func (tx *Tx) Follow(do func() error, reactions []Hook) error {
	if tx.following {
		return fmt.Errorf("%w: a reaction that follows another has followers of its own", ErrInternal)
	}
	last, followed := tx.last, tx.followed
	defer func() { tx.last, tx.followed = last, followed }()
	tx.last, tx.followed = tx.staged(), append([]Hook{}, reactions...)
	if err := do(); err != nil {
		return err
	}
	return tx.look(tx.last, reactions)
}

// Settle lets the reactions follow what was staged so far, as if a command ended here and the next one began, so that
// what comes after sees all that belongs to it. Those that follow the whole command, or the work of a Follow that this
// is a part of, then only get what is staged after it.
func (tx *Tx) Settle() error {
	switch {
	case tx.following || tx.sealed || tx.reacting && tx.followed == nil:
		return fmt.Errorf("%w: a reaction or an invariant settles nothing", ErrInternal)
	case tx.followed != nil:
		if err := tx.look(tx.last, tx.followed); err != nil {
			return err
		}
		tx.last = tx.staged()
		return nil
	}
	if err := tx.view.k.react(tx); err != nil {
		return err
	}
	tx.from = tx.staged()
	return nil
}

// look runs reactions on what was staged after earlier.
func (tx *Tx) look(earlier map[recordKey]*staged, reactions []Hook) error {
	outer := tx.from
	tx.from, tx.following = earlier, true
	defer func() { tx.from, tx.following = outer, false }()
	for _, hook := range reactions {
		if !tx.concerns(hook) {
			continue
		}
		if err := hook.waiting().Run(tx); err != nil {
			return fmt.Errorf("%s: %w", hook.Name, err)
		}
	}
	return nil
}

// concerns reports whether a table that hook looks at has changed.
func (tx *Tx) concerns(hook Hook) bool {
	return slices.ContainsFunc(tx.order, func(s *staged) bool {
		return slices.Contains(hook.Tables, s.table) && !sameRecord(s.beforeIn(tx.from), s.after)
	})
}

// Attempt runs do, and takes back all that it staged and said when it does not say to keep that. An error gives up the
// whole command, as everywhere in a plan.
func (tx *Tx) Attempt(do func() (keep bool, err error)) error {
	order, notices, again := len(tx.order), len(tx.notices), len(tx.journal)
	from, last := tx.from, tx.last
	tx.attempts++
	keep, err := do()
	if tx.attempts--; !keep && err == nil {
		for _, r := range slices.Backward(tx.journal[again:]) {
			r.record.after = r.was
		}
		for _, s := range tx.order[order:] {
			delete(tx.byKey, s.recordKey)
		}
		tx.order, tx.notices, tx.from, tx.last = tx.order[:order], tx.notices[:notices], from, last
		tx.journal = tx.journal[:again]
	}
	if tx.attempts == 0 {
		tx.journal = nil
	}
	return err
}

// Rehearse runs do as a part of a command would run it and changes nothing, so that a query can say what a command
// would do by the same code. now is the clock's. What do stages is gone when it returns.
func Rehearse(r Reader, now time.Time, do func(*Tx) error) error {
	tx, inside := r.(*Tx)
	if !inside {
		view, ok := r.(*View)
		if !ok {
			return fmt.Errorf("%w: there is nothing to rehearse on", ErrInternal)
		}
		yields := view.noChunk
		defer func() { view.noChunk = yields }()
		return do(newTx(view, view.k.Actor(), now))
	}
	return tx.Attempt(func() (bool, error) { return false, do(tx) })
}
