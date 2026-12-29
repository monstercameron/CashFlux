// SPDX-License-Identifier: MIT

package billmatch

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// RefusedKey is the name of the saved value that holds the matches a person took apart: a JSON list
// of an occurrence's Key and a transaction's id, joined by "|". The app never matches that payment to
// any due date of that same bill again by itself; linking by hand and other bills stay possible.
const RefusedKey = "cashflux:billmatch:refused"

// RefusedTxn returns the transaction id from a saved pair when it was taken off recurringID,
// whatever its due date.
func RefusedTxn(pair, recurringID string) (string, bool) {
	rest, ok := strings.CutPrefix(pair, recurringID+"|")
	if !ok {
		return "", false
	}
	_, txnID, ok := strings.Cut(rest, "|")
	return txnID, ok && txnID != ""
}

// refusedFor collects every transaction refused for each recurring id across all occurrences.
func refusedFor(occs []Occurrence) map[string]map[string]bool {
	var out map[string]map[string]bool
	for _, o := range occs {
		for _, id := range o.NotTxnIDs {
			if out == nil {
				out = map[string]map[string]bool{}
			}
			if out[o.RecurringID] == nil {
				out[o.RecurringID] = map[string]bool{}
			}
			out[o.RecurringID][id] = true
		}
	}
	return out
}

// Refuse adds a pair to the saved value.
func Refuse(saved, recurringID string, due time.Time, transactionID string) (string, error) {
	var pairs []string
	if saved != "" {
		if err := json.Unmarshal([]byte(saved), &pairs); err != nil {
			return "", fmt.Errorf("billmatch: read the matches that were taken apart: %w", err)
		}
	}
	pair := Key(recurringID, due) + "|" + transactionID
	if !slices.Contains(pairs, pair) {
		pairs = append(pairs, pair)
	}
	raw, err := json.Marshal(pairs)
	if err != nil {
		return "", fmt.Errorf("billmatch: write the matches that were taken apart: %w", err)
	}
	return string(raw), nil
}
