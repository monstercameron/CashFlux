// SPDX-License-Identifier: MIT

package duplicates_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// However many copies there are and whatever each of them knows, a merge leaves one of them, with every
// tag, note and receipt that any of them had, and undo brings all of them back.
func TestAnyMergeKeepsOneAndLosesNothing(t *testing.T) {
	merged, more := 0, 0
	for round := range uint64(150) {
		dice := rand.New(rand.NewPCG(488, round))
		var rows []domain.Transaction
		for i := range 2 + dice.IntN(3) {
			id := fmt.Sprint("copy", i)
			row := typed(id, 10+dice.IntN(3))
			if dice.IntN(2) == 0 {
				row = pay(id, 10+dice.IntN(3), domain.TxnSourceImported, []string{"march", "april"}[dice.IntN(2)])
			}
			for _, tag := range []string{"work", "trip", "gift"} {
				if dice.IntN(3) == 0 {
					row.Tags = append(row.Tags, tag)
				}
			}
			if dice.IntN(2) == 0 {
				row.Note = []string{"with Ben", "Card 1234", "half of it"}[dice.IntN(3)]
			}
			for _, receipt := range []string{"photo", "invoice"} {
				if dice.IntN(3) == 0 {
					row.Attachments = append(row.Attachments, domain.AttachmentRef{ArtifactID: receipt})
				}
			}
			rows = append(rows, row)
		}
		f, api := household(t, rows...)
		before := f.Store.Dump()
		var all []string
		for _, row := range rows {
			all = append(all, row.ID)
		}
		c, err := api.Compare(t.Context(), "copy0", all)
		if errors.Is(err, kernel.ErrNotFound) {
			continue // Nothing looks like it.
		}
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Ticked) < 2 {
			continue
		}
		receipt, err := api.Merge(t.Context(), duplicates.Merge{Group: c.Entries, TickedIDs: c.Ticked})
		if err != nil {
			t.Fatal(err)
		}
		merged++
		if len(c.Ticked) > 2 {
			more++
		}
		var left []domain.Transaction
		others := 0
		for _, row := range kerneltest.All(t, f, kernel.Transactions) {
			if slices.Contains(c.Ticked, row.ID) {
				left = append(left, row)
			} else {
				others++
			}
		}
		if len(left) != 1 || others != len(rows)-len(c.Ticked) {
			t.Fatalf("round %d: of %v there are %d left, and %d others", round, c.Ticked, len(left), others)
		}
		for _, row := range rows {
			if !slices.Contains(c.Ticked, row.ID) {
				continue
			}
			for _, tag := range row.Tags {
				if !slices.Contains(left[0].Tags, tag) {
					t.Errorf("round %d: the tag %q of %s is lost: %v", round, tag, row.ID, left[0].Tags)
				}
			}
			for _, receipt := range row.Attachments {
				if !slices.Contains(left[0].Attachments, receipt) {
					t.Errorf("round %d: the receipt %s of %s is lost: %v", round, receipt.ArtifactID, row.ID, left[0].Attachments)
				}
			}
			if !strings.Contains(left[0].Note, row.Note) {
				t.Errorf("round %d: the note %q of %s is lost: %q", round, row.Note, row.ID, left[0].Note)
			}
		}
		if _, err := f.Undo(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
		if now := f.Store.Dump(); !reflect.DeepEqual(now, before) {
			t.Errorf("round %d: undo left %v, want %v", round, now, before)
		}
	}
	if merged < 50 || more < 10 {
		t.Errorf("only %d merges, %d of them of more than two", merged, more)
	}
}
