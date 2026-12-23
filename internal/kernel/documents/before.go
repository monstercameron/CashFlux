// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/statement"
)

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
	all, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return before{}, err
	}
	return before{d, account, household.BaseCurrency, household.TwoDecimals, bookedBy(all)[importID]}, nil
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
		return &purchase{Shop: cmp.Or(t.Payee, t.Desc), Day: t.Date, Total: -t.Amount.Amount, Currency: t.Amount.Currency}
	}
	if len(b.Extracted) != 1 || !one && b.kind() != Receipt {
		return nil
	}
	out := purchase{Shop: b.Extracted[0].Description, Currency: cmp.Or(b.account.Currency, b.base)}
	if amount, err := statement.ParseAmount(b.Extracted[0].Amount, b.units.Decimals(out.Currency)); err == nil {
		out.Total = -amount
	}
	return &out
}

func (b before) row() Row {
	out := Row{ID: b.ID, File: b.Filename, Account: b.account.Name, Kind: b.kind(), At: b.UploadedAt, Counts: b.counts()}
	out.From, out.To = b.period()
	out.tell(b.only(), b.account.Currency)
	return out
}

// oldDetails describes an import from before its lines were kept.
func oldDetails(r kernel.Reader, importID string, canEdit bool) (Details, error) {
	b, err := readBefore(r, importID)
	if err != nil {
		return Details{}, err
	}
	return Details{Row: b.row(), CanEdit: canEdit, AccountID: b.AccountID, NoLines: true, CanTakeBack: canEdit && b.RowsLinked}, nil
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
	// What was changed since cannot be told, because it was not written down.
	if changed == ChangedAsk && len(b.booked) != b.RowCount {
		return refuse("", ProblemChanged, max(b.RowCount-len(b.booked), 1))
	}
	in := &imported{head: head{
		ID: importID, File: b.Filename, Kind: Statement, AccountID: b.AccountID, Begun: b.UploadedAt,
		Added: b.UploadedAt, Taken: tx.Now(), Counts: b.counts(), Old: true, Only: b.only(),
	}}
	in.From, in.To = b.period()
	for _, t := range b.booked {
		if _, err := kernel.Delete(tx, kernel.Transactions, t.ID); err != nil {
			return err
		}
	}
	if len(b.booked) > 0 {
		tx.Notify(NoticeTakenBack, len(b.booked))
	}
	if err := forgetBooked(tx, importID); err != nil {
		return err
	}
	return in.save(tx)
}
