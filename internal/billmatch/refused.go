// SPDX-License-Identifier: MIT

package billmatch

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// RefusedKey is the name of the saved value that holds the matches a person took apart: a JSON list
// of an occurrence's Key and a transaction's id, joined by "|". Such a pair is never matched again.
const RefusedKey = "cashflux:billmatch:refused"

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
