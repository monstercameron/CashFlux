// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// step is a part of a random plan: it stages or deletes a record, says something, settles, or attempts other steps.
type step struct {
	kind  int
	id    string
	keep  bool
	steps []step
}

const (
	stepPut = iota
	stepDelete
	stepNotify
	stepSettle
	stepAttempt
	stepKinds
)

func randomSteps(r *rand.Rand, depth int) []step {
	steps := make([]step, 1+r.IntN(6))
	for i := range steps {
		steps[i] = step{kind: r.IntN(stepKinds), id: string(rune('a' + r.IntN(4))), keep: r.IntN(2) == 0}
		if steps[i].kind == stepAttempt && depth > 0 {
			steps[i].steps = randomSteps(r, depth-1)
		}
	}
	return steps
}

// kept returns the steps without the attempts that are not kept.
func kept(steps []step) []step {
	var out []step
	for _, s := range steps {
		if s.kind != stepAttempt || s.keep {
			s.steps = kept(s.steps)
			out = append(out, s)
		}
	}
	return out
}

// take carries out the steps. A name grows with each time that its record is written, so it says how often that was.
func take(tx *kernel.Tx, steps []step) error {
	for _, s := range steps {
		var err error
		switch s.kind {
		case stepPut:
			before, _, readErr := kernel.Get(tx, kernel.Categories, s.id)
			err = errors.Join(readErr, store(tx, category(s.id, before.Name+s.id)))
		case stepDelete:
			_, err = kernel.Delete(tx, kernel.Categories, s.id)
		case stepNotify:
			tx.Notify("test." + s.id)
		case stepSettle:
			err = tx.Settle()
		case stepAttempt:
			err = tx.Attempt(func() (bool, error) { return s.keep, take(tx, s.steps) })
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// journaling is a reaction that writes down each change it is shown, so that one that it is shown twice, or not at all,
// leaves another household.
var journaling = kernel.Hook{Name: "journal", Tables: categoryTable, Run: func(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Categories)
	if err != nil {
		return err
	}
	for _, d := range deltas {
		if strings.HasPrefix(d.ID, "log ") {
			continue
		}
		line, says := "log "+d.ID, "gone"
		if d.After != nil {
			says = d.After.Name
		}
		log, _, err := kernel.Get(tx, kernel.Categories, line)
		if err := errors.Join(err, store(tx, category(line, log.Name+"|"+says))); err != nil {
			return err
		}
		tx.Notify("test.journal", d.ID, says)
	}
	return nil
}}

// Whatever a plan attempts, settles and gives up again, in a command or in the work of a reaction: it ends as if what was
// given up had never been in the plan. So do the records, the notices and what the reactions were shown.
func TestRandomAttemptsLeaveNothing(t *testing.T) {
	run := func(t *testing.T, steps []step, within bool) (any, []kernel.Change, []kernel.Notice) {
		f := kerneltest.New(t, func(c *kernel.Config) {
			c.Reactions = []kernel.Hook{journaling}
			if within {
				c.Reactions = append(c.Reactions, kernel.Hook{Name: "work", Tables: categoryTable, Run: func(tx *kernel.Tx) error {
					return tx.Follow(func() error { return take(tx, steps) }, []kernel.Hook{journaling})
				}})
			}
		})
		if _, err := f.Do(t.Context(), plan(func(tx *kernel.Tx) error { return store(tx, category("a", "A"), category("b", "B")) })); err != nil && !within {
			t.Fatal(err)
		}
		receipt, err := f.Do(t.Context(), plan(func(tx *kernel.Tx) error {
			if within {
				return store(tx, category("start", "start"))
			}
			return take(tx, steps)
		}))
		if err != nil {
			t.Fatal(err)
		}
		return f.Store.Dump(), receipt.Changes, receipt.Notices
	}
	for seed := range uint64(300) {
		steps := randomSteps(rand.New(rand.NewPCG(seed, 8)), 3)
		for _, within := range []bool{false, true} {
			dump, changes, notices := run(t, steps, within)
			wantDump, wantChanges, wantNotices := run(t, kept(steps), within)
			if fmt.Sprint(notices) != fmt.Sprint(wantNotices) || !reflect.DeepEqual(dump, wantDump) || len(changes) != len(wantChanges) {
				t.Fatalf("seed %d, within %v:\n%s\n got %v %v\nwant %v %v", seed, within, fmt.Sprint(steps), dump, notices, wantDump, wantNotices)
			}
		}
	}
}
