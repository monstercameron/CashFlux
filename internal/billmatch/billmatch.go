// SPDX-License-Identifier: MIT

// Package billmatch links an expected recurring occurrence to the actual
// transaction that paid it (TX9). It is the pure logic behind the durable
// bill-match link (domain.TxnLinkBillMatch): given the recurring rules, their
// upcoming occurrences, and the ledger, it decides which transaction settles
// which occurrence, derives paid/unpaid state, and reports the variance between
// what was expected and what actually posted ("ran $2 over").
//
// It is deterministic and has no syscall/js dependency (unit-tested on native
// Go). The caller resolves noisy processor payees to clean names before calling
// (payeealias/TX1) and passes the resolved name on each transaction and
// occurrence, so matching keys on the merchant identity rather than raw strings.
//
// Matching rules (see Candidates / AutoMatches):
//   - amount within AmountTolerance (~5%) of the occurrence's expected amount;
//   - transaction date within DateWindowDays (±4) of the occurrence due date;
//   - the resolved payee matches (case-insensitively, substring either way) OR
//     the category matches when both carry one;
//   - a transaction settles at most one occurrence, and an occurrence is settled
//     by at most one transaction (1:1).
//
// AutoMatches returns only the UNAMBIGUOUS 1:1 pairs (exactly one candidate txn
// for an occurrence and that txn's only candidate occurrence is this one). Assign
// adds the payments that came late or early: one with the name of the bill pays the
// oldest occurrence that is open. What is left is for a person.
package billmatch

import (
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

// DateWindowDays is how far (in days) a transaction may sit from an occurrence's
// due date and still match it.
const DateWindowDays = 4

// AmountTolerancePermille is the amount tolerance as parts-per-thousand of the
// expected amount (50 = 5%). Variable bills wobble; a fixed floor keeps small
// bills matchable.
const AmountTolerancePermille = 50

// minToleranceMinor is the smallest absolute amount tolerance, so a tiny bill
// (where 5% rounds to near zero) still absorbs rounding.
const minToleranceMinor = 100 // $1.00 in cents

// Occurrence is one expected instance of a recurring rule the matcher reasons
// about: which rule, when it is due, and the expected magnitude/identity used to
// find its payment. AmountMinor is a positive magnitude (the expected outflow).
type Occurrence struct {
	RecurringID string
	// DueDate names the occurrence, and Day is when it is due if somebody put it on another day.
	DueDate, Day time.Time
	Payee        string // resolved display name (payeealias) or recurring label
	CategoryID   string
	AmountMinor  int64
	Currency     string
	// NotTxnIDs are transactions somebody said are not the payment.
	NotTxnIDs []string
	// State is what is known about it already. Only Assign looks at it.
	State State
	// Apart is true for the bill of a debt: which due date its payments are for is up to the debt, so only a
	// payment close to its day is matched here.
	Apart bool
	// DebtID is the loan or card that the bill pays, if any. What is charged on it never pays the bill, and
	// neither do the interest and fees of another debt.
	DebtID string
}

// day is when the payment is expected.
func (o Occurrence) day() time.Time {
	if o.Day.IsZero() {
		return o.DueDate
	}
	return o.Day
}

// Txn is one candidate transaction from the ledger. AmountMinor is signed as it
// reads in the ledger (an expense is negative); the matcher compares magnitudes.
// Payee is the resolved display name.
type Txn struct {
	ID          string
	AccountID   string // where it is entered
	Date        time.Time
	Payee       string
	CategoryID  string
	AmountMinor int64
	Currency    string
	// Transfer is true for money that went to another account of the household, and Pays has the bills that it
	// can pay. Its name and category alone say nothing.
	Transfer bool
	Pays     []string
	// Charge is true for interest and fees that are booked on a debt.
	Charge bool
}

// Match is a decided pairing of one occurrence and the transaction that settled
// it, with the variance (actual magnitude − expected magnitude): positive means
// the payment ran OVER the expected amount, negative means it came in under.
type Match struct {
	RecurringID   string
	DueDate       time.Time
	TxnID         string
	ExpectedMinor int64
	ActualMinor   int64 // magnitude of the matched transaction
	VarianceMinor int64 // ActualMinor − ExpectedMinor (signed)
}

// magnitude returns the absolute value of a signed minor amount, saturating
// math.MinInt64 to math.MaxInt64 so negation never wraps negative.
func magnitude(v int64) int64 {
	if v == math.MinInt64 {
		return math.MaxInt64
	}
	if v < 0 {
		return -v
	}
	return v
}

// absDiff returns |a - b| for two non-negative int64 magnitudes without overflow.
func absDiff(a, b int64) int64 {
	if a >= b {
		return a - b
	}
	return b - a
}

// tolerance returns the allowed amount deviation for an expected magnitude
// without intermediate multiplication overflow.
func tolerance(expectedMinor int64) int64 {
	mag := magnitude(expectedMinor)
	tol := (mag/1000)*AmountTolerancePermille + (mag%1000)*AmountTolerancePermille/1000
	if tol < minToleranceMinor {
		tol = minToleranceMinor
	}
	return tol
}

// CloseAmount reports whether an amount can be a payment of what was expected. The signs do not matter.
func CloseAmount(expectedMinor, paidMinor int64) bool {
	return absDiff(magnitude(paidMinor), magnitude(expectedMinor)) <= tolerance(expectedMinor)
}

// day canonicalizes a time to its UTC calendar day so mixed-zone due dates and
// transaction dates compare as "same day".
func day(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// absDaysBetween returns the absolute calendar-day distance between a and b
// without int64 time.Duration overflow for far-apart years.
func absDaysBetween(a, b time.Time) int64 {
	da, db := day(a), day(b)
	if da.Equal(db) {
		return 0
	}
	if da.Before(db) {
		da, db = db, da
	}
	// Days since Unix epoch using int64 seconds avoids time.Duration's ~292y cap.
	return (da.Unix() - db.Unix()) / 86400
}

// PayeeMatch reports whether two resolved payee names refer to the same merchant
// (case-insensitive exact match, or substring either direction when the shorter
// name is at least 3 characters).
func PayeeMatch(a, b string) bool { return payeeMatch(a, b) }

// payeeMatch reports whether two resolved payee names refer to the same merchant
// (case-insensitive exact match, or substring either direction when the shorter
// name is at least 3 characters so 1-2 character noise cannot match everything).
// Empty on either side is not a match — identity must be positively established
// by payee or category.
func payeeMatch(a, b string) bool {
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	shorter := len(a)
	if len(b) < shorter {
		shorter = len(b)
	}
	if shorter < 3 {
		return false
	}
	return strings.Contains(a, b) || strings.Contains(b, a)
}

// fits reports whether a payment is what an occurrence asks for, whatever its day and name: outflow transaction
// (negative amount), no charge on a debt when the bill pays one, same normalized currency, amount
// within tolerance, and not refused by somebody.
func fits(occ Occurrence, t Txn) bool {
	if occ.DebtID != "" && (occ.DebtID == t.AccountID || t.Charge) {
		return false
	}
	if t.AmountMinor >= 0 || occ.AmountMinor == 0 || slices.Contains(occ.NotTxnIDs, t.ID) {
		return false
	}
	oc, tc := strings.TrimSpace(occ.Currency), strings.TrimSpace(t.Currency)
	if oc != "" && tc != "" && !strings.EqualFold(oc, tc) {
		return false
	}
	return CloseAmount(occ.AmountMinor, t.AmountMinor)
}

// isCandidate reports whether txn could settle occ: it fits, its date is within the
// window, and identity is established by payee OR category.
func isCandidate(occ Occurrence, t Txn) bool {
	if !fits(occ, t) {
		return false
	}
	if absDaysBetween(t.Date, occ.day()) > DateWindowDays {
		return false
	}
	if t.Transfer {
		return slices.Contains(t.Pays, occ.RecurringID)
	}
	identity := payeeMatch(occ.Payee, t.Payee) ||
		(occ.CategoryID != "" && occ.CategoryID == t.CategoryID)
	return identity
}

// Candidates returns, for the given occurrence, every transaction that could
// settle it, best match first (closest amount, then closest date). Transactions
// whose ids are in the excluded set (already matched to another occurrence) are
// skipped, so a caller can enforce the 1:1 rule across occurrences.
func Candidates(occ Occurrence, txns []Txn, excluded map[string]bool) []Txn {
	var out []Txn
	for _, t := range txns {
		if excluded[t.ID] {
			continue
		}
		if isCandidate(occ, t) {
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		di := absDiff(magnitude(out[i].AmountMinor), magnitude(occ.AmountMinor))
		dj := absDiff(magnitude(out[j].AmountMinor), magnitude(occ.AmountMinor))
		if di != dj {
			return di < dj
		}
		gi := absDaysBetween(out[i].Date, occ.day())
		gj := absDaysBetween(out[j].Date, occ.day())
		if gi != gj {
			return gi < gj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// AutoMatches returns the unambiguous 1:1 pairings among the occurrences and
// transactions: an occurrence is auto-matched only when it has exactly one
// candidate transaction AND that transaction is the sole candidate of exactly
// one occurrence. Occurrences already settled (their key present in the
// alreadyMatched set) and their transactions are excluded up front, so a re-run
// after some links exist never double-matches. Results are ordered by due date
// then recurring id for determinism.
//
// alreadyMatched maps an occurrence key (RecurringID|YYYY-MM-DD) to the txn id
// that already settles it; those txn ids are treated as consumed.
func AutoMatches(occs []Occurrence, txns []Txn, alreadyMatched map[string]string) []Match {
	consumed := map[string]bool{}
	for _, txnID := range alreadyMatched {
		consumed[txnID] = true
	}

	// Build the candidate lists for the still-open occurrences.
	refused := refusedFor(occs)
	type occCands struct {
		occ   Occurrence
		cands []Txn
	}
	var open []occCands
	for _, occ := range occs {
		if _, done := alreadyMatched[Key(occ.RecurringID, occ.DueDate)]; done {
			continue
		}
		cands := slices.DeleteFunc(Candidates(occ, txns, consumed), func(c Txn) bool {
			return refused[occ.RecurringID][c.ID]
		})
		if len(cands) > 0 {
			open = append(open, occCands{occ: occ, cands: cands})
		}
	}

	// Count, per transaction, how many open occurrences list it as a candidate
	// (including multi-candidate occurrences). A 1:1 auto-match requires an
	// occurrence with exactly one candidate whose txn is not contended by any
	// other open occurrence.
	claims := map[string]int{}
	for _, oc := range open {
		for _, c := range oc.cands {
			claims[c.ID]++
		}
	}

	var out []Match
	used := map[string]bool{}
	for _, oc := range open {
		if len(oc.cands) != 1 {
			continue // ambiguous occurrence — leave for manual match
		}
		t := oc.cands[0]
		if claims[t.ID] != 1 || used[t.ID] {
			continue // txn contended by multiple occurrences — ambiguous
		}
		used[t.ID] = true
		out = append(out, pair(oc.occ, t))

	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].DueDate.Equal(out[j].DueDate) {
			return out[i].DueDate.Before(out[j].DueDate)
		}
		return out[i].RecurringID < out[j].RecurringID
	})
	return out
}

// pair is the match of an occurrence with its payment.
func pair(o Occurrence, t Txn) Match {
	expected, actual := magnitude(o.AmountMinor), magnitude(t.AmountMinor)
	return Match{RecurringID: o.RecurringID, DueDate: day(o.DueDate), TxnID: t.ID,
		ExpectedMinor: expected, ActualMinor: actual, VarianceMinor: actual - expected}
}

// Key returns the stable occurrence key (RecurringID|YYYY-MM-DD), matching
// domain.OccurrenceKey so the two layers agree on identity.
func Key(recurringID string, due time.Time) string {
	return recurringID + "|" + day(due).Format("2006-01-02")
}
