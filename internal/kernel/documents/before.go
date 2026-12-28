// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/staging"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// noticeKept reports how many changed transactions stayed untouched during take-back.
const noticeKept = "documents.notice.kept"

// before is an import from before the lines were kept. What is left of it is its document, and the
// transactions that carry its id.
type before struct {
	domain.Document
	account domain.Account
	base    string // the currency of the household
	units   currency.Units
	booked  []domain.Transaction
}

// readBefore reads the import that a document stands for.
func readBefore(r kernel.Reader, importID string) (before, error) {
	d, err := kernel.Require(r, kernel.Documents, importID)
	if err != nil {
		return before{}, err
	}
	account, _, err := kernel.Get(r, kernel.Accounts, d.AccountID)
	if err != nil {
		return before{}, err
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return before{}, err
	}
	var rows []domain.Transaction
	if err := kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error {
		if t.SourceDocID == importID {
			rows = append(rows, t)
		}
		return nil
	}); err != nil {
		return before{}, err
	}
	return before{d, account, household.BaseCurrency, household.TwoDecimals, rows}, nil
}

// bookedBy sorts transactions by the import they came with.
func bookedBy(all []domain.Transaction) map[string][]domain.Transaction {
	out := map[string][]domain.Transaction{}
	for _, t := range all {
		if t.SourceDocID != "" {
			out[t.SourceDocID] = append(out[t.SourceDocID], t)
		}
	}
	return out
}

func (b before) kind() Kind {
	if b.Kind == domain.DocImage {
		return Receipt
	}
	return Statement
}

// counts are those that were kept. Without them, what the import booked is counted, or the lines of
// one that says it was added whole.
func (b before) counts() Counts {
	out := Counts{New: b.RowCount, Here: b.DuplicateCount, Left: b.FailedCount}
	if b.DuplicateCount == 0 && b.FailedCount == 0 {
		out.Left = b.SkippedCount // Which of them were there already was not kept.
	}
	if out == (Counts{}) {
		out.New = len(b.booked)
		if out.New == 0 && b.Status == domain.DocImported && !b.RowsLinked {
			out.New = len(b.Extracted)
		}
	}
	out.Lines = out.New + out.Here + out.Left
	return out
}

// period is from the first to the last day of what is left, zero without any.
func (b before) period() (from, to time.Time) {
	var days []time.Time
	for _, t := range b.booked {
		days = append(days, dateutil.CalendarDayUTC(t.Date))
	}
	for _, line := range b.Extracted {
		if day, err := statement.ParseDate(line.Date); err == nil {
			days = append(days, day)
		}
	}
	for _, day := range days {
		if from.IsZero() || day.Before(from) {
			from = day
		}
		if day.After(to) {
			to = day
		}
	}
	return from, to
}

// only is the one payment of the import: the transaction it booked, else what its only line says.
func (b before) only() *purchase {
	one := b.counts().New == 1
	if one && len(b.booked) == 1 {
		t := b.booked[0]
		total, err := money.Neg(t.Amount.Amount)
		if err != nil {
			return nil
		}
		return &purchase{Shop: cmp.Or(t.Payee, t.Desc), Day: t.Date, Total: total, Currency: t.Amount.Currency}
	}
	if len(b.Extracted) != 1 || !one && b.kind() != Receipt {
		return nil
	}
	out := purchase{Shop: b.Extracted[0].Description, Currency: cmp.Or(b.account.Currency, b.base)}
	if amount, err := statement.ParseAmount(b.Extracted[0].Amount, b.units.Decimals(out.Currency)); err == nil {
		if neg, err := money.Neg(amount); err == nil {
			out.Total = neg
		}
	}
	return &out
}

func (b before) row() Row {
	out := Row{ID: b.ID, File: b.Filename, Account: b.account.Name, Kind: b.kind(), At: b.UploadedAt, Counts: b.counts()}
	out.From, out.To = b.period()
	out.tell(b.only(), b.account.Currency)
	return out
}

// oldSince checks what happened to an earlier import's transactions using the prints saved in its
// trail. Trails written before prints existed return hasPrints=false.
func oldSince(r kernel.Reader, b before) (since, []staging.TrailEntry, bool, error) {
	trail, err := readTrail(r, b.ID)
	if err != nil {
		return since{}, nil, false, err
	}
	prints := map[string]string{}
	var linked []staging.TrailEntry
	for _, e := range trail {
		if e.LinkedBefore != nil {
			linked = append(linked, e)
			continue
		}
		if e.Print != "" {
			prints[e.ID] = e.Print
		}
	}
	accounts, err := kernel.ByID(r, kernel.Accounts)
	if err != nil {
		return since{}, nil, false, err
	}
	byID, err := kernel.ByID(r, kernel.Transactions)
	if err != nil {
		return since{}, nil, false, err
	}
	out := since{changed: map[string]bool{}}
	for _, t := range b.booked {
		if p := prints[t.ID]; p != "" && print(t) != p {
			out.changed[t.ID] = true
		}
		if slices.ContainsFunc(accounts[t.AccountID].Reconciliations, func(m domain.Reconciliation) bool {
			return t.Cleared && reconcile.Covers(m, t)
		}) {
			out.ticked++
		}
	}
	for _, e := range linked {
		cur, ok := byID[e.ID]
		if !ok {
			out.deleted++
			continue
		}
		if e.LinkedPrint != "" && print(cur) != e.LinkedPrint {
			out.changed[e.ID] = true
		}
		if slices.ContainsFunc(accounts[cur.AccountID].Reconciliations, func(m domain.Reconciliation) bool {
			return cur.Cleared && reconcile.Covers(m, cur)
		}) {
			out.ticked++
		}
	}
	if len(b.booked) < b.RowCount {
		out.deleted += b.RowCount - len(b.booked)
	}
	return out, linked, len(prints) > 0 || len(linked) > 0, nil
}

// oldDetails describes an import from before its lines were kept.
func oldDetails(r kernel.Reader, importID string, canEdit bool) (Details, error) {
	b, err := readBefore(r, importID)
	if err != nil {
		return Details{}, err
	}
	s, _, _, err := oldSince(r, b)
	if err != nil {
		return Details{}, err
	}
	return Details{
		Row: b.row(), CanEdit: canEdit, AccountID: b.AccountID, NoLines: true,
		Changed: len(s.changed) + s.deleted, Ticked: s.ticked, CanTakeBack: canEdit && b.RowsLinked,
	}, nil
}

// takeBackOld takes back an import from before its lines were kept. Its transactions carry its id.
func takeBackOld(tx *kernel.Tx, importID string, changed Changed) error {
	b, err := readBefore(tx, importID)
	if err != nil {
		return err
	}
	if !b.RowsLinked {
		return refuse("", ProblemOld)
	}
	s, linked, hasPrints, err := oldSince(tx, b)
	if err != nil {
		return err
	}
	switch {
	case changed != ChangedAsk:
	case hasPrints && len(s.changed)+s.ticked > 0:
		return refuse("", ProblemChanged, len(s.changed)+s.ticked)
	case !hasPrints && len(b.booked) != b.RowCount:
		// What was changed since cannot be told, because it was not written down.
		return refuse("", ProblemChanged, max(b.RowCount-len(b.booked), 1))
	}
	in := &imported{head: head{
		ID: importID, File: b.Filename, Kind: Statement, AccountID: b.AccountID, Begun: b.UploadedAt,
		Added: b.UploadedAt, Taken: tx.Now(), Counts: b.counts(), Old: true, Only: b.only(),
	}}
	in.From, in.To = b.period()
	byID, err := kernel.ByID(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	keepChanged := changed == ChangedKeep
	keptGroups := map[string]bool{}
	if keepChanged {
		keptGroups = keptTransferGroups(b, linked, byID, s.changed)
	}
	if err := b.pass(tx, s.changed); err != nil {
		return err
	}
	gone := map[string]domain.Transaction{}
	for _, t := range b.booked {
		if keepChanged && (s.changed[t.ID] || (t.TransferGroupID != "" && keptGroups[t.TransferGroupID])) {
			t.SourceDocID = ""
			if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
				return err
			}
			continue
		}
		if _, err := kernel.Delete(tx, kernel.Transactions, t.ID); err != nil {
			return err
		}
		gone[t.ID] = t
	}
	keptLinked, err := putBack(tx, linked, byID, func(id, group string) bool {
		_, there := byID[id]
		return keepChanged && (!there || s.changed[id] || group != "" && keptGroups[group])
	})
	if err != nil {
		return err
	}
	if err := disband(tx, gone); err != nil {
		return err
	}
	if len(gone) > 0 {
		tx.Notify(NoticeTakenBack, len(gone))
	}
	if keptLinked > 0 {
		tx.Notify(noticeKept, keptLinked)
	}
	if err := forgetBooked(tx, importID); err != nil {
		return err
	}
	return in.save(tx)
}

// putBack gives payments that an import had made transfers back what they were before, but for those to
// keep. It returns how many of these are there.
func putBack(tx *kernel.Tx, linked []staging.TrailEntry, byID map[string]domain.Transaction, keep func(id, group string) bool) (kept int, err error) {
	for _, e := range linked {
		cur, ok := byID[e.ID]
		if keep(e.ID, cmp.Or(e.LinkedGroup, cur.TransferGroupID)) {
			if ok {
				kept++
			}
			continue
		}
		if err := kernel.Put(tx, kernel.Transactions, *e.LinkedBefore); err != nil {
			return 0, err
		}
	}
	return kept, nil
}

// pass gives the transactions that a later import has too to that one. They are not in booked any more.
func (b *before) pass(tx *kernel.Tx, changed map[string]bool) error {
	own := map[string]bool{}
	for _, t := range b.booked {
		own[t.ID] = true
	}
	heirs, err := heirsOf(tx, b.ID, own)
	if err != nil || len(heirs) == 0 {
		return err
	}
	for _, t := range b.booked {
		if heir := heirs[t.ID]; heir != nil {
			was := &outcome{Print: map[string]string{}}
			if !changed[t.ID] {
				was.Print[t.ID] = print(t)
			}
			if err := heir.take(tx, was, nil, t.ID); err != nil {
				return err
			}
		}
	}
	b.booked = slices.DeleteFunc(slices.Clone(b.booked), func(t domain.Transaction) bool { return heirs[t.ID] != nil })
	tx.Notify(NoticePassed, len(heirs))
	return saveAll(tx, heirs)
}

// keptTransferGroups collects transfer groups where either side booked or linked by this import
// was edited or removed by hand, so take-back keeps both sides and leaves no orphan leg (#617, #621).
func keptTransferGroups(b before, linked []staging.TrailEntry, byID map[string]domain.Transaction, changed map[string]bool) map[string]bool {
	kept := map[string]bool{}
	for _, t := range b.booked {
		if changed[t.ID] && t.TransferGroupID != "" {
			kept[t.TransferGroupID] = true
		}
	}
	for _, e := range linked {
		cur, ok := byID[e.ID]
		group := e.LinkedGroup
		if group == "" && ok {
			group = cur.TransferGroupID
		}
		if (!ok || changed[e.ID]) && group != "" {
			kept[group] = true
		}
	}
	return kept
}
