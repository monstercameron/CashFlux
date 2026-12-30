// SPDX-License-Identifier: MIT

package apphost_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
)

// exactly runs a command, takes it back, and does it again. What is stored must be the same as before it,
// and then the same as after it.
func (e *c52Env) exactly(where string, do func() (kernel.Receipt, error)) {
	e.t.Helper()
	before := e.stored()
	done, err := do()
	if err != nil {
		e.t.Fatalf("%s: %v", where, err)
	}
	after := e.stored()
	undone, err := e.host.Kernel.Undo(e.ctx, done)
	if err != nil {
		e.t.Fatalf("%s: Undo: %v", where, err)
	}
	if got := e.stored(); !reflect.DeepEqual(got, before) {
		e.t.Errorf("%s: Undo does not bring back what was there\n was %v\n is %v", where, before, got)
	}
	if _, err := e.host.Kernel.Undo(e.ctx, undone); err != nil {
		e.t.Fatalf("%s: Redo: %v", where, err)
	}
	if got := e.stored(); !reflect.DeepEqual(got, after) {
		e.t.Errorf("%s: Redo does not do the same again\n was %v\n is %v", where, after, got)
	}
}

// answered gives the answers to the questions that are open, and fails for one that has none.
func (e *c52Env) answered(id string, answers map[documents.QuestionKind]string) documents.Review {
	e.t.Helper()
	for range 9 {
		r, err := e.host.Documents.Review(e.ctx, id)
		if err != nil {
			e.t.Fatal(err)
		}
		open := slices.IndexFunc(r.Questions, func(q documents.Question) bool { return q.Open })
		if open < 0 {
			return r
		}
		q := r.Questions[open]
		if answers[q.Kind] == "" {
			e.t.Fatalf("%s asks %s about %q: %v", id, q.Kind, q.Example, q.Options)
		}
		e.done(e.host.Documents.Answer(e.ctx, id, q.Kind, answers[q.Kind]))
	}
	e.t.Fatalf("%s goes on asking", id)
	return documents.Review{}
}

func offered(r documents.Review) []int64 {
	var out []int64
	for _, l := range r.Lines.New {
		out = append(out, l.Amount.Amount)
	}
	return out
}

func bankAccount(t *testing.T, kind domain.AccountType, currency string, before int64) *c52Env {
	e := newC52Env(t, c52Day(2026, 12, 20))
	e.addMember("ana", "Ana")
	e.addAccount("a", "Account", kind, currency, max(before, -before), "ana", kind == card)
	return e
}

func (e *c52Env) balance(id string) int64 {
	e.t.Helper()
	b, err := e.host.Accounts.Balance(e.ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return b.Now.Amount
}

// Every file is read, answered and added. The account then holds what a person works out by hand from the file, the
// same file again brings nothing new, and Undo and Redo are exact.
func TestFilesOfBanks(t *testing.T) {
	for _, f := range slices.Concat(bankFiles, moreBankFiles) {
		t.Run(f.bank, func(t *testing.T) {
			t.Parallel()
			by := f.before
			for _, amount := range f.amounts {
				by += amount
			}
			if by != f.left {
				t.Fatalf("the test is wrong: %d and the lines come to %d, not to %d", f.before, by, f.left)
			}
			e := bankAccount(t, f.kind, f.currency, f.before)
			before := e.balance("a")
			e.readFile("one", f.file)
			r := e.answered("one", f.asks)
			if got := offered(r); !slices.Equal(got, f.amounts) {
				t.Fatalf("offers %v, want %v; %+v", got, f.amounts, r.Lines)
			}
			if off := len(r.Lines.Left); off != f.off {
				t.Errorf("%d lines are left out as called off, want %d", off, f.off)
			}
			e.exactly("Add", func() (kernel.Receipt, error) { return e.host.Documents.Add(e.ctx, "one", r.Stamp) })
			if got := e.balance("a") - before; got != f.left-f.before {
				t.Errorf("the account changed by %d, want %d", got, f.left-f.before)
			}
			same, err := e.host.Documents.Read(e.ctx, "same", documents.File{Name: "same", AccountID: "a", Data: []byte(f.file)})
			if err != nil || same.ImportID != "one" || !same.Finished {
				t.Errorf("the same file again: %+v, %v", same, err)
			}
			e.readFile("two", f.file+"\n\n") // Another download of the same lines.
			if again := e.answered("two", f.asks); again.Counts.New != 0 || again.Counts.Here != len(f.amounts) {
				t.Errorf("the same lines again: %+v", again.Counts)
			}
		})
	}
}

// The same files for the other kind of account. What a file says about the direction is the same there. A card
// whose file has more money in than out may ask whether purchases have a minus, unless the file says it.
func TestFilesOfBanksForTheOtherKindOfAccount(t *testing.T) {
	for _, f := range slices.Concat(bankFiles, moreBankFiles) {
		if f.asks != nil {
			continue // Its question is one for cards.
		}
		t.Run(f.bank, func(t *testing.T) {
			t.Parallel()
			kind := card
			if f.kind == card {
				kind = checking
			}
			e := bankAccount(t, kind, f.currency, 0)
			before := e.balance("a")
			e.readFile("one", f.file)
			r := e.answered("one", map[documents.QuestionKind]string{documents.QuestionSign: documents.SignMinus})
			if got := offered(r); !slices.Equal(got, f.amounts) {
				t.Fatalf("offers %v, want %v", got, f.amounts)
			}
			e.exactly("Add", func() (kernel.Receipt, error) { return e.host.Documents.Add(e.ctx, "one", r.Stamp) })
			if got := e.balance("a") - before; got != f.left-f.before {
				t.Errorf("the account changed by %d, want %d", got, f.left-f.before)
			}
		})
	}
}
