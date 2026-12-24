// SPDX-License-Identifier: MIT

package categories_test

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
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Whatever people do with their categories in whichever order: none is ever in itself, nothing names one that
// is gone, the household spends and earns the same as before, each total is that of the category itself and of
// those in it, and undo brings everything back.
func TestAnyOrderOfMovingAndMerging(t *testing.T) {
	r := rand.New(rand.NewPCG(418, 1))
	did := map[string]int{}
	for run := range 40 {
		f, api := everywhere(t)
		start := page(t, api, "")
		for step := range 15 {
			all := kerneltest.All(t, f, kernel.Categories)
			one, other := all[r.IntN(len(all))], all[r.IntN(len(all))]
			before := f.Store.Dump()
			name := []string{"move", "merge", "remove", "add"}[r.IntN(4)]
			var receipt kernel.Receipt
			var err error
			switch name {
			case "move":
				change := draft(t, api, one.ID)
				if change.PartOfID = other.ID; r.IntN(4) == 0 {
					change.PartOfID = ""
				}
				receipt, err = api.Edit(t.Context(), change)
			case "merge":
				var merged categories.Merged
				merged, err = api.Merge(t.Context(), merge(t, api, one.ID, categories.MergeTarget{ID: other.ID}))
				receipt = merged.Receipt
			case "remove":
				// One that is used cannot go without a place for what is in it. Mostly it is an unused one.
				if i := slices.IndexFunc(all, func(c domain.Category) bool { return strings.HasPrefix(c.ID, "new-") }); i >= 0 && r.IntN(4) > 0 {
					one = all[i]
				}
				var removed categories.Removed
				removed, err = api.Remove(t.Context(), one.ID, stamp(t, api, one.ID))
				receipt = removed.Receipt
			case "add":
				id := fmt.Sprintf("new-%d", step)
				receipt, err = api.Add(t.Context(), categories.Draft{ID: id, Name: id, Kind: categories.Kind(other.Kind), PartOfID: other.ID})
			}
			at := fmt.Sprintf("run %d, step %d: %s %s, %s", run, step, name, one.ID, other.ID)
			if err != nil {
				if !errors.Is(err, kernel.ErrInvalid) {
					t.Fatalf("%s: %v", at, err)
				}
				if did["refused"]++; !reflect.DeepEqual(f.Store.Dump(), before) {
					t.Fatalf("%s: refused, and still something changed", at)
				}
				continue
			}
			did[name]++
			if name == "merge" || name == "remove" {
				if left := naming(f, one.ID); len(left) > 0 {
					t.Fatalf("%s: these still name it: %v", at, left)
				}
			}
			partOf := map[string]string{"": ""}
			for _, c := range kerneltest.All(t, f, kernel.Categories) {
				partOf[c.ID] = c.ParentID
			}
			for id, in := range partOf {
				for range len(partOf) {
					if _, there := partOf[in]; !there {
						t.Fatalf("%s: %s is in %s, which is gone", at, id, in)
					}
					in = partOf[in]
				}
				if in != "" {
					t.Fatalf("%s: %s is in itself", at, id)
				}
			}
			now := page(t, api, "")
			if !reflect.DeepEqual(now.Spending.Total, start.Spending.Total) || !reflect.DeepEqual(now.Income.Total, start.Income.Total) {
				t.Fatalf("%s: spending and income were %v and %v and are %v and %v", at, start.Spending.Total, start.Income.Total, now.Spending.Total, now.Income.Total)
			}
			for _, c := range append(now.Spending.Categories, now.Income.Categories...) {
				partsMakeTotals(t, at, c)
			}
			if r.IntN(3) == 0 {
				did["undo"]++
				if _, err := f.Undo(t.Context(), receipt); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(f.Store.Dump(), before) {
					t.Fatalf("%s: undo did not bring everything back", at)
				}
			}
		}
	}
	for _, name := range []string{"move", "merge", "remove", "add", "refused", "undo"} {
		if did[name] < 10 {
			t.Errorf("%s only happened %d times", name, did[name])
		}
	}
}

func partsMakeTotals(t *testing.T, at string, c categories.Category) {
	t.Helper()
	var sum int64
	for _, in := range c.In {
		if partsMakeTotals(t, at, in); in.Activity == c.Activity {
			sum += in.Total.Amount.Amount
		} else {
			sum -= in.Total.Amount.Amount
		}
	}
	if c.Own != nil {
		sum += c.Own.Amount.Amount
	}
	if (c.Own != nil || sum != 0) && sum != c.Total.Amount.Amount {
		t.Fatalf("%s: %s says %d, and its parts make %d", at, c.Name, c.Total.Amount.Amount, sum)
	}
}
