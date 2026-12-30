// SPDX-License-Identifier: MIT

package duplicates

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the duplicates area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "duplicates." + name, Needs: kernel.EditRecords, Plan: plan})
}

func (s service) KeepApart(ctx context.Context, group []Entry) (kernel.Receipt, error) {
	return s.do(ctx, "keep-apart", func(tx *kernel.Tx) error {
		copies, err := asRead(tx, group)
		if err != nil {
			return err
		}
		ids := entryIDs(copies.Entries)
		for i, id := range ids {
			if err := kernelread.KeepApart(tx, id, append(append([]string{}, ids[:i]...), ids[i+1:]...)); err != nil {
				return err
			}
		}
		return sayNames(tx, copies.Names, true)
	})
}

func (s service) AskAgain(ctx context.Context, transactionID string) (kernel.Receipt, error) {
	return s.do(ctx, "ask-again", func(tx *kernel.Tx) error {
		copies, err := groupOf(tx, transactionID)
		if err != nil {
			return err
		}
		ids := entryIDs(copies.Entries)
		for _, id := range ids {
			if err := forgetApart(tx, id, ids); err != nil {
				return err
			}
		}
		return sayNames(tx, copies.Names, false)
	})
}

func (s service) Merge(ctx context.Context, merge Merge) (kernel.Receipt, error) {
	return s.do(ctx, "merge", func(tx *kernel.Tx) error {
		copies, err := asRead(tx, merge.Group)
		if err != nil {
			return err
		}
		b, err := readBooks(tx, tx.Now(), tx.Today())
		if err != nil {
			return err
		}
		ticked := pick(copies.Entries, merge.TickedIDs)
		if err := merge.check(ticked); err != nil {
			return err
		}
		p, err := b.plan(ticked, merge.Right)
		if err != nil {
			return err
		}
		if err := p.write(tx, copies); err != nil {
			return err
		}
		return sayNames(tx, copies.Names, false) // they were one payment after all
	})
}

// check refuses to merge fewer than two entries, and an answer that names another entry.
func (m Merge) check(ticked []dedupe.Entry) error {
	var problems kernel.Problems
	if len(ticked) < 2 {
		problems.Add("ticked", ProblemFew)
		return problems.Err()
	}
	for _, field := range slices.Sorted(maps.Keys(m.Right)) {
		if len(pick(ticked, []string{m.Right[field]})) == 0 {
			problems.Add(string(field), ProblemRight)
		}
	}
	return problems.Err()
}

// groupOf returns the group a transaction is in.
func groupOf(r kernel.Reader, transactionID string) (dedupe.Copies, error) {
	all, err := kernelread.KeptCopies(r)
	if err != nil {
		return dedupe.Copies{}, err
	}
	for _, copies := range all {
		if copies.Has(transactionID) {
			return copies, nil
		}
	}
	return dedupe.Copies{}, fmt.Errorf("%w (duplicates of transaction %q)", kernel.ErrNotFound, transactionID)
}

// asRead returns the group of the given entries, when it is still the one the page read: with the same
// entries, and none of them changed.
func asRead(r kernel.Reader, group []Entry) (dedupe.Copies, error) {
	var none dedupe.Copies
	if len(group) == 0 {
		return none, fmt.Errorf("%w: no entries were named", kernel.ErrConflict)
	}
	copies, err := groupOf(r, group[0].TransactionID)
	if err != nil {
		if _, there, getErr := kernel.Get(r, kernel.Transactions, group[0].TransactionID); getErr != nil {
			return none, getErr
		} else if there {
			return none, fmt.Errorf("%w: the entries are no group any more", kernel.ErrConflict)
		}
		return none, fmt.Errorf("%w: an entry is gone: %w", kernel.ErrConflict, err)
	}
	named := make(map[string]kernel.Stamp, len(group))
	for _, e := range group {
		named[e.TransactionID] = e.Stamp
	}
	if len(named) != len(copies.Entries) {
		return none, fmt.Errorf("%w: the group has %d entries, not %d", kernel.ErrConflict, len(copies.Entries), len(named))
	}
	for _, e := range copies.Entries {
		stamp, err := stampOf(r, e)
		if err != nil {
			return none, err
		}
		if named[e.ID()] != stamp {
			return none, fmt.Errorf("%w: entry %q", kernel.ErrConflict, e.ID())
		}
	}
	return copies, nil
}

// stampOf covers both sides of a transfer.
func stampOf(r kernel.Reader, e dedupe.Entry) (kernel.Stamp, error) { return (&books{r: r}).stampOf(e) }

// stampOf is the same with the stamps that were read already.
func (b *books) stampOf(e dedupe.Entry) (kernel.Stamp, error) {
	one := func(id string) (kernel.Stamp, error) {
		if stamp, ok := b.stamps[id]; ok {
			return stamp, nil
		}
		return kernel.StampOf(b.r, kernel.Transactions, id)
	}
	stamp, err := one(e.From.ID)
	if err != nil || e.To == nil {
		return stamp, err
	}
	other, err := one(e.To.ID)
	return stamp + "+" + other, err
}

func entryIDs(entries []dedupe.Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.ID()
	}
	return out
}

// pick returns the entries with the given ids, in their own order.
func pick(entries []dedupe.Entry, ids []string) []dedupe.Entry {
	var out []dedupe.Entry
	for _, e := range entries {
		for _, id := range ids {
			if e.Has(id) {
				out = append(out, e)
				break
			}
		}
	}
	return out
}
