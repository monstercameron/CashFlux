// SPDX-License-Identifier: MIT

// Package importtrail remembers what became of a transaction that a line of a file was booked as, so
// that the next file with the same line neither books it again nor drops it without a word.
package importtrail

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Print sums up what a person can change about a transaction, to notice that they did.
func Print(t domain.Transaction) string {
	day := ""
	if !t.Date.IsZero() {
		day = t.Date.Format(time.DateOnly)
	}
	parts := []any{
		t.AccountID, day, t.Payee, t.Desc, t.CategoryID, t.Amount, t.Splits, t.TransferAccountID, t.Tags, t.Owners(),
		t.Note, t.Custom, t.GoalID, t.ExcludeFromReports,
	}
	if t.IsMoneyBack() { // only then, so that the prints that were kept before this one was in them stay right
		parts = append(parts, "money back")
	}
	raw, err := json.Marshal(parts)
	if err != nil {
		return "" // A value that cannot be written cannot have been read either.
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

// Gone is what is left of a transaction that no longer exists.
type Gone struct {
	At time.Time `json:"at"`
	// Into is the transaction it was merged into. Empty when it was deleted.
	Into string `json:"into,omitempty"`
}

// Name is the name of the value that keeps it, among the household's named values.
func Name(transactionID string) string { return "cashflux:gone:" + transactionID }

// Text is the value to keep.
func (g Gone) Text() (string, error) {
	raw, err := json.Marshal(g)
	if err != nil {
		return "", fmt.Errorf("importtrail: encode: %w", err)
	}
	return string(raw), nil
}

// Read reads a value that was kept.
func Read(text string) (Gone, error) {
	var g Gone
	if err := json.Unmarshal([]byte(text), &g); err != nil {
		return Gone{}, fmt.Errorf("importtrail: decode: %w", err)
	}
	return g, nil
}

// maxMerges is how many merges in a row are followed. More of them can only be a circle.
const maxMerges = 100

// Follow returns the transaction that stands for one now, following merges. exists says whether a
// transaction is there, and kept returns what is left of one that is not. When nothing is there any
// more, ok is false and at is when it was deleted, or zero when that is not known.
func Follow(id string, exists func(string) bool, kept func(string) (Gone, bool, error)) (now string, at time.Time, ok bool, err error) {
	for range maxMerges {
		if exists(id) {
			return id, time.Time{}, true, nil
		}
		gone, found, err := kept(id)
		if err != nil || !found {
			return "", time.Time{}, false, err
		}
		if gone.Into == "" {
			return "", gone.At, false, nil
		}
		id, at = gone.Into, gone.At
	}
	return "", at, false, nil
}
