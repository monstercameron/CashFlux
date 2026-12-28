// SPDX-License-Identifier: MIT

// Package staging is the step between reading a statement and writing it:
// stage → match → approve → import (C689).
//
// # Why a staging model rather than more preview code
//
// The app already previewed imports in two places, each with its own idea of what
// a duplicate is, what a row normalizes to, and what "ready" means. That is how
// the review screen and the importer came to disagree about the same rows (C688),
// and how an import could report counts nobody could reconcile against the ledger
// (C687). A second preview is not the fix; one model that both the preview and
// the write path read from is.
//
// So a staged batch is computed ONCE. Every row is normalized, hashed, and given
// a verdict, and the importer's job afterwards is to write the rows that were
// approved — not to re-decide anything.
//
// # The hash
//
// Each row carries a content hash of its normalized (account, date, amount,
// merchant). It is what makes a staged batch checkable: the same file staged
// twice produces the same hashes, two files overlapping produce colliding hashes
// against each other, and a row already in the ledger produces a hash that
// matches the ledger's. All three questions are answered by the same value, so
// they cannot drift apart the way three hand-rolled comparisons did.
//
// The duplicate rule itself is dedupe.Key — the app's one definition — rather
// than a fourth opinion invented here.
package staging

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

// Verdict is what staging concluded about one row, and what will happen to it.
type Verdict int

const (
	// New is a row the ledger does not have. It imports.
	New Verdict = iota
	// Duplicate is a row the ledger already holds. It is skipped — not a
	// failure, and re-importing an overlapping statement is a normal thing to do.
	Duplicate
	// RepeatedInFile is retained for compatibility with saved previews. Current
	// staging uses Duplicate only for the number of occurrences already in the
	// ledger; additional same-file occurrences are New and will be imported.
	RepeatedInFile
	// Unusable is a row that could not be read: no date, no amount, or an amount
	// that is not a number. Its money is not going into the ledger and nothing
	// else will say so, which is why it is counted apart from a duplicate.
	Unusable
)

// String renders the verdict for logs and test failures.
func (v Verdict) String() string {
	switch v {
	case Duplicate:
		return "duplicate"
	case RepeatedInFile:
		return "repeated-in-file"
	case Unusable:
		return "unusable"
	default:
		return "new"
	}
}

// Row is one staged line: what it was, what it normalized to, and what will
// happen to it.
type Row struct {
	// ID identifies this occurrence independently of its position in a review list.
	ID string
	// Line is the source record number (CSV header is record one).
	Line int
	// Transaction is the exact normalized candidate to write after approval.
	Transaction domain.Transaction
	// Currency is the resolved currency of AmountMinor.
	Currency string
	// Occurrence counts equal identities within the source, starting at one.
	Occurrence int
	// PossibleDuplicate warns about repetitions or equal amounts with another merchant.
	// It never silently discards a same-file occurrence.
	PossibleDuplicate bool
	// PossibleDuplicateSource explains where the possible match came from:
	// "statement" (another row in this import), "ledger" (an existing ledger
	// entry with the same date and amount), or "both".
	PossibleDuplicateSource string
	// MatchedStatementLine is the 1-based line number of the earlier row in this
	// statement that triggered an in-statement match (0 when none).
	MatchedStatementLine int
	// MatchedLedgerDesc is the description or payee of the matching existing
	// ledger transaction when PossibleDuplicateSource includes "ledger".
	MatchedLedgerDesc string

	// Index is the row's position in the file, so a review table can point at the
	// line a person is looking at rather than at a row number of its own.
	Index int
	// RawDescription is what the file said, kept because the cleaned merchant is
	// a guess and categorization stays debuggable only while the original is
	// visible.
	RawDescription string
	// RawDate, RawAmount, RawCurrency and RawAccount retain editable source
	// values, including values that failed validation.
	RawDate, RawAmount, RawCurrency, RawAccount string

	// AccountID, Date, AmountMinor and Merchant are the normalized row.
	AccountID   string
	Date        time.Time
	AmountMinor int64
	InflowSign  int64
	Merchant    string

	// Hash is the content hash of the normalized row.
	Hash string
	// Verdict is what will happen to it.
	Verdict Verdict
	// Reason explains an Unusable row in the file's own terms.
	Reason string
	// MatchID is the transaction this row duplicates, when it does. It keeps the id the transaction was
	// imported with when that was merged into another one since.
	MatchID string
	// Key is the dedupe.Key of the line as the file has it, for the trail of the import.
	Key string
	// Deleted says that MatchID was imported before and is no longer there.
	Deleted bool
	// ReceiptMatchID names an existing scanned receipt in the ledger that matches this bank line (#617).
	ReceiptMatchID   string
	ReceiptMatchDesc string
}

// Approved reports whether this row will be written.
func (r Row) Approved() bool { return r.Verdict == New }

// Batch is a whole staged file.
type Batch struct {
	// Rows are every line, in file order, including the ones that will not import
	// — a review table that hides skipped rows cannot be checked against the file.
	Rows []Row
	// Counts summarizes the verdicts.
	Counts Counts
}

// Counts is the summary a person reads before approving.
type Counts struct {
	Total, New, Duplicate, RepeatedInFile, Unusable int
	// Deleted are the duplicates that were imported before and deleted since.
	Deleted int
}

// Input is one line as read from a statement, before staging.
type Input struct {
	// ID is a stable draft identity, preserved when supplied by the source.
	ID string
	// Line is the source record number, or zero to use Index + 1.
	Line int
	// RawDate, RawAmount, RawCurrency and RawAccount retain the source spelling.
	RawDate, RawAmount, RawCurrency, RawAccount string
	// Currency is the resolved account currency, including on invalid rows.
	Currency string
	// Error is a parse or validation failure retained in the batch.
	Error string

	// Key is the dedupe.Key of the line as the file has it. Empty means that Transaction is it.
	Key string

	// Transaction is the parsed row when available. It preserves payee, status,
	// and the row's actual currency for the shared dedupe key.
	Transaction *domain.Transaction
	// Date is the row's date. Zero means the file did not give a usable one.
	Date time.Time
	// Description is the raw descriptor.
	Description string
	// AmountMinor is the signed amount. HasAmount distinguishes "zero" from
	// "absent", which a bare int64 cannot.
	AmountMinor int64
	// InflowSign is the account's booking direction for inflows (+1 default, -1 for
	// positive-owed liabilities where charges are positive and payments negative).
	InflowSign int64
	HasAmount  bool
	// AccountID is the account the row belongs to, when the file said. Empty
	// falls back to the caller's chosen account.
	AccountID string
}

// Stage classifies a whole file against the existing ledger.
//
// fallbackAccountID is the account the user picked for rows the file does not
// assign. A row with neither is Unusable rather than guessed at: writing a
// transaction to the wrong account is not recoverable by looking at it later.
//
// A line counts as already here when an earlier file had it, whatever became of its transaction, or
// when the ledger has a transaction like it. Trails are what earlier imports left behind.
func Stage(inputs []Input, existing []domain.Transaction, fallbackAccountID, currency string, trails ...Trail) Batch {
	alike := newLikeness(existing)
	b := Batch{Rows: make([]Row, 0, len(inputs))}
	for i, in := range inputs {
		r := rowOf(in, i, fallbackAccountID, currency)
		if r.Verdict != Unusable {
			r.Verdict = New
			r.read(in)
			alike.mark(&r)
			if r.Key = in.Key; r.Key == "" {
				r.Key = dedupe.Key(r.Transaction)
			}
		}
		b.Rows = append(b.Rows, r)
	}

	// The lines that an earlier file had come first, so that none of their transactions stands for
	// another line that only looks like it now.
	known := newBooked(existing, trails, dedupe.Key)
	for _, match := range []func(Row) string{
		func(r Row) string { return known.line(r.Key) },
		func(r Row) string { return known.entry(dedupe.Key(r.Transaction)) },
	} {
		for i := range b.Rows {
			r := &b.Rows[i]
			if r.Verdict != New {
				continue
			}
			if id := match(*r); id != "" {
				r.Verdict, r.MatchID = Duplicate, id
				now, fromFile := known.now[id]
				r.Deleted = fromFile && now == ""
			}
		}
	}

	b.Counts = count(b.Rows)
	return b
}

// rowOf fills in what a file left out, and says why a row cannot be used.
func rowOf(in Input, index int, fallbackAccountID, currency string) Row {
	r := Row{
		ID: in.ID, Line: cmp.Or(in.Line, index+1), Index: index, RawDescription: in.Description,
		RawDate: in.RawDate, RawAmount: in.RawAmount, RawCurrency: in.RawCurrency, RawAccount: in.RawAccount,
		AccountID: in.AccountID, Currency: cmp.Or(in.Currency, currency), Date: in.Date, AmountMinor: in.AmountMinor,
		InflowSign: cmp.Or(in.InflowSign, 1), Merchant: Normalize(in.Description),
	}
	if r.ID == "" {
		r.ID = "row-" + strconv.Itoa(r.Line)
	}
	if r.AccountID == "" && in.Error == "" {
		r.AccountID = fallbackAccountID
	}
	switch {
	case in.Error != "":
		r.Verdict, r.Reason = Unusable, in.Error
	case r.AccountID == "":
		r.Verdict, r.Reason = Unusable, "no account"
	case in.Date.IsZero():
		r.Verdict, r.Reason = Unusable, "no date"
	case !in.HasAmount:
		r.Verdict, r.Reason = Unusable, "no amount"
	}
	return r
}

// read gives the row its transaction: the one the importer made, or one of what the row says.
func (r *Row) read(in Input) {
	r.Transaction = domain.Transaction{Date: r.Date, Desc: in.Description, Amount: money.New(r.AmountMinor, r.Currency)}
	if in.Transaction != nil {
		r.Transaction = *in.Transaction
	}
	r.Transaction.AccountID = r.AccountID
	r.Date, r.AmountMinor, r.Currency = r.Transaction.Date, r.Transaction.Amount.Amount, r.Transaction.Amount.Currency
	r.Merchant = Normalize(nameOf(r.Transaction))
	r.Hash = HashTransaction(r.Transaction)
}

// nameOf is what a transaction is called.
func nameOf(tx domain.Transaction) string {
	if strings.TrimSpace(tx.Payee) != "" {
		return tx.Payee
	}
	return tx.Desc
}

// likeness knows the entries and the earlier rows of a file that a row could be a copy of.
type likeness struct {
	times     map[string]int    // how often a row was in the file, by dedupe.Key
	firstLine map[string]int    // the line it was in first
	similar   map[string]int    // the first line with a similar row, by dedupe.AmbiguityKey
	entries   map[string]string // the name of a similar entry of the ledger, by the same
}

func newLikeness(existing []domain.Transaction) likeness {
	l := likeness{times: map[string]int{}, firstLine: map[string]int{}, similar: map[string]int{}, entries: map[string]string{}}
	for _, tx := range existing {
		if key := dedupe.AmbiguityKey(tx); l.entries[key] == "" {
			l.entries[key] = cmp.Or(strings.TrimSpace(nameOf(tx)), "existing entry")
		}
	}
	return l
}

// mark says of a row what it could be a copy of.
func (l likeness) mark(r *Row) {
	same, similar := dedupe.Key(r.Transaction), dedupe.AmbiguityKey(r.Transaction)
	l.times[same]++
	r.Occurrence = l.times[same]
	if r.Occurrence == 1 {
		l.firstLine[same] = r.Line
		r.MatchedStatementLine = l.similar[similar]
	} else {
		r.MatchedStatementLine = l.firstLine[same]
	}
	if _, seen := l.similar[similar]; !seen {
		l.similar[similar] = r.Line
	}
	r.MatchedLedgerDesc = l.entries[similar]
	inStatement, inLedger := r.MatchedStatementLine > 0, r.MatchedLedgerDesc != ""
	r.PossibleDuplicate = inStatement || inLedger
	switch {
	case inStatement && inLedger:
		r.PossibleDuplicateSource = "both"
	case inLedger:
		r.PossibleDuplicateSource = "ledger"
	case inStatement:
		r.PossibleDuplicateSource = "statement"
	}
}

func count(rows []Row) Counts {
	var c Counts
	for _, r := range rows {
		c.Total++
		switch r.Verdict {
		case Duplicate:
			c.Duplicate++
			if r.Deleted {
				c.Deleted++
			}
		case RepeatedInFile:
			c.RepeatedInFile++
		case Unusable:
			c.Unusable++
		default:
			c.New++
		}
	}
	return c
}

// Approved returns the rows that will be written, in file order.
func (b Batch) Approved() []Row {
	var out []Row
	for _, r := range b.Rows {
		if r.Approved() {
			out = append(out, r)
		}
	}
	return out
}

// Clean reports whether the batch needs no explanation before importing: nothing
// unreadable. Duplicates are not a problem — they are the safeguard working.
func (b Batch) Clean() bool { return b.Counts.Unusable == 0 }

// Hash is the content hash of a normalized row.
//
// The parts are joined with a separator that cannot occur in any of them, so
// "AB" + "C" and "A" + "BC" cannot collide — the classic way a concatenated hash
// key quietly merges two different rows.
func Hash(accountID string, date time.Time, amountMinor int64, merchant string) string {
	var b strings.Builder
	b.WriteString(accountID)
	b.WriteByte(0)
	b.WriteString(date.UTC().Format("2006-01-02"))
	b.WriteByte(0)
	b.WriteString(money.FormatMinor(amountMinor, 0))
	b.WriteByte(0)
	b.WriteString(merchant)
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:12])
}

// HashTransaction hashes the same complete identity fields used by dedupe.Key.
func HashTransaction(tx domain.Transaction) string {
	sum := sha256.Sum256([]byte(dedupe.Key(tx)))
	return hex.EncodeToString(sum[:12])
}

// Normalize reduces a raw descriptor to the merchant it is about, reusing the
// app's existing cleaner so a staged row and an imported one agree about what a
// merchant is called. Lower-cased and whitespace-collapsed, because the hash must
// not treat "AMZN  Mktp" and "AMZN Mktp" as different rows.
func Normalize(desc string) string {
	return strings.Join(strings.Fields(strings.ToLower(payeealias.Normalize(desc))), " ")
}

// Collisions groups the batch's rows by hash, returning only the hashes with more
// than one row — the file disagreeing with itself, listed so a person can look
// rather than being told a count.
func Collisions(b Batch) map[string][]Row {
	byHash := map[string][]Row{}
	for _, r := range b.Rows {
		if r.Hash == "" {
			continue
		}
		byHash[r.Hash] = append(byHash[r.Hash], r)
	}
	for h, rows := range byHash {
		if len(rows) < 2 {
			delete(byHash, h)
		}
	}
	for _, rows := range byHash {
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Index < rows[j].Index })
	}
	return byHash
}
