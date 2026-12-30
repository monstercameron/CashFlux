// SPDX-License-Identifier: MIT

package staging

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
)

// TrailPrefix is what the names of trails start with among the household's named values. The id of
// the import follows.
const TrailPrefix = "cashflux:import-trail:"

// Trail remembers which line of a file is which transaction, in the order of the file. Without it a
// payment whose payee, day or account was corrected would be booked again by the next file that has
// the same line, and one that was deleted would come back (#617).
type Trail []TrailEntry

// TrailEntry is one line of a file.
type TrailEntry struct {
	// Key is the dedupe.Key of the line as the file has it, before rules, and before edits in the review.
	Key string `json:"key"`
	// ID is the transaction that the line became, or the one that it was found to be already.
	ID string `json:"id"`
	// Print is importtrail.Print of the transaction as it was booked (after same-command workflows).
	// Empty on trails written before prints were recorded.
	Print string `json:"print,omitempty"`
	// LinkedBefore keeps the full pre-link transaction when an imported transfer linked an
	// existing counterpart payment, so taking the import back restores it exactly if unchanged (#617).
	LinkedBefore *domain.Transaction `json:"linkedBefore,omitempty"`
	// LinkedPrint is importtrail.Print of the linked payment immediately after linking (#617).
	LinkedPrint string `json:"linkedPrint,omitempty"`
	// LinkedGroup is the TransferGroupID assigned when linking, so partial edits keep both legs (#617).
	LinkedGroup string `json:"linkedGroup,omitempty"`
	// Now is the transaction that ID was merged into, or empty. It is not kept: merging says so itself.
	Now string `json:"-"`
}

// Trail returns what to remember about a batch that is being imported.
func (b Batch) Trail() Trail {
	var out Trail
	for _, row := range b.Rows {
		switch {
		case row.Key == "":
		case row.Approved():
			out = append(out, TrailEntry{Key: row.Key, ID: row.Transaction.ID})
		case row.Verdict == Duplicate && row.MatchID != "":
			out = append(out, TrailEntry{Key: row.Key, ID: row.MatchID})
		}
	}
	return out
}

// Text is the value to keep.
func (t Trail) Text() (string, error) {
	raw, err := json.Marshal(t)
	if err != nil {
		return "", fmt.Errorf("staging: encode import trail: %w", err)
	}
	return string(raw), nil
}

// ReadTrail reads a value that was kept. Without one the trail is empty.
func ReadTrail(text string) (Trail, error) {
	if text == "" {
		return nil, nil
	}
	var t Trail
	if err := json.Unmarshal([]byte(text), &t); err != nil {
		return nil, fmt.Errorf("staging: decode import trail: %w", err)
	}
	return t, nil
}

// booked is what is known about earlier files and the ledger. Each transaction stands for one line of
// the file that is read now, however many earlier files had it and whether it still has the same key.
// Lines whose transactions were merged into one are several lines all the same.
type booked struct {
	lines  map[string][]string // ids by the key of the line they came from
	ledger map[string][]string // ids by the key they have now
	now    map[string]string   // the transaction that stands for an id of lines, or "" when it is gone

	takenLine, takenEntry map[string]bool
}

func newBooked(existing []domain.Transaction, trails []Trail, key func(domain.Transaction) string) booked {
	b := booked{map[string][]string{}, map[string][]string{}, map[string]string{}, map[string]bool{}, map[string]bool{}}
	exists := map[string]bool{}
	for _, t := range existing {
		exists[t.ID] = true
		k := key(t)
		b.ledger[k] = append(b.ledger[k], t.ID)
	}
	// An import of which nothing is left was taken back, so its lines can be imported again.
	undone := map[string]bool{}
	for _, trail := range trails {
		left := false
		hasFileLine := false
		for _, e := range trail {
			if e.LinkedBefore != nil {
				continue
			}
			hasFileLine = true
			now := cmp.Or(e.Now, e.ID)
			if !exists[now] {
				now = ""
			}
			b.now[e.ID] = now
			left = left || now != ""
		}
		if hasFileLine && !left {
			for _, e := range trail {
				if e.LinkedBefore == nil {
					undone[e.ID] = true
				}
			}
		}
	}
	// Transactions that are still there come first, so that a line is only called deleted when no other
	// one can be it.
	for _, there := range []bool{true, false} {
		for _, trail := range trails {
			for _, e := range trail {
				if e.LinkedBefore != nil || e.Key == "" {
					continue
				}
				if (b.now[e.ID] != "") == there && !undone[e.ID] {
					b.lines[e.Key] = append(b.lines[e.Key], e.ID)
				}
			}
		}
	}
	return b
}

// line returns what a line of an earlier file with this key became, or "". The transaction does not
// stand for a line that only looks like it then.
func (b booked) line(key string) string {
	id := next(b.lines, key, b.takenLine)
	if id != "" {
		b.takenEntry[b.now[id]] = true
	}
	return id
}

// entry returns a transaction that has this key now, or "".
func (b booked) entry(key string) string { return next(b.ledger, key, b.takenEntry) }

// next takes the first id of a list that is still free.
func next(ids map[string][]string, key string, taken map[string]bool) string {
	for i, id := range ids[key] {
		if !taken[id] {
			taken[id] = true
			ids[key] = ids[key][i+1:]
			return id
		}
	}
	delete(ids, key)
	return ""
}

// Files returns a trail as other files are compared with it, one for each account.
func (t Trail) Files(importID string) []importtrail.File {
	var out []importtrail.File
	for _, e := range t {
		accountID, day, amount, text, ok := dedupe.ReadKey(e.Key)
		if e.LinkedBefore != nil || !ok {
			continue
		}
		at := slices.IndexFunc(out, func(f importtrail.File) bool { return f.AccountID == accountID })
		if at < 0 {
			at = len(out)
			out = append(out, importtrail.File{ID: importID, AccountID: accountID, Format: "earlier " + importID, Earlier: true})
		}
		out[at].Lines = append(out[at].Lines, importtrail.Line{ID: e.ID, Says: []importtrail.Said{{Day: day, Text: text, Amount: amount}}})
	}
	return out
}
