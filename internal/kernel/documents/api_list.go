// SPDX-License-Identifier: MIT

package documents

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// View is what the list should show.
type View struct {
	Search, AccountID string
	// Kind leaves out what other kinds of file brought. Empty shows all.
	Kind Kind
	// Done is how many finished imports to return at most. 0 returns 25.
	Done int
}

// Page is what the list of imports shows.
type Page struct {
	// Today is the household's day.
	Today time.Time
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// Accounts are those an import can fill: not archived.
	Accounts []Choice
	Limits   Limits
	// ServiceBlocked says why Smart+ cannot read a file now, without sending anything or reading a file.
	// Empty when a service is set up and ready.
	ServiceBlocked Blocked
	Answer         Answer
	// Reaches are the accounts that a file filled, the one that ends first in front.
	Reaches []Reach
	// Kinds are the kinds of file the household has imported, whatever the view leaves out.
	Kinds []Kind
	// Concerns are what a person should look at, the most pressing first, three at most.
	Concerns []Concern
	// Open are the unfinished imports, Done the finished ones. DoneCount counts all finished ones
	// that match, shown or not.
	Open, Done []Row
	DoneCount  int
}

// Limits are what Read accepts.
type Limits struct {
	Bytes int64
	Lines int
	Files int // at a time, for the page to keep
}

// Case is the kind of answer.
type Case string

// The answers, the first that fits.
const (
	Empty    Case = "empty"    // no import at all
	Waiting  Case = "waiting"  // Count imports are not finished; File, Lines and Need if it is one
	Behind   Case = "behind"   // Account ends at Through, the others reach Others at least
	Current  Case = "current"  // Count accounts reach Through at least; Account if it is one
	Receipts Case = "receipts" // Count receipts or lists of orders, and no file of a bank
	Unknown  Case = "unknown"  // Count files, all from before their days were kept
)

// Answer says whether everything from the bank is in. An account counts when a file of the last 400
// days filled it. It is behind when it ends 14 days or more before every other one.
type Answer struct {
	Case               Case
	File, Account      string
	AccountID          string
	Through, Others    time.Time
	Count, Lines, Need int
	// Asks: the only unfinished import asks something about its whole file, as Row.Asks says.
	Asks bool
	// Last is the day of the newest import that was not taken back, zero without one. Neither Last nor
	// anything else here depends on the view.
	Last time.Time
}

// Reach is how far the files of an account go. When files of the last 400 days are there, only those
// count.
type Reach struct {
	AccountID, Account string
	Through            time.Time
	// Behind: it ends 14 days or more before every other one, as in Answer.
	Behind bool
}

// ConcernKind says what is wrong.
type ConcernKind string

// The concerns.
const (
	// ConcernShort and ConcernOver: the lines of a finished import come to less or more than its
	// statement says, by Amount.
	ConcernShort ConcernKind = "short"
	ConcernOver  ConcernKind = "over"
	// ConcernGap: a statement ends on From and the next one starts on To with a balance that differs
	// by Amount. Two files without balances raise no concern, because a quiet week is no gap.
	ConcernGap ConcernKind = "gap"
	// ConcernReceipt: a receipt of the shop Name waits for its payment for 14 days.
	ConcernReceipt ConcernKind = "receipt"
)

// Concern is something to look at. Amount is never negative, except for a gap, where it says which
// way the balance moved.
type Concern struct {
	Kind            ConcernKind
	ImportID, File  string
	AccountID, Name string // Name is the account, or the shop of a receipt
	Amount          money.Money
	From, To        time.Time
}

// Row is one import in the list.
type Row struct {
	ID string
	// File is the name of the file. It is empty for pasted text and for imports from before names
	// were kept.
	File string
	// Account is empty while it is not known.
	Account string
	// Part is what the file calls the account: a name, or at most the last four digits of its number. It
	// is empty when the file says nothing.
	Part string
	Kind Kind
	// Shop and Total are for a receipt, and for any import that brought in one payment. Total is what
	// it came to: above zero for money spent, below for money that came in. Nil when it is not known.
	Shop  string
	Total *money.Money
	// From and To are the days the file covers, zero when it does not say and has no lines.
	From, To time.Time
	// At is when it was finished, or begun while it is not.
	At     time.Time
	Counts Counts
	// Off is by how much the lines miss the statement: positive when they come to more. Nil when
	// they agree or the statement gives no balances.
	Off *money.Money
	// Unread: only a service can read the file, and nobody has agreed to that yet.
	Unread bool
	// ReadBy is the service that read the lines. Empty: they were read here.
	ReadBy string
	// Asks: something about the whole file is open, such as its account or its columns, and Add waits.
	// What is open about single lines is in Counts.Need.
	Asks bool
	// Waits: a receipt that waits for its payment.
	Waits     bool
	TakenBack bool
}
