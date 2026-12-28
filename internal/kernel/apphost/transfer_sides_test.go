// SPDX-License-Identifier: MIT

package apphost_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
)

// sideOf is what one side of a transfer has of its own, as its bank and a person said it.
type sideOf struct {
	Day              time.Time
	Text, Note       string
	People           []string
	LeftOut, Cleared bool
	Amount           money.Money
}

func (e *c52Env) side(id string) sideOf {
	e.t.Helper()
	for _, x := range e.app.Transactions() {
		if x.ID == id {
			return sideOf{x.Date, x.Desc, x.Note, append([]string{}, slices.Sorted(slices.Values(x.Owners()))...), x.ExcludeFromReports, x.Cleared, x.Amount}
		}
	}
	e.t.Fatalf("%s is not there", id)
	return sideOf{}
}

// movedHome has a transfer from a to b whose sides come from two banks. Each has random details of its own.
func movedHome(t *testing.T, rnd *rand.Rand) *c52Env {
	e := newC52Env(t, c52Day(2026, 9, 28))
	e.addMember("ana", "Ana")
	e.addMember("ben", "Ben")
	e.addAccount("a", "Checking", domain.TypeChecking, "USD", 1000_00, "", false)
	e.addAccount("b", "Savings", domain.TypeSavings, "USD", 0, "", false)
	e.addCategory("food", "Food", categories.Spending)
	e.addCategory("pay", "Pay", categories.Income)
	people := [][]string{{}, {"ana"}, {"ben"}, {"ana", "ben"}}
	side := func(id, account string, in bool) transactions.Draft {
		return transactions.Draft{ID: id, AccountID: account, ComesIn: in, CategoryID: map[bool]string{true: "pay", false: "food"}[in], Payee: "Moved " + id, Amount: c52Money(100_00, "USD"),
			Day: c52Day(2026, 9, 4+rnd.IntN(8)), Note: []string{"", "note of " + id, "the same"}[rnd.IntN(3)],
			MemberIDs: people[rnd.IntN(4)], LeftOut: rnd.IntN(2) == 0, Cleared: rnd.IntN(2) == 0}
	}
	e.addTxn(side("out", "a", false))
	e.addTxn(side("in", "b", true))
	was := [2]sideOf{e.side("out"), e.side("in")}
	other := e.refOf("in")
	e.done(e.host.Transactions.MakeTransfer(e.ctx, transactions.Pairing{Transaction: e.refOf("out"), Other: &other}))
	if now := [2]sideOf{e.side("out"), e.side("in")}; !reflect.DeepEqual(now, was) {
		t.Fatalf("joining the two changed their details\n was %+v\n is %+v", was, now)
	}
	return e
}

// ways are all the ways in which a transfer, or something about it, is saved. Each returns the command and what
// both sides are after it.
var ways = map[string]func(e *c52Env, rnd *rand.Rand, out, in sideOf) (do func() (kernel.Receipt, error), wantOut, wantIn sideOf){
	"the form, unchanged": func(e *c52Env, rnd *rand.Rand, out, in sideOf) (func() (kernel.Receipt, error), sideOf, sideOf) {
		f, err := e.host.Transactions.Form(e.ctx, []string{"out", "in"}[rnd.IntN(2)], transactions.Seed{})
		return func() (kernel.Receipt, error) { return e.host.Transactions.Edit(e.ctx, f.Edit) }, out, wanted(e, err, in)
	},
	"the form, a note and the day": func(e *c52Env, rnd *rand.Rand, out, in sideOf) (func() (kernel.Receipt, error), sideOf, sideOf) {
		f, err := e.host.Transactions.Form(e.ctx, "out", transactions.Seed{})
		in = wanted(e, err, in)
		f.Edit.Note, f.Edit.Day = "new", c52Day(2026, 9, 20)
		out.Note, out.Day, in.Note, in.Day = "new", f.Edit.Day, "new", f.Edit.Day
		return func() (kernel.Receipt, error) { return e.host.Transactions.Edit(e.ctx, f.Edit) }, out, in
	},
	"the bulk edit": func(e *c52Env, rnd *rand.Rand, out, in sideOf) (func() (kernel.Receipt, error), sideOf, sideOf) {
		change := transactions.Change{Transactions: []transactions.Ref{e.refOf("in")}, MemberIDs: []string{"ben"}}
		if !slices.Equal(in.People, change.MemberIDs) {
			out.People, in.People = change.MemberIDs, change.MemberIDs
		}
		return func() (kernel.Receipt, error) { return e.host.Transactions.Change(e.ctx, change) }, out, in
	},
	"a rule that fits both sides": func(e *c52Env, _ *rand.Rand, out, in sideOf) (func() (kernel.Receipt, error), sideOf, sideOf) {
		rule := rules.Draft{ID: "r", Text: "Moved", Currency: "USD", Category: "food", MemberID: "ben", LeaveOut: true, Past: rules.Change}
		return func() (kernel.Receipt, error) { return e.host.Rules.Add(e.ctx, rule) }, out, in
	},
	"a file with one side": func(e *c52Env, _ *rand.Rand, out, in sideOf) (func() (kernel.Receipt, error), sideOf, sideOf) {
		return e.importing("a", fmt.Sprintf("Date,Description,Amount\n%s,OUT 77,-100.00\n", out.Day.Format(time.DateOnly))), out, in
	},
	"a file with the other side": func(e *c52Env, _ *rand.Rand, out, in sideOf) (func() (kernel.Receipt, error), sideOf, sideOf) {
		return e.importing("b", fmt.Sprintf("Date,Description,Amount\n%s,IN 77,100.00\n", in.Day.Format(time.DateOnly))), out, in
	},
	"a workflow that moves money": func(e *c52Env, _ *rand.Rand, out, in sideOf) (func() (kernel.Receipt, error), sideOf, sideOf) {
		e.done(e.host.Workflows.Add(e.ctx, workflows.Draft{ID: "w", Name: "Weekly", On: true, Start: workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Weekly, FirstDay: c52Day(2026, 9, 29)},
			Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "a", ToAccountID: "b", Amount: c52Money(100_00, "USD")}}}))
		return func() (kernel.Receipt, error) {
			ran, err := e.host.Workflows.Run(e.ctx, "w", "press")
			return ran.Receipt, err
		}, out, in
	},
	"the assistant moves money": func(e *c52Env, _ *rand.Rand, out, in sideOf) (func() (kernel.Receipt, error), sideOf, sideOf) {
		amount := domain.AssistantFact{Kind: string(assistant.ChangeTransfer), Name: "Checking", Other: "Savings", Amount: c52Money(100_00, "USD"), Day: c52Day(2026, 9, 28)}
		return e.proposed(domain.AIChange{ID: "c", AccountID: "a", ToAccountID: "b", Says: amount}), out, in
	},
	"the assistant joins a copy": func(e *c52Env, _ *rand.Rand, out, in sideOf) (func() (kernel.Receipt, error), sideOf, sideOf) {
		e.copied(out)
		return e.proposed(domain.AIChange{ID: "c", TransactionIDs: []string{"out", e.copyID()}, Says: domain.AssistantFact{Kind: string(assistant.ChangeMerge)}}), sideOf{}, in
	},
	"a copy is merged": func(e *c52Env, _ *rand.Rand, out, in sideOf) (func() (kernel.Receipt, error), sideOf, sideOf) {
		e.copied(out)
		seen, err := e.host.Duplicates.Compare(e.ctx, e.copyID(), []string{"out", e.copyID()})
		in = wanted(e, err, in)
		merge := duplicates.Merge{Group: seen.Entries, TickedIDs: []string{"out", e.copyID()}}
		return func() (kernel.Receipt, error) {
			return e.host.Duplicates.Merge(e.ctx, merge)
		}, sideOf{}, in
	},
	"quick add of another transfer": func(e *c52Env, _ *rand.Rand, out, in sideOf) (func() (kernel.Receipt, error), sideOf, sideOf) {
		e.addTxn(transactions.Draft{ID: "more", AccountID: "a", CategoryID: "food", Payee: "Moved out", Amount: c52Money(100_00, "USD"), Day: out.Day, Note: "typed"})
		more := transactions.Pairing{Transaction: e.refOf("more"), NewID: "more-in", AccountID: "b"}
		return func() (kernel.Receipt, error) { return e.host.Transactions.MakeTransfer(e.ctx, more) }, out, in
	},
}

func wanted(e *c52Env, err error, side sideOf) sideOf {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
	return side
}

// importing reads a file in which a side of the transfer is, says so where that is asked, and returns the step that
// adds it.
func (e *c52Env) importing(account, data string) func() (kernel.Receipt, error) {
	e.t.Helper()
	if _, err := e.host.Documents.Read(e.ctx, "file", documents.File{Name: "file", AccountID: account, Data: []byte(data)}); err != nil {
		e.t.Fatal(err)
	}
	r := e.answered("file", map[documents.QuestionKind]string{documents.QuestionSign: documents.SignMinus})
	for _, l := range r.Lines.Need {
		e.done(e.host.Documents.Decide(e.ctx, "file", documents.Decision{Kind: documents.Same}, l.ID))
	}
	if r = e.answered("file", nil); r.Counts.Here != 1 {
		e.t.Fatalf("the side of the transfer is not found: %+v", r.Counts)
	}
	return func() (kernel.Receipt, error) { return e.host.Documents.Add(e.ctx, "file", r.Stamp) }
}

// copied books the side that goes out once more, from a file, and then doubts that it is a payment of its own.
func (e *c52Env) copied(out sideOf) {
	e.t.Helper()
	r := e.readFile("copy", fmt.Sprintf("Date,Description,Amount\n%s,Moved out 77,-100.00\n", out.Day.Format(time.DateOnly)))
	for _, l := range slices.Concat(r.Lines.Need, r.Lines.Here) {
		e.done(e.host.Documents.Decide(e.ctx, "copy", documents.Decision{Kind: documents.Separate}, l.ID))
	}
	e.addFile("copy")
	e.done(e.host.Duplicates.AskAgain(e.ctx, e.copyID()))
}

func (e *c52Env) copyID() string {
	e.t.Helper()
	for _, x := range e.app.Transactions() {
		if x.SourceDocID == "copy" {
			return x.ID
		}
	}
	e.t.Fatal("the copy is not there")
	return ""
}

// proposed stores a change that the assistant proposes and returns the step that approves it.
func (e *c52Env) proposed(change domain.AIChange) func() (kernel.Receipt, error) {
	e.t.Helper()
	raw, err := json.Marshal(domain.AIProposal{ID: "p", ConversationID: "talk", Changes: []domain.AIChange{change}})
	if err == nil {
		err = e.app.SetKV("cashflux:proposal:p", string(raw))
	}
	if err != nil {
		e.t.Fatal(err)
	}
	p, err := e.host.Assistant.Proposal(e.ctx, "p")
	if err != nil || p.Changes[0].Problem != nil {
		e.t.Fatalf("%v, %+v", err, p.Changes)
	}
	return func() (kernel.Receipt, error) {
		return e.host.Assistant.Approve(e.ctx, assistant.Approval{ProposalID: "p", ChangeIDs: []string{change.ID}, Stamp: p.Stamp})
	}
}

// Whatever is saved, and wherever, each side of a transfer keeps what its bank and a person said about it, apart
// from what was changed. Undo and Redo are exact.
func TestTheSidesOfATransferKeepTheirOwnInEveryWayToSave(t *testing.T) {
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for seed := range uint64(12) {
				rnd := rand.New(rand.NewPCG(seed, 11))
				e := movedHome(t, rnd)
				do, wantOut, wantIn := way(e, rnd, e.side("out"), e.side("in"))
				e.exactly(fmt.Sprint(name, ", seed ", seed), do)
				if got := e.side("in"); !reflect.DeepEqual(got, wantIn) {
					t.Errorf("seed %d: the side that comes in is\n %+v, want\n %+v", seed, got, wantIn)
				}
				if wantOut.Day.IsZero() {
					continue // It was joined with a copy, and may have the details of that.
				}
				if got := e.side("out"); !reflect.DeepEqual(got, wantOut) {
					t.Errorf("seed %d: the side that goes out is\n %+v, want\n %+v", seed, got, wantOut)
				}
			}
		})
	}
}
