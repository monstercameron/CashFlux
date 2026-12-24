// SPDX-License-Identifier: MIT

package activity

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// oldSortEntries reproduces the entry ordering from household.go prior to f73d4d128.
func oldSortEntries(h *household, raw []entry) []entry {
	entries := slices.Clone(raw)
	auditlog.Sort(entries)
	slices.SortStableFunc(entries, func(a, b entry) int {
		if days := h.day(b).Compare(h.day(a)); days != 0 {
			return days
		}
		return h.clock(b).Compare(h.clock(a))
	})
	return entries
}

// oldCategoryDescendants reproduces the fixed-point descendant loop from find.go prior to f73d4d128.
func oldCategoryDescendants(root string, categories []domain.Category) map[string]bool {
	records := map[string]bool{root: true}
	for range categories {
		before := len(records)
		for _, category := range categories {
			if records[category.ParentID] {
				records[category.ID] = true
			}
		}
		if len(records) == before {
			break
		}
	}
	return records
}

// TestActivityParityMatchesOriginal compares old and new history entry sorting (including equal
// timestamps, date-only legacy entries without Command, timezone offsets, and future dates) and
// category descendant traversal (including deep chains, branches, cycles, and dangling parents).
func TestActivityParityMatchesOriginal(t *testing.T) {
	locs := []*time.Location{
		time.UTC,
		time.FixedZone("UTC-5", -5*3600),
		time.FixedZone("UTC+9", 9*3600),
	}
	for seed := range uint64(20) {
		rng := rand.New(rand.NewPCG(439+seed, 2026))
		f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
		now := f.Clock.Now()

		// Build categories with chains, branches, self-cycles, multi-node cycles, and dangling parents.
		nCats := 12 + rng.IntN(16)
		cats := make([]domain.Category, nCats)
		for i := range cats {
			id := fmt.Sprintf("c%02d", i)
			parent := ""
			switch rng.IntN(8) {
			case 0:
				parent = id
			case 1:
				parent = fmt.Sprintf("c%02d", rng.IntN(nCats))
			case 2:
				parent = "missing"
			case 3, 4, 5:
				if i > 0 {
					parent = fmt.Sprintf("c%02d", rng.IntN(i))
				}
			}
			cats[i] = domain.Category{ID: id, Name: fmt.Sprintf("Cat %02d", i), Kind: domain.KindExpense, ParentID: parent}
		}
		kerneltest.Seed(t, f, kernel.Categories, cats...)

		// Build history entries with equal days, equal timestamps, future dates, non-UTC zones, and date-only legacy entries.
		nEntries := 60 + rng.IntN(40)
		entries := make([]auditlog.Entry, nEntries)
		for i := range entries {
			loc := locs[rng.IntN(len(locs))]
			dayOff := rng.IntN(40) - 10 // includes future dates
			base := now.In(loc).AddDate(0, 0, -dayOff)
			cmd := "transactions.edit"
			at := time.Date(base.Year(), base.Month(), base.Day(), rng.IntN(4)*6, rng.IntN(2)*30, 0, 0, loc)
			if rng.IntN(4) == 0 {
				// Earlier-version entry: date only (no Command, no Changes, midnight clock).
				cmd = ""
				at = time.Date(base.Year(), base.Month(), base.Day(), 0, 0, 0, 0, loc)
			}
			var changes []auditlog.RecordChange
			if cmd != "" {
				changes = []auditlog.RecordChange{{
					Table: kernel.Categories.Table(),
					ID:    cats[rng.IntN(nCats)].ID,
					Name:  fmt.Sprintf("Cat %d", i),
				}}
			}
			entries[i] = auditlog.Entry{
				ID:       fmt.Sprintf("e%03d", i%25), // force ID ties
				Command:  cmd,
				At:       at,
				Changes:  changes,
				EntityID: cats[rng.IntN(nCats)].ID,
			}
			if rng.IntN(2) == 0 {
				entries[i].ID = fmt.Sprintf("e%03d", i)
			}
		}
		kerneltest.Seed(t, f, kernel.History, entries...)

		svc := service{k: f.Kernel}
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
			h, err := svc.read(r, now)
			if err != nil {
				return 0, err
			}
			raw, err := kernel.List(r, kernel.History)
			if err != nil {
				return 0, err
			}
			want := oldSortEntries(h, raw)
			if !reflect.DeepEqual(h.entries, want) {
				t.Fatalf("seed %d: sorted entries mismatch (len got=%d want=%d)", seed, len(h.entries), len(want))
			}
			// Compare descendant sets for every category as root.
			for _, root := range cats {
				gotFinder, err := h.finder(View{Record: Ref{Kind: Category, ID: root.ID}})
				if err != nil {
					return 0, err
				}
				wantRecords := oldCategoryDescendants(root.ID, cats)
				if !reflect.DeepEqual(gotFinder.records, wantRecords) {
					t.Fatalf("seed %d root %s: descendants mismatch\ngot:  %v\nwant: %v", seed, root.ID, gotFinder.records, wantRecords)
				}
			}
			return 0, nil
		})
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
	}
}
