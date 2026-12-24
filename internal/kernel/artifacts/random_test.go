// SPDX-License-Identifier: MIT

package artifacts_test

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
)

// Files are added with little room, attached, taken off, removed, brought back and tidied up in any
// order, with the steps of formal/artifacts/Files.tla. Every file that has a record comes back as it
// was, one in use never goes, a refusal changes nothing, and in the end only files with a record are
// left.
func TestAnyOrderKeepsTheFiles(t *testing.T) {
	const room = 300
	full, inUse, back := 0, 0, 0
	for round := range uint64(60) {
		dice := rand.New(rand.NewPCG(430, round))
		f, files, api := start(t)
		household(t, f)
		files.Allow(room)
		nothingElse := func(kernel.Reader) (map[string]bool, error) { return nil, nil }
		there, uses, removed := map[string]string{}, map[string]map[artifacts.Target]bool{}, map[string]kernel.Receipt{}
		pick := func(of map[string]string) string {
			if len(of) == 0 {
				return ""
			}
			return slices.Sorted(maps.Keys(of))[dice.IntN(len(of))]
		}
		contents := map[string]string{}
		for step := range 40 {
			before := f.Store.Dump()
			refused := func(err error) {
				t.Helper()
				if err == nil || !reflect.DeepEqual(before, f.Store.Dump()) {
					t.Fatalf("round %d, step %d: a refusal (%v) changed something", round, step, err)
				}
			}
			switch dice.IntN(6) {
			case 0, 1:
				id := fmt.Sprint("f", step)
				data := "%PDF-" + strings.Repeat(string(rune('a'+step%26)), 1+dice.IntN(100))
				_, err := api.Add(t.Context(), artifacts.Draft{FileID: id, Upload: artifacts.Upload{Name: id + ".pdf", Data: []byte(data)}})
				if err != nil {
					if !errors.Is(err, kernel.ErrInvalid) {
						t.Fatal(err)
					}
					full++
					refused(err)
					continue
				}
				there[id], contents[id], uses[id] = data, data, map[artifacts.Target]bool{}
			case 2:
				if id := pick(there); id != "" {
					to := []artifacts.Target{{Kind: artifacts.ForTransaction, RecordID: "pay-ours"}, {Kind: artifacts.ForAccount, RecordID: "ours"}}[dice.IntN(2)]
					if uses[id][to] {
						if _, err := api.Detach(t.Context(), id, to); err != nil {
							t.Fatal(err)
						}
						delete(uses[id], to)
					} else {
						if _, err := api.Attach(t.Context(), id, to); err != nil {
							t.Fatal(err)
						}
						uses[id][to] = true
					}
				}
			case 3:
				if id := pick(there); id != "" {
					receipt, err := api.Remove(t.Context(), []string{id})
					if len(uses[id]) > 0 {
						inUse++
						refused(err)
						continue
					}
					if err != nil {
						t.Fatal(err)
					}
					removed[id] = receipt
					delete(there, id)
				}
			case 4:
				for _, id := range slices.Sorted(maps.Keys(removed)) {
					if _, err := f.Undo(t.Context(), removed[id]); err != nil {
						t.Fatal(err)
					}
					there[id] = contents[id]
					delete(removed, id)
					back++
					break
				}
			case 5:
				if _, err := f.TidyFiles(t.Context(), nothingElse); err != nil {
					t.Fatal(err)
				}
			}
			if got := page(t, api, artifacts.View{}); got.Found != len(there) {
				t.Fatalf("round %d, step %d: %d files, want %d", round, step, got.Found, len(there))
			}
			for id, data := range there {
				got, err := api.Contents(t.Context(), id)
				if err != nil || string(got.Data) != data {
					t.Fatalf("round %d, step %d: %s is %q, %v, want %q", round, step, id, got.Data, err, data)
				}
			}
		}
		f.Clock.Set(f.Now().AddDate(0, 0, 91)) // No removal can be undone any more.
		if _, err := f.TidyFiles(t.Context(), nothingElse); err != nil {
			t.Fatal(err)
		}
		if got, want := files.IDs(), slices.Sorted(maps.Keys(there)); !slices.Equal(got, want) {
			t.Errorf("round %d: in the end %v are kept, want %v", round, got, want)
		}
	}
	if full < 50 || inUse < 20 || back < 20 {
		t.Errorf("no room %d times, in use %d times, brought back %d times", full, inUse, back)
	}
}
