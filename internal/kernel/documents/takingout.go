// SPDX-License-Identifier: MIT

package documents

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

const (
	// NoticeTakenOut says how many payments left the books because the bank took them back.
	NoticeTakenOut = "documents.notice.takenOut"
	// NoticeBroughtBack says how many of them are there again, because the import was taken back.
	NoticeBroughtBack = "documents.notice.broughtBack"
)

// oneOffKey is where it is stored which transactions are left out of regular spending.
const oneOffKey = "regularSpendOverrides.v1"

// takenOut is a payment that left the books with an import, as it was. It comes back when the import is taken back.
// The kernel takes a category that is deleted meanwhile out of it, as out of everything that imports remember.
type takenOut struct {
	// Rows are the payment and, when it went along, the other side of its transfer.
	Rows []takenRow `json:"rows"`
	// Stayed is the other side as it was when it did not go along, and Alone the sum of what is left of it.
	Stayed *domain.Transaction `json:"stayed,omitempty"`
	Alone  string              `json:"alone,omitempty"`
}

type takenRow struct {
	ties
	Was domain.Transaction `json:"was"`
	// OneOff: it was left out of regular spending.
	OneOff bool `json:"oneOff,omitempty"`
}

// show is a payment that was taken out as a page shows it.
func (out *takenOut) show(w *world) *TookBack {
	if out == nil {
		return nil
	}
	b := tookBack{payment: &out.Rows[0].Was, side: out.Stayed, stays: out.Stayed != nil, answer: TakeOut}
	if len(out.Rows) > 1 {
		b.side = &out.Rows[1].Was
	}
	return b.show(w)
}

// takeOut takes the payments out of the books that a person said yes to.
func (c compared) takeOut(tx *kernel.Tx) error {
	n := 0
	for _, v := range c.verdicts {
		if v.back == nil || v.back.answer != TakeOut {
			continue
		}
		var err error
		if v.line.Done.TakenOut, err = v.back.leave(tx, c.world); err != nil {
			return err
		}
		n++
	}
	if n > 0 {
		tx.Notify(NoticeTakenOut, n)
	}
	return nil
}

// leave deletes the payment and returns what is needed to bring it back.
func (b *tookBack) leave(tx *kernel.Tx, w *world) (*takenOut, error) {
	var regular domain.RegularSpendOverrides
	if _, err := readJSON(tx, oneOffKey, &regular); err != nil {
		return nil, err
	}
	rows := []domain.Transaction{*b.payment}
	if b.side != nil && !b.stays {
		rows = append(rows, *b.side)
	}
	out := &takenOut{}
	for _, t := range rows {
		if _, err := kernel.Delete(tx, kernel.Transactions, t.ID); err != nil {
			return nil, err
		}
		out.Rows = append(out.Rows, takenRow{ties: ties{ID: t.ID}, Was: t, OneOff: slices.Contains(regular.OneOffTransactionIDs, t.ID)})
	}
	if !b.stays {
		return out, nil
	}
	if err := w.alone(tx, *b.side); err != nil {
		return nil, err
	}
	alone, err := kernel.Require(tx, kernel.Transactions, b.side.ID)
	out.Stayed, out.Alone = b.side, print(alone)
	return out, err
}

// bringBack books the payments again that left with the import, and returns what they were tied to.
func (in *imported) bringBack(tx *kernel.Tx) ([]ties, error) {
	var tied []ties
	n := 0
	for _, l := range in.lines {
		if l.Done == nil || l.Done.TakenOut == nil {
			continue
		}
		out := l.Done.TakenOut
		if missed, err := out.missed(tx); err != nil {
			return nil, err
		} else if !missed {
			continue
		}
		if err := out.back(tx); err != nil {
			return nil, err
		}
		for _, row := range out.Rows {
			tied = append(tied, row.ties)
		}
		n++
	}
	if n > 0 {
		tx.Notify(NoticeBroughtBack, n)
	}
	return tied, nil
}

// missed reports whether the payment belongs in the books again. It does not when a file has booked it anew, when the
// file it came with was taken back since, or when its account is gone.
func (out *takenOut) missed(tx *kernel.Tx) (bool, error) {
	was := out.Rows[0].Was
	if _, there, err := kernel.Get(tx, kernel.Transactions, was.ID); err != nil || there {
		return false, err
	}
	if h, ok, err := readHead(tx, was.SourceDocID); err != nil || ok && !h.live() {
		return false, err
	}
	for _, row := range out.Rows {
		if _, there, err := kernel.Get(tx, kernel.Accounts, row.Was.AccountID); err != nil || !there {
			return false, err
		}
	}
	return true, nil
}

func (out *takenOut) back(tx *kernel.Tx) error {
	joined, err := out.joinAgain(tx)
	if err != nil {
		return err
	}
	var regular domain.RegularSpendOverrides
	if _, err := readJSON(tx, oneOffKey, &regular); err != nil {
		return err
	}
	marked := len(regular.OneOffTransactionIDs)
	for _, row := range out.Rows {
		t := row.Was
		if out.Stayed != nil && !joined {
			t.TransferAccountID, t.TransferGroupID = "", ""
		}
		if err := kernel.Create(tx, kernel.Transactions, t); err != nil {
			return err
		}
		if err := kernel.ClearValue(tx, kernel.Values, importtrail.Name(t.ID)); err != nil {
			return err
		}
		if row.OneOff {
			regular.OneOffTransactionIDs = append(regular.OneOffTransactionIDs, t.ID)
		}
	}
	if len(regular.OneOffTransactionIDs) == marked {
		return nil
	}
	return writeJSON(tx, oneOffKey, regular)
}

// joinAgain makes the other side that stayed one side of the transfer again, unless it is gone or part of another
// transfer now. What a person changed about it since stays.
func (out *takenOut) joinAgain(tx *kernel.Tx) (bool, error) {
	if out.Stayed == nil {
		return false, nil
	}
	t, there, err := kernel.Get(tx, kernel.Transactions, out.Stayed.ID)
	if err != nil || !there || t.IsTransfer() {
		return false, err
	}
	if print(t) != out.Alone {
		t.JoinTransfer(out.Stayed.TransferAccountID, out.Stayed.TransferGroupID)
		return true, kernel.Put(tx, kernel.Transactions, t)
	}
	in, l, err := importOf(tx, t)
	if err != nil {
		return false, err
	}
	if in != nil && l.Done.Print[t.ID] == out.Alone {
		l.Done.Print[t.ID] = print(*out.Stayed)
		if err := in.save(tx); err != nil {
			return false, err
		}
	}
	return true, kernel.Put(tx, kernel.Transactions, *out.Stayed)
}
