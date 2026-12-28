// SPDX-License-Identifier: MIT

package kernel

import (
	"fmt"
	"slices"
)

// Follow runs do, which is work that a reaction adds to a command, and then the reactions that had their turn before
// that one, as if do were the next command: they get only what do changed. Without it nobody would look at that,
// because each reaction runs once, and running one again on everything would count the rest twice.
func (tx *Tx) Follow(do func() error, reactions []Hook) error {
	if tx.from != nil {
		return fmt.Errorf("%w: a reaction that follows another has followers of its own", ErrInternal)
	}
	earlier := tx.staged()
	if err := do(); err != nil {
		return err
	}
	tx.from = earlier
	defer func() { tx.from = nil }()
	for _, hook := range reactions {
		if !tx.concerns(hook) {
			continue
		}
		if err := hook.Run(tx); err != nil {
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
