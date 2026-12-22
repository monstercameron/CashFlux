// SPDX-License-Identifier: MIT

package documents

import (
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// noticeDeleted writes down when a transaction that a line of a file stands for was deleted, whichever
// area did it. The next file with that line then asks instead of booking it again.
func noticeDeleted(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	gone := slices.DeleteFunc(deltas, func(d kernel.Delta[domain.Transaction]) bool { return d.After != nil || d.Before == nil })
	if len(gone) == 0 {
		return nil
	}
	all, _, err := heads(tx)
	if err != nil {
		return err
	}
	memory, err := remember(tx, all)
	if err != nil {
		return err
	}
	for _, d := range gone {
		if !memory.known[d.ID] {
			continue
		}
		if text, _, err := kernel.Value(tx, kernel.Values, importtrail.Name(d.ID)); err != nil || text != "" {
			if err != nil {
				return err
			}
			continue // It was merged, and the command said into which.
		}
		text, err := importtrail.Gone{At: tx.Now()}.Text()
		if err != nil {
			return err
		}
		if err := kernel.SetValue(tx, kernel.Values, importtrail.Name(d.ID), text); err != nil {
			return err
		}
	}
	return nil
}

// takeBackOld takes back an import from before its lines were kept. Its transactions carry its id.
func takeBackOld(tx *kernel.Tx, importID string, changed Changed) error {
	document, err := kernel.Require(tx, kernel.Documents, importID)
	if err != nil {
		return err
	}
	if !document.RowsLinked {
		return refuse("", ProblemOld)
	}
	all, err := kernel.List(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	gone := map[string]bool{}
	for _, t := range all {
		if t.SourceDocID == importID {
			gone[t.ID] = true
		}
	}
	// What was changed since cannot be told, because it was not written down.
	if changed == ChangedAsk && len(gone) != document.RowCount {
		return refuse("", ProblemChanged, max(document.RowCount-len(gone), 1))
	}
	for _, id := range sortedKeys(gone) {
		if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
			return err
		}
	}
	in := &imported{head: head{
		ID: importID, File: document.Filename, Kind: Statement, AccountID: document.AccountID, Begun: document.UploadedAt,
		Added: document.UploadedAt, Taken: tx.Now(), Counts: oldCounts(document), Old: true,
	}}
	tx.Notify(NoticeTakenBack, len(gone))
	return in.save(tx)
}

func oldCounts(d domain.Document) Counts {
	out := Counts{New: d.RowCount, Here: d.DuplicateCount, Left: d.FailedCount}
	if d.DuplicateCount == 0 && d.FailedCount == 0 {
		out.Left = d.SkippedCount // Which of them were there already was not kept.
	}
	out.Lines = out.New + out.Here + out.Left
	return out
}

func oldKind(d domain.Document) Kind {
	if d.Kind == domain.DocImage {
		return Receipt
	}
	return Statement
}

// oldDetails describes an import from before its lines were kept.
func oldDetails(r kernel.Reader, importID string, canEdit bool) (Details, error) {
	d, err := kernel.Require(r, kernel.Documents, importID)
	if err != nil {
		return Details{}, err
	}
	account, _, err := kernel.Get(r, kernel.Accounts, d.AccountID)
	if err != nil {
		return Details{}, err
	}
	return Details{
		Row:     oldRow(d, account.Name),
		CanEdit: canEdit, AccountID: d.AccountID, NoLines: true, CanTakeBack: canEdit && d.RowsLinked,
	}, nil
}

func oldRow(d domain.Document, account string) Row {
	return Row{ID: d.ID, File: d.Filename, Account: account, Kind: oldKind(d), At: d.UploadedAt, Counts: oldCounts(d)}
}

func notFound(importID string) error {
	return fmt.Errorf("%w: import %q", kernel.ErrNotFound, importID)
}
