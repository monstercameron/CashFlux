// SPDX-License-Identifier: MIT

package syncengine

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// These tests walk through the small worlds of formal/goals/Meeting.tla and formal/workflows/SyncWorkedOut.tla with
// the code of a sync: all that two devices can do in a few steps, put together. That nobody is asked is in
// TestBothDevicesPayTheSameLoan of internal/websync, and the Undo after a sync in TestAnUndoCountsWhatASyncBrought of
// internal/kernel/loans.

// meetStep is a step of one of the specs: its kind, a number, and what it does here.
type meetStep struct {
	kind string
	n    int64
	do   workStep
}

// walked is what one device did, and what it has after it.
type walked struct {
	steps []meetStep
	did   []auditlog.Entry
	has   store.Dataset
}

func (w walked) String() string {
	var out []string
	for _, s := range w.steps {
		out = append(out, fmt.Sprint(s.kind, " ", s.n))
	}
	return strings.Join(out, ", ")
}

func (w walked) does(kind string) bool {
	return slices.ContainsFunc(w.steps, func(s meetStep) bool { return s.kind == kind })
}

// walks returns every way of doing up to most of these steps from start on. A step that is refused is not done.
func walks(t *testing.T, name string, start store.Dataset, most int, steps func(done walked) []meetStep) []walked {
	t.Helper()
	var out []walked
	last := []walked{{has: start}}
	for depth := range most {
		var next []walked
		for _, from := range last {
			for _, s := range steps(from) {
				d := newWorkDevice(t, from.has)
				d.host.at = inMay(s.do.day)
				id := fmt.Sprintf("%s-%d-%s-%d", name, depth, s.kind, s.n)
				did, err := d.try(id, s.do.do)
				if err != nil {
					continue
				}
				next = append(next, walked{steps: append(slices.Clone(from.steps), s), did: append(slices.Clone(from.did), did...), has: d.has()})
			}
		}
		out, last = append(out, next...), next
	}
	return out
}

// try does something at the time of the device, and returns what the history has of it. Nothing changes when it is
// refused.
func (d *workDevice) try(id string, plan func(tx *kernel.Tx) error) ([]auditlog.Entry, error) {
	d.host.last = nil
	if _, err := d.k.Do(d.t.Context(), kernel.Command{Name: "test." + id, Needs: kernel.ManageMembers, Plan: plan}); err != nil || len(d.host.last) == 0 {
		return nil, err
	}
	return []auditlog.Entry{{ID: id, At: d.host.at, Command: "test." + id, Changes: kernel.Describe(d.host.last)}}, nil
}

// everyMeeting lets each way of here meet each of there, in four parts at the same time.
func everyMeeting(t *testing.T, here, there []walked, meet func(t *testing.T, mine, theirs walked)) {
	const parts = 4
	for part := range parts {
		t.Run(fmt.Sprint("part ", part), func(t *testing.T) {
			t.Parallel()
			for i, mine := range here {
				for j, theirs := range there {
					if (i+j)%parts == part {
						meet(t, mine, theirs)
					}
				}
			}
		})
	}
}

// putTogether is what both have before anything is worked out: the records of there, and what people did here.
func putTogether(t *testing.T, here, there walked) store.Dataset {
	t.Helper()
	ds, mine := there.has, &recordReader{ds: here.has}
	defer mine.close()
	ds.Accounts, ds.Transactions, ds.TxnLinks, ds.Goals = slices.Clone(ds.Accounts), slices.Clone(ds.Transactions), slices.Clone(ds.TxnLinks), slices.Clone(ds.Goals)
	for _, e := range here.did {
		byApp := workedOutChanges(e)
		for _, c := range e.Changes {
			k := RecordKey{Table: c.Table, ID: c.ID}
			if c.Table == goalTable || byApp[k] != 0 {
				continue
			}
			raw, err := mine.get(k)
			if err == nil {
				err = putRecord(&ds, k, raw)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	ds.AuditEntries = slices.Concat(here.did, there.did)
	return ds
}

// fund is the book of Meeting.tla.
type fund struct {
	money       int64
	price, took map[string]int64
	came        bool
}

func (f *fund) take(p string) {
	now := min(f.money, f.price[p])
	f.money, f.took[p] = f.money-now, now
}

func (f *fund) giveBack(p string) { f.money, f.took[p] = f.money+f.took[p], 0 }

// oneDevice does steps as Meeting.tla says of one device, with the own purchase of each side. It is false when
// somebody takes out what is not there.
func (f *fund) oneDevice(own string, steps []meetStep) bool {
	for _, s := range steps {
		switch s.kind {
		case "enter":
			f.price[own] = s.n
			f.take(own)
		case "remove":
			f.giveBack(own)
			f.price[own] = 0
		case "correct":
			if f.giveBack("ahead"); true {
				f.price["ahead"] = s.n
			}
			if f.came {
				f.take("ahead")
			}
		case "move":
			if f.money += s.n; f.money < 0 {
				return false
			}
		case "day":
			if !f.came {
				f.came = true
				f.take("ahead")
			}
		}
	}
	return true
}

func (f *fund) String() string {
	out := fmt.Sprint(f.money)
	for _, p := range []string{"ahead", "one", "two"} {
		if f.took[p] > 0 {
			out += fmt.Sprintf(", %s %d", p, f.took[p])
		}
	}
	return out
}

func TestMeetingModel(t *testing.T) {
	const start, ahead = 2, 2
	day := func(done walked) int {
		if done.does("day") {
			return 10
		}
		return 3
	}
	settles := func(tx *kernel.Tx) error { return goalbook.Settle(tx) }
	stepsOf := func(own string) func(walked) []meetStep {
		return func(done walked) []meetStep {
			at := day(done) + len(done.steps)
			entered := slices.ContainsFunc(done.has.Transactions, func(row domain.Transaction) bool { return row.ID == own })
			var out []meetStep
			if entered {
				out = append(out, meetStep{"remove", 0, deletesPurchase(own, at)})
			} else {
				out = append(out, meetStep{"enter", 1, buysFor(own, 1, at, 3)}, meetStep{"enter", 2, buysFor(own, 2, at, 3)})
			}
			if !done.does("correct") {
				out = append(out, meetStep{"correct", 1, buysFor("ahead", 1, at, 10)})
			}
			if !done.does("day") {
				out = append(out, meetStep{"day", 0, workStep{"day", 10 + len(done.steps), settles}})
			}
			return append(out, meetStep{"move", 1, movesMoney(fmt.Sprint(own, "-in-", at), 1, at)}, meetStep{"move", -1, movesMoney(fmt.Sprint(own, "-out-", at), -1, at)})
		}
	}
	before := newWorkDevice(t, workHousehold(start)).run(buysFor("ahead", ahead, 1, 10)).has()
	here, there := walks(t, "one", before, 2, stepsOf("one")), walks(t, "two", before, 2, stepsOf("two"))
	if len(here) < 30 || len(there) != len(here) {
		t.Fatalf("only %d and %d ways", len(here), len(there))
	}
	everyMeeting(t, here, there, func(t *testing.T, mine, theirs walked) {
		// Both people have a say in the same record: they choose, see SyncMerge.tla.
		if mine.does("move") && theirs.does("move") || mine.does("correct") && theirs.does("correct") {
			return
		}
		var want []string
		for _, order := range [][2]walked{{theirs, mine}, {mine, theirs}} {
			book, done := &fund{money: start, price: map[string]int64{"ahead": ahead}, took: map[string]int64{}}, true
			for _, side := range order {
				own := "one"
				if strings.HasPrefix(side.did[0].ID, "two") {
					own = "two"
				}
				done = done && book.oneDevice(own, side.steps)
			}
			if book.oneDevice("", []meetStep{{kind: "day"}}); done {
				want = append(want, book.String())
			}
		}
		ds := putTogether(t, mine, theirs)
		_, sides, err := workOutAgain(&ds, mine.has, theirs.has, mine.did, theirs.did, func(string) bool { return true }, nil)
		if err == nil {
			_, err = repairGoals(&ds, goalSides(sides, mine.did, theirs.did)...)
		}
		if err != nil || len(sides) != 1 {
			t.Errorf("here %s; there %s: %d sides, %v", mine, theirs, len(sides), err)
			return
		}
		d := newWorkDevice(t, ds)
		d.host.at = inMay(20)
		if _, err := d.try("settle", settles); err != nil {
			t.Fatal(err)
		}
		if got := holdings(d.has()); !slices.Contains(want, got) {
			t.Errorf("here %s; there %s: the goal has %q, on one device %q", mine, theirs, got, want)
		}
	})
}

func TestSyncWorkedOutModel(t *testing.T) {
	share := func(month int64) string { return fmt.Sprintf("loan-interest-car-2026-%02d", month) }
	stepsOf := func(own string) func(walked) []meetStep {
		return func(done walked) []meetStep {
			at := 3 + len(done.steps)
			has := func(id string) bool {
				return slices.ContainsFunc(done.has.Transactions, func(row domain.Transaction) bool { return row.ID == id })
			}
			var out []meetStep
			for month := range int64(3) {
				month++
				if id := fmt.Sprint(own, month); has(id) {
					out = append(out, meetStep{"unpay", month, unpaysLoan(id, at)})
				} else {
					out = append(out, meetStep{"pay", month, paysLoan(id, 1000, time.Month(month), at)})
				}
				if id := fmt.Sprint("both", month); has(id) {
					out = append(out, meetStep{"remove", month, unpaysLoan(id, at)})
				}
				if has(share(month)) {
					out = append(out, meetStep{"write", month, workStep{"write", at, func(tx *kernel.Tx) error {
						row, err := kernel.Require(tx, kernel.Transactions, share(month))
						if err != nil {
							return err
						}
						row.Amount, row.ShareSource = money.New(-77_00, "USD"), domain.ShareByPerson
						return kernel.Put(tx, kernel.Transactions, row)
					}}})
				}
			}
			return out
		}
	}
	before := newWorkDevice(t, workLoan()).run(paysLoan("both1", 400, 1, 1), paysLoan("both2", 400, 2, 1)).has()
	here, there := walks(t, "one", before, 1, stepsOf("one")), walks(t, "two", before, 2, stepsOf("two"))
	if len(here) < 7 || len(there) < 50 {
		t.Fatalf("only %d and %d ways", len(here), len(there))
	}
	// onOne is the interest on one device that does the steps of both, or nothing when that is refused.
	onOne := func(t *testing.T, sides ...walked) []string {
		one := newWorkDevice(t, before)
		for _, side := range sides {
			for i, s := range side.steps {
				if s.kind == "remove" && !slices.ContainsFunc(one.has().Transactions, func(row domain.Transaction) bool { return row.ID == s.do.id[len("delete "):] }) {
					continue // both removed it
				}
				one.host.at = inMay(3 + i)
				if _, err := one.try(fmt.Sprint(s.kind, i), s.do.do); err != nil {
					return nil
				}
			}
		}
		return []string{interestOf(one.has())}
	}
	meet := func(t *testing.T, mine, theirs walked) {
		if mine.does("write") && theirs.does("write") {
			return
		}
		want := append(onOne(t, theirs, mine), onOne(t, mine, theirs)...)
		for _, again := range []bool{true, false} {
			ds, sides, err := putTogether(t, mine, theirs), []store.Dataset{mine.has, theirs.has}, error(nil)
			if again {
				_, sides, err = workOutAgain(&ds, mine.has, theirs.has, mine.did, theirs.did, func(string) bool { return true }, nil)
			}
			_, errLoans := repairLoans(&ds, inMay(9), sides...)
			if err := errors.Join(err, errLoans); err != nil {
				t.Fatal(err)
			}
			if got := interestOf(ds); !slices.Contains(want, got) {
				t.Errorf("here %s; there %s, done again %v: interest %s, on one device %s", mine, theirs, again, got, want)
			}
		}
	}
	t.Run("one step here", func(t *testing.T) { everyMeeting(t, here, there, meet) })
	t.Run("one step there", func(t *testing.T) { everyMeeting(t, there, here, meet) })
}
