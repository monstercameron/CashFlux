// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// side is what formal/transactions/Transfer.tla knows of a transaction. The specification leaves out the
// account and the direction, which two sides of a transfer must not share.
type side struct {
	account string
	comesIn bool
	size    int64
	other   string // the side it is joined with, or empty
	gone    bool
	version int
}

// shown is a transaction on a page as it was at one moment. The form of a transfer is that of the side the
// money left, whichever side it is opened from.
type shown struct {
	ref     transactions.Ref
	form    transactions.Form
	record  domain.Transaction
	version int
}

// transferRun is the transactions of the specification next to the real ones.
type transferRun struct {
	f    *kerneltest.Fixture
	api  transactions.API
	ids  []string
	want map[string]side
}

func newTransferRun(t *testing.T) *transferRun {
	t.Helper()
	run := &transferRun{ids: []string{"a", "b", "c", "d"}, want: map[string]side{
		"a": {account: "checking", size: 100}, "b": {account: "savings", comesIn: true, size: 100},
		"c": {account: "card", comesIn: true, size: 200}, "d": {account: "savings", size: 200}}}
	run.f, run.api = household(t)
	for _, id := range run.ids {
		row := spent(id, "Bank "+id, "", day(16), run.want[id].size)
		if row.AccountID = run.want[id].account; run.want[id].comesIn {
			row.Amount = row.Amount.Neg()
		}
		kerneltest.Seed(t, run.f, kernel.Transactions, row)
	}
	return run
}

// look is Look: the page shows everything as it is now.
func (run *transferRun) look(t *testing.T) map[string]shown {
	t.Helper()
	page := map[string]shown{}
	for _, id := range run.ids {
		if !run.want[id].gone {
			page[id] = shown{refs(t, run.api, id)[0], form(t, run.api, id), record(t, run.f, kernel.Transactions, id), run.want[id].version}
		}
	}
	return page
}

// stale is CheckSeen: the error for a transaction that is not as the page shows it, or nil. One that was
// changed and changed back passes for the same, which the specification does not know.
func (run *transferRun) stale(t *testing.T, page map[string]shown, id string) error {
	t.Helper()
	if run.want[id].gone {
		return kernel.ErrNotFound
	}
	changed := refs(t, run.api, id)[0] != page[id].ref
	switch {
	case changed && page[id].version == run.want[id].version:
		t.Fatalf("%s has another stamp, and nobody changed it", id)
	case !changed && !reflect.DeepEqual(page[id].record, record(t, run.f, kernel.Transactions, id)):
		t.Fatalf("%s is not as the page shows it and has the same stamp", id)
	case changed:
		return kernel.ErrConflict
	}
	return nil
}

// join says why Join does not take place, or nothing.
func (run *transferRun) join(t *testing.T, page map[string]shown, from, to string) (code string, err error) {
	t.Helper()
	x, y := run.want[from], run.want[to]
	if err := run.stale(t, page, from); err != nil {
		return "", err
	}
	if x.other != "" {
		return transactions.ProblemPairTaken, nil
	}
	if err := run.stale(t, page, to); err != nil {
		return "", err
	}
	switch {
	case x.account == y.account:
		return transactions.ProblemPairSame, nil
	case y.other != "":
		return transactions.ProblemPairTaken, nil
	case x.comesIn == y.comesIn:
		return transactions.ProblemPairWay, nil
	case x.size != y.size:
		return transactions.ProblemPairAmount, nil
	}
	return "", nil
}

// both changes a transaction and the other side of its transfer.
func (run *transferRun) both(id string, change func(*side)) {
	for _, each := range []string{id, run.want[id].other} {
		if each != "" {
			next := run.want[each]
			change(&next)
			next.version++
			run.want[each] = next
		}
	}
}

// check holds the real transactions against those of the specification, and Balanced for them.
func (run *transferRun) check(t *testing.T) {
	t.Helper()
	groups := map[string][]domain.Transaction{}
	for _, id := range run.ids {
		want := run.want[id]
		if there := exists(t, run.f, kernel.Transactions, id); there == want.gone {
			t.Fatalf("%s is there: %v, want %+v", id, there, want)
		}
		if want.gone {
			continue
		}
		got := record(t, run.f, kernel.Transactions, id)
		amount := usd(want.size)
		if !want.comesIn {
			amount = amount.Neg()
		}
		if got.Amount != amount || got.AccountID != want.account || got.TransferAccountID != run.want[want.other].account || (got.TransferGroupID == "") != (want.other == "") {
			t.Fatalf("%s is %+v, want %+v", id, got, want)
		}
		if got.TransferGroupID != "" {
			groups[got.TransferGroupID] = append(groups[got.TransferGroupID], got)
		}
	}
	for group, sides := range groups {
		if len(sides) != 2 || run.want[sides[0].ID].other != sides[1].ID || sides[0].Amount.Amount+sides[1].Amount.Amount != 0 ||
			sides[0].TransferAccountID != sides[1].AccountID || sides[1].TransferAccountID != sides[0].AccountID {
			t.Fatalf("the transfer %s is not balanced: %+v", group, sides)
		}
	}
}

// The actions of formal/transactions/Transfer.tla on two pages: Look, Join, End, Edit and Remove, from
// either side and also with what a page showed before something changed. TLC checks every order of a few
// steps; here the real commands have to do the same in each of many steps (#304).
func TestTransfersFollowTheSpecification(t *testing.T) {
	r := rand.New(rand.NewPCG(304, 5))
	happened := map[string]int{}
	for range 100 {
		run := newTransferRun(t)
		pages := []map[string]shown{run.look(t), run.look(t)}
		for range 40 {
			page := pages[r.IntN(len(pages))]
			if sometimes(r, 4) {
				clear(page)
				for id, now := range run.look(t) {
					page[id] = now
				}
				continue
			}
			id, other := oneOf(r, run.ids...), oneOf(r, run.ids...)
			on, ok := page[id]
			with, both := page[other]
			if !ok {
				continue // the page shows that it is gone
			}
			action := r.IntN(12)
			if action >= 8 && action < 11 {
				id = on.form.ID // what the form changes
			}
			before, was, ref := run.f.Store.Dump(), run.want[id], page[id].ref
			why, code := run.stale(t, page, id), ""
			var name string
			var change func()
			var err error
			switch {
			case action < 6:
				if !both || id == other {
					continue
				}
				name = "join"
				code, why = run.join(t, page, id, other)
				_, err = run.api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: ref, Other: &with.ref})
				change = func() {
					run.both(id, func(s *side) { s.other = other })
					run.both(other, func(s *side) { s.other = id })
				}
			case action < 8:
				if why == nil && was.other == "" {
					continue
				}
				name = "end"
				_, err = run.api.EndTransfer(t.Context(), ref)
				change = func() { run.both(id, func(s *side) { s.other = "" }) }
			case action < 11:
				next := oneOf(r, int64(100), 200)
				if why == nil && next == was.size {
					continue
				}
				name = "edit"
				edit := on.form.Edit
				same(t, "the form is for", transactions.Ref{ID: edit.ID, Stamp: edit.Stamp}, ref)
				edit.Amount = size(next)
				// The specification knows no categories. A payment needs one that fits its direction, and an edit
				// without it is refused like any other step that is not allowed.
				if !on.record.IsTransfer() {
					switch {
					case sometimes(r, 4):
						if edit.CategoryID = ""; why == nil {
							code = transactions.ProblemCategory
						}
					case was.comesIn:
						edit.CategoryID = "pay"
					default:
						edit.CategoryID = "fun"
					}
				}
				_, err = run.api.Edit(t.Context(), edit)
				change = func() { run.both(id, func(s *side) { s.size = next }) }
			default:
				name = "remove"
				_, err = run.api.Remove(t.Context(), []transactions.Ref{ref})
				change = func() { run.both(id, func(s *side) { s.gone = true }) }
			}
			switch {
			case why != nil:
				if !errors.Is(err, why) {
					t.Fatalf("%s of %s and %s: %v, want %v", name, id, other, err, why)
				}
				name = "unseen " + name
			case code != "":
				if got := codes(t, err); !slices.Equal(got, []string{code}) {
					t.Fatalf("%s of %s and %s: %v, want %s", name, id, other, got, code)
				}
				name = code
			case err != nil:
				t.Fatalf("%s of %s and %s: %v", name, id, other, err)
			default:
				if was.other != "" {
					name += " of a transfer"
				}
				change()
			}
			if (why != nil || code != "") && !reflect.DeepEqual(run.f.Store.Dump(), before) {
				t.Fatalf("%s was refused and changed something", name)
			}
			happened[name]++
			run.check(t)
		}
	}
	for _, name := range []string{"join", "end of a transfer", "edit", "edit of a transfer", "remove", "remove of a transfer",
		"unseen join", "unseen end", "unseen edit", "unseen remove", transactions.ProblemPairTaken, transactions.ProblemPairAmount, transactions.ProblemCategory} {
		if happened[name] < 10 {
			t.Errorf("%q happened %d times, which says little: %v", name, happened[name], happened)
		}
	}
}
