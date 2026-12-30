// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"fmt"
	"maps"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Three records are changed several times. Then their changes are undone and put back, one step back or forth on
// any of them, from the message or from the list. After every step the household is exactly what it was at that
// place, for as long as nobody changes anything else.
func TestAnyStepBackAndForthIsExact(t *testing.T) {
	const changes = 4
	names := []string{"a", "b", "c"}
	type record struct {
		values  []string // after each change, "" when it is gone
		message []kernel.Receipt
		entries []string
		at      int // how many of the changes are in force
	}
	for seed := range uint64(40) {
		f, random := kerneltest.New(t), dice(seed)
		records := make(map[string]*record)
		household := func() map[string]string {
			out := make(map[string]string)
			for _, c := range kerneltest.All(t, f, kernel.Categories) {
				out[c.ID] = c.Name
			}
			return out
		}
		for _, id := range names {
			records[id] = &record{values: []string{""}}
		}
		for i := range changes * len(names) {
			id := names[i%len(names)]
			r, value := records[id], fmt.Sprint(i%2)
			if i/len(names) == 2 && random.roll(2) == 0 {
				value = ""
			}
			command := put("test.put", category(id, value))
			if value == "" {
				command = remove("test.remove", id)
			}
			done := do(t, f, command)
			r.values, r.message, r.entries, r.at = append(r.values, value), append(r.message, done), append(r.entries, done.EntryID), r.at+1
		}
		for step := range 60 {
			id := names[random.roll(len(names))]
			r := records[id]
			back := r.at == changes || r.at > 0 && random.roll(2) == 0
			if !back {
				r.at++
			}
			i := r.at - 1
			var err error
			if random.roll(2) == 0 {
				r.message[i], err = f.Undo(t.Context(), r.message[i])
			} else {
				r.message[i], err = f.Reverse(t.Context(), r.entries[i], yes)
			}
			if err != nil {
				t.Fatalf("seed %d, step %d: change %d of %s, back %v: %v", seed, step, i, id, back, err)
			}
			if back {
				r.at--
			}
			want := make(map[string]string)
			for id, r := range records {
				if value := r.values[r.at]; value != "" {
					want[id] = value
				}
			}
			if got := household(); !maps.Equal(got, want) {
				t.Fatalf("seed %d, step %d: %v, want %v", seed, step, got, want)
			}
		}
	}
}

// What was undone does not come back over something that is in force, also when that looks the same.
func TestWhatIsInForceStandsInTheWay(t *testing.T) {
	to := func(name string) kernel.Command { return rename("a", func(string) string { return name }) }
	for title, after := range map[string][]string{"another value": {"C"}, "there and back": {"C", "A"}} {
		t.Run(title, func(t *testing.T) {
			f := kerneltest.New(t)
			do(t, f, put("test.add", category("a", "A")))
			changed := do(t, f, to("B"))
			undo, err := f.Undo(t.Context(), changed)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range after {
				do(t, f, to(name))
			}
			if _, err := f.Undo(t.Context(), undo); !errors.Is(err, kernel.ErrConflict) {
				t.Errorf("from the message: %v", err)
			}
			if _, err := f.Reverse(t.Context(), changed.EntryID, yes); problem(err) != "kernel.undo.changedSince" {
				t.Errorf("from the list: %v", err)
			}
			if got := kerneltest.All(t, f, kernel.Categories); len(got) != 1 || got[0].Name != after[len(after)-1] {
				t.Errorf("the household has %v", got)
			}
		})
	}
}
