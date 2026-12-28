// SPDX-License-Identifier: MIT

package kernel_test

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// sides are the two sides of formal/activity/HistoryKeeps.tla, each gone (0) or with a value.
type sides [2]int

// wrong reports whether a side is there without the other one.
func (s sides) wrong(side int) bool { return s[side] != 0 && s[1-side] == 0 }

// keepEntry is an entry of that model: the household before and after it, and the entry it undoes, or -1.
type keepEntry struct {
	was, left sides
	undoes    int
}

func (e keepEntry) touches(side int) bool { return e.was[side] != e.left[side] }

type keepModel []keepEntry

func (m keepModel) undone(i int) bool {
	for j := i + 1; j < len(m); j++ {
		if m[j].undoes == i && !m.undone(j) {
			return true
		}
	}
	return false
}

// since returns the later entries that count as a change of a side since entry i, oldest first.
func (m keepModel) since(i, side int) []keepEntry {
	var out []keepEntry
	for j := i + 1; j < len(m); j++ {
		if m[j].touches(side) && !m.undone(j) && m[j].undoes <= i {
			out = append(out, m[j])
		}
	}
	return out
}

// later reports whether any entry after i changed a side. The app puts something back only while the undo of it is the
// last entry on its records (unbroken). The specification lets it do so also when what came later was undone again.
func (m keepModel) later(i, side int) bool {
	return slices.ContainsFunc(m[i+1:], func(e keepEntry) bool { return e.touches(side) })
}

// may says whether entry i can be undone now, and what that leaves.
func (m keepModel) may(i int, now sides) (after sides, ok bool) {
	after = now
	for side := range after {
		if m[i].touches(side) {
			after[side] = m[i].was[side]
			if len(m.since(i, side)) > 0 || m[i].undoes >= 0 && m.later(i, side) {
				return now, false
			}
		}
	}
	stood := after
	for side := range stood {
		if m[i].touches(side) || len(m.since(i, side)) == 0 {
			continue
		}
		j := i + 1
		for !m[j].touches(side) {
			j++
		}
		stood[side] = m[j].was[side]
	}
	for side := range after {
		if after.wrong(side) && !now.wrong(side) && (!stood.wrong(side) || len(m.since(i, side)) > 0) {
			return now, false
		}
	}
	return after, !m.undone(i)
}

// stands returns the entry that an Undo of entry i is about: a command that is in force, or else the undo of it.
func (m keepModel) stands(i int) int {
	for m[i].undoes >= 0 {
		i = m[i].undoes
	}
	for j := i + 1; m.undone(i) && j < len(m); j++ {
		if m[j].undoes == i && !m.undone(j) {
			return j
		}
	}
	return i
}

// onlyThat agrees to an Undo that takes nothing else along, which is all that the model has.
func onlyThat(_ *kernel.Tx, back kernel.Reversal) error {
	if len(back.Entries) > 1 {
		return kernel.ErrConflict
	}
	return nil
}

var sideIDs = [2]string{"out", "back"}

// notAlone names a side that is there without the other one.
func notAlone(r kernel.Reader, _ kernel.Touched) ([]kernel.Breach, error) {
	all, err := kernel.ByID(r, kernel.Categories)
	var out []kernel.Breach
	for i, id := range sideIDs {
		_, there := all[id]
		if _, other := all[sideIDs[1-i]]; there && !other {
			out = append(out, kernel.Breach{Problem: kernel.Problem{Code: "test.alone", Args: []any{id}}, Records: []kernel.RecordRef{kernel.RefOf(kernel.Categories, id)}})
		}
	}
	return out, err
}

// become changes both sides to what a household has, in one command.
func become(now, next sides) kernel.Command {
	return kernel.Command{Name: "test.sides", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for i, id := range sideIDs {
			var err error
			switch {
			case now[i] == next[i]:
			case next[i] == 0:
				_, err = kernel.Delete(tx, kernel.Categories, id)
			default:
				err = kernel.Put(tx, kernel.Categories, side(id, next[i]))
			}
			if err != nil {
				return err
			}
		}
		return nil
	}}
}

func side(id string, value int) domain.Category {
	return category(id, id+string(rune('0'+value)))
}

// Random walks through formal/activity/HistoryKeeps.tla: an Undo from the history goes through when the model lets it, but
// for the case of later, and only then, and it leaves the same.
func TestWhatAnUndoMayLeaveMatchesItsModel(t *testing.T) {
	r := rand.New(rand.NewPCG(8, 15))
	seen := map[string]int{}
	for walk := range 400 {
		f := kerneltest.New(t, func(c *kernel.Config) {
			c.Invariants = []kernel.Hook{kernel.KeepOnUndo("test.alone", []string{kernel.Categories.Table()}, notAlone)}
		})
		now := sides{r.IntN(3), r.IntN(3)}
		for i, id := range sideIDs {
			if now[i] != 0 {
				kerneltest.Seed(t, f, kernel.Categories, side(id, now[i]))
			}
		}
		var m keepModel
		var ids []string
		for len(m) < 6 {
			f.Clock.Set(f.Clock.Now().Add(time.Minute)) // the history is in the order of time
			if next := (sides{r.IntN(3), r.IntN(3)}); len(m) == 0 || r.IntN(2) == 0 {
				if next != now {
					ids = append(ids, do(t, f, become(now, next)).EntryID)
					m, now = append(m, keepEntry{now, next, -1}), next
				}
				continue
			}
			i := m.stands(r.IntN(len(m)))
			after, ok := m.may(i, now)
			receipt, err := f.Reverse(t.Context(), ids[i], onlyThat)
			if (err == nil) != ok {
				t.Fatalf("walk %d: undoing entry %d of %+v with %v: %v, the model says %v", walk, i, m, now, err, ok)
			}
			if !ok {
				seen["refused"]++
				break
			}
			if after.wrong(0) || after.wrong(1) {
				seen["wrong again"]++
			}
			ids = append(ids, receipt.EntryID)
			m, now = append(m, keepEntry{now, after, i}), after
			got := sides{}
			for _, c := range kerneltest.All(t, f, kernel.Categories) {
				got[slices.Index(sideIDs[:], c.ID)] = int(c.Name[len(c.Name)-1] - '0')
			}
			if got != now {
				t.Fatalf("walk %d: undoing entry %d of %+v left %v, the model %v", walk, i, m, got, now)
			}
			seen["undone"]++
		}
	}
	if seen["refused"] < 50 || seen["undone"] < 100 || seen["wrong again"] < 20 {
		t.Errorf("the walks say little: %v", seen)
	}
}
