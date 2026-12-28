// SPDX-License-Identifier: MIT

package billmatch

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// State says what is known about an occurrence besides the payments that are matched to it.
type State int

const (
	// Open means that its payment is still missing.
	Open State = iota
	// Dealt means that somebody marked it as paid, or that it is from before the bill was kept. Its payment can
	// still show up.
	Dealt
	// Booked means that the app booked it. No other payment is looked for.
	Booked
	// Skipped means that there is no payment for it.
	Skipped
)

// earliestDays is how long before its day a payment can be for an occurrence: a month.
const earliestDays = 31

// Assign returns which payment pays which occurrence. A payment pays one of them:
//
//   - the one within DateWindowDays of it, when there is no doubt about that (AutoMatches);
//   - else, when it has the name of the bill, the oldest one that is open;
//   - else, when everything until its day is paid, the next one, never one further ahead.
//
// Only what is known to be paid counts for the last one. When an earlier occurrence was marked by hand, booked by
// the app or is from before the bill was kept, a payment that comes after it can be the one for it, and is left
// to a person. A payment that fits two bills is left as well. today bounds the payments: one that is planned
// for a later day pays nothing yet unless it is close to its due date.
//
// A payment that has found its occurrence can leave no doubt about another one, so Assign looks until it finds
// nothing more. Another call with what it returned would add nothing.
func Assign(occs []Occurrence, txns []Txn, alreadyMatched map[string]string, today time.Time) []Match {
	matched := make(map[string]string, len(alreadyMatched))
	maps.Copy(matched, alreadyMatched)
	var out []Match
	for {
		found := look(occs, txns, matched, today)
		if len(found) == 0 {
			break
		}
		for _, m := range found {
			matched[Key(m.RecurringID, m.DueDate)] = m.TxnID
		}
		out = append(out, found...)
	}
	slices.SortStableFunc(out, func(a, b Match) int {
		return cmp.Or(a.DueDate.Compare(b.DueDate), cmp.Compare(a.RecurringID, b.RecurringID))
	})
	return out
}

// look goes over the payments once for Assign.
func look(occs []Occurrence, txns []Txn, alreadyMatched map[string]string, today time.Time) []Match {
	near := make([]Occurrence, 0, len(occs))
	for _, o := range occs {
		if o.State != Booked {
			near = append(near, o)
		}
	}
	out := AutoMatches(near, txns, alreadyMatched)
	paid, used := map[string]bool{}, map[string]bool{}
	for key, txnID := range alreadyMatched {
		paid[key], used[txnID] = true, true
	}
	for _, m := range out {
		paid[Key(m.RecurringID, m.DueDate)], used[m.TxnID] = true, true
	}
	bills := byBill(occs)
	rest := slices.DeleteFunc(slices.Clone(txns), func(t Txn) bool { return used[t.ID] || day(t.Date).After(day(today)) })
	slices.SortFunc(rest, func(a, b Txn) int { return cmp.Or(day(a.Date).Compare(day(b.Date)), cmp.Compare(a.ID, b.ID)) })
	for _, t := range rest {
		var of []Occurrence
		count := 0
		for _, bill := range bills {
			if slices.ContainsFunc(bill, func(o Occurrence) bool { return named(o, t) }) {
				of, count = bill, count+1
			}
		}
		if count != 1 || slices.ContainsFunc(of, func(o Occurrence) bool { return o.Apart || slices.Contains(o.NotTxnIDs, t.ID) }) {
			continue
		}
		o, ok := oldestOpen(of, t, paid)
		if !ok {
			continue
		}
		paid[Key(o.RecurringID, o.DueDate)] = true
		out = append(out, pair(o, t))
	}
	return out
}

// byBill returns the occurrences of each bill, the earliest first, and the bills by id.
func byBill(occs []Occurrence) [][]Occurrence {
	sorted := slices.Clone(occs)
	slices.SortStableFunc(sorted, func(a, b Occurrence) int {
		return cmp.Or(cmp.Compare(a.RecurringID, b.RecurringID), day(a.day()).Compare(day(b.day())))
	})
	var out [][]Occurrence
	for i, o := range sorted {
		if i == 0 || sorted[i-1].RecurringID != o.RecurringID {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], o)
	}
	return out
}

// oldestOpen returns the occurrence of a bill that a payment pays which is not close to any.
func oldestOpen(bill []Occurrence, t Txn, paid map[string]bool) (Occurrence, bool) {
	reach := day(t.Date).AddDate(0, 0, DateWindowDays)
	next := slices.IndexFunc(bill, func(o Occurrence) bool { return day(o.day()).After(reach) })
	if next < 0 {
		next = len(bill)
	}
	for _, o := range bill[:next] {
		// One that was skipped is paid after all by a payment close to it: of two such payments only the second is
		// for the next one.
		asks := o.State == Open || o.State == Skipped && absDaysBetween(t.Date, o.day()) <= DateWindowDays
		if asks && !paid[Key(o.RecurringID, o.DueDate)] {
			return o, named(o, t)
		}
	}
	if next == 0 || next == len(bill) {
		return Occurrence{}, false
	}
	last, o := bill[next-1], bill[next]
	known := last.State == Skipped || paid[Key(last.RecurringID, last.DueDate)]
	free := o.State == Open && !paid[Key(o.RecurringID, o.DueDate)]
	return o, known && free && absDaysBetween(t.Date, o.day()) <= earliestDays && named(o, t)
}

// named reports whether a payment has the name of a bill and is what an occurrence asks for, on whatever day.
func named(o Occurrence, t Txn) bool {
	if !fits(o, t) {
		return false
	}
	if t.Transfer {
		return slices.Contains(t.Pays, o.RecurringID)
	}
	return HasName(t.Payee, o.Payee)
}

// HasName reports whether a text has a name in it as whole words, whatever the case. A shorter text never has a
// longer name.
func HasName(text, name string) bool {
	text, name = plainWords(text), plainWords(name)
	if name == "" || len(text) < len(name) {
		return false
	}
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	first, _ := utf8.DecodeRuneInString(name)
	last, _ := utf8.DecodeLastRuneInString(name)
	for off := 0; off <= len(text)-len(name); {
		at := strings.Index(text[off:], name)
		if at < 0 {
			return false
		}
		start := off + at
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[start+len(name):])
		if (start == 0 || !isWord(first) || !isWord(before)) &&
			(start+len(name) == len(text) || !isWord(last) || !isWord(after)) {
			return true
		}
		_, size := utf8.DecodeRuneInString(text[start:])
		off = start + size
	}
	return false
}

func plainWords(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }
