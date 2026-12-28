// SPDX-License-Identifier: MIT

package domain

import (
	"maps"
	"time"
)

// DebtMark is on a record of a debt that used to store what is owed as a positive number (#530). It
// says how the record came into the one convention, so that converting it again, here or on a device
// that syncs later, does nothing. A record of such a debt without a mark still has its old sign.
type DebtMark struct {
	// ID is the record the mark was made for. A copy of the record has another id, and its mark
	// says nothing about the copy.
	ID   string   `json:"id"`
	Read DebtRead `json:"read"`
	// Chosen is set when a person decided how to read the record. Otherwise the record showed it.
	Chosen bool `json:"chosen,omitempty"`
	// Was is the amount before. Day, Stated and Checks are what the entry was then: its day, the
	// first day whose statement can have it if it was cleared, and for a correction which balance it
	// makes right.
	Was    int64      `json:"was,omitempty"`
	Day    string     `json:"day,omitempty"`
	Stated string     `json:"stated,omitempty"`
	Checks DebtChecks `json:"checks,omitempty"`
	// WasBack is set when the entry was marked as money back and turned out to be spending.
	WasBack bool `json:"wasBack,omitempty"`
	// CoveredBy is the correction that made up for a kept entry, and Covers has the old amounts of
	// the entries a correction makes up for.
	CoveredBy string           `json:"coveredBy,omitempty"`
	Covers    map[string]int64 `json:"covers,omitempty"`
}

// DebtRead says how the sign of a record was read.
type DebtRead string

// The ways to read a sign.
const (
	// DebtNew is a record written after the conversion.
	DebtNew DebtRead = "new"
	// DebtTurned is a record that followed the account: what is owed was positive.
	DebtTurned DebtRead = "turned"
	// DebtKept is an entry that was money in or out already.
	DebtKept DebtRead = "kept"
	// DebtKeptAfter is a kept entry that was made after the correction of the same day.
	DebtKeptAfter DebtRead = "kept-after"
)

// DebtChecks says which entries a correction makes right.
type DebtChecks string

// The kinds of corrections.
const (
	DebtChecksBalance   DebtChecks = "balance"   // everything up to its day
	DebtChecksStatement DebtChecks = "statement" // what is cleared up to its day
)

// DebtRepair is on an account whose debt was converted. The amounts are read as people read them:
// what is owed is negative.
type DebtRepair struct {
	At time.Time `json:"at"`
	// Copy is the name of the full copy of the household from before.
	Copy   string `json:"copy"`
	Before int64  `json:"before"`
	After  int64  `json:"after"`
}

// CorrectsSign reports whether a change is the correction of a debt that turned the sign of its entry. The
// entry was written down the other way round then. No money goes the other way, as it would when somebody
// changes the amount.
func CorrectsSign(before, after Transaction) bool {
	was, is := before.DebtMark, after.DebtMark
	return is.Of(after.ID) && is.Read == DebtTurned &&
		(!was.Of(before.ID) || was.Read != DebtTurned || !maps.Equal(was.Covers, is.Covers))
}

// Of reports whether the mark was made for the record with this id.
func (m *DebtMark) Of(id string) bool { return m != nil && m.ID == id }
