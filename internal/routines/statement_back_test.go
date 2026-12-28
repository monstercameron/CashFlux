// SPDX-License-Identifier: MIT

package routines_test

import (
	"cmp"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// stmtBook takes the steps of matching an account with a statement.
type stmtBook struct {
	t       *testing.T
	env     *cmdEnv
	account string
}

func (b stmtBook) balance() accounts.Statement {
	b.t.Helper()
	now, err := b.env.host.Accounts.Reconciliation(b.t.Context(), b.account, nil)
	ok(b.t, err)
	return accounts.Statement{Balance: &now.Cleared, Day: cmdTestToday}
}

func (b stmtBook) keep(more int64) {
	b.t.Helper()
	statement := b.balance()
	other := money.New(statement.Balance.Amount+more, statement.Balance.Currency)
	statement.Balance = &other
	_, err := b.env.host.Accounts.KeepStatement(b.t.Context(), b.account, statement)
	ok(b.t, err)
}

func (b stmtBook) finish() kernel.Receipt {
	b.t.Helper()
	done, err := b.env.host.Accounts.FinishReconciliation(b.t.Context(), b.account, accounts.Finish{Statement: b.balance()})
	ok(b.t, err)
	return done.Receipt
}

func (b stmtBook) reopen() kernel.Receipt {
	b.t.Helper()
	receipt, err := b.env.host.Accounts.ReopenReconciliation(b.t.Context(), b.account, cmdTestToday)
	ok(b.t, err)
	return receipt
}

// tick marks an entry as being on the statement, and removeTicked removes it.
func (b stmtBook) tick() {
	b.t.Helper()
	_, err := b.env.host.Accounts.SetCleared(b.t.Context(), b.account, true, "t-coffee")
	ok(b.t, err)
}

func (b stmtBook) removeTicked() kernel.Receipt {
	b.t.Helper()
	stamp := stampOf(b.t, b.env.host.Kernel, kernel.Transactions, "t-coffee")
	receipt, err := b.env.host.Transactions.Remove(b.t.Context(), []transactions.Ref{{ID: "t-coffee", Stamp: stamp}})
	ok(b.t, err)
	return receipt
}

func (b stmtBook) toEuros() kernel.Receipt {
	b.t.Helper()
	form, err := b.env.host.Accounts.Form(b.t.Context(), b.account)
	ok(b.t, err)
	edit := accounts.Edit{Draft: form.Draft, Stamp: form.Stamp}
	edit.Currency, edit.Opening = "EUR", money.New(120_00, "EUR")
	receipt, err := b.env.host.Accounts.Edit(b.t.Context(), edit)
	ok(b.t, err)
	if now, err := b.env.host.Accounts.Reconciliation(b.t.Context(), b.account, nil); err != nil || now.Resumed {
		b.t.Fatalf("a statement in dollars is still open for an account in euros: %+v %v", now, err)
	}
	return receipt
}

// A half done form is not in the history. An Undo from Activity still has to show the one of that time:
// Accounts and Home say what is unfinished.
func TestAnUndoFromActivityBringsTheStatementFormBack(t *testing.T) {
	template, questions := buildBaselineTemplate(t), everyQuestion()
	for name, c := range map[string]struct {
		before  func(stmtBook)
		do      func(stmtBook) kernel.Receipt // returns the first change, with which the later ones go
		account string                        // the checking account when it is empty
		more    bool                          // there are later ones, which putting it back leaves out
	}{
		"finish a kept form":           {before: func(b stmtBook) { b.keep(0) }, do: stmtBook.finish},
		"finish another balance":       {before: func(b stmtBook) { b.keep(5_00) }, do: stmtBook.finish},
		"finish without a form":        {before: func(stmtBook) {}, do: stmtBook.finish},
		"reopen":                       {before: func(b stmtBook) { b.finish() }, do: stmtBook.reopen},
		"reopen over a newer form":     {before: func(b stmtBook) { b.finish(); b.keep(7_00) }, do: stmtBook.reopen},
		"finish and reopen":            {before: func(b stmtBook) { b.keep(5_00) }, do: func(b stmtBook) kernel.Receipt { r := b.finish(); b.reopen(); return r }, more: true},
		"finish and reopen, no form":   {before: func(stmtBook) {}, do: func(b stmtBook) kernel.Receipt { r := b.finish(); b.reopen(); return r }, more: true},
		"reopen, change it and finish": {before: func(b stmtBook) { b.finish(); b.keep(7_00) }, do: func(b stmtBook) kernel.Receipt { r := b.reopen(); b.keep(9_00); b.finish(); return r }, more: true},
		"a deleted entry reopens it":   {before: func(b stmtBook) { b.tick(); b.finish() }, do: stmtBook.removeTicked},
		"another currency":             {before: func(b stmtBook) { b.keep(5_00) }, do: stmtBook.toEuros, account: "a-empty"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newCmdEnv(t, template)
			b := stmtBook{t, env, cmp.Or(c.account, "a-chk")}
			c.before(b)
			env.computer.now = env.computer.now.Add(10 * time.Second)
			was := answers(t, env, questions)
			receipt := c.do(b)
			left := answers(t, env, questions)
			// The same entry is undone first and put back after that.
			turn := func() {
				plan, err := env.host.Activity.Plan(t.Context(), receipt.EntryID)
				ok(t, err)
				_, err = env.host.Activity.Undo(t.Context(), receipt.EntryID, plan.Stamp)
				ok(t, err)
			}
			turn()
			same(t, "after the Undo", answers(t, env, questions), was)
			if !c.more {
				turn()
				same(t, "after putting it back", answers(t, env, questions), left)
			}
		})
	}
}

// same compares what the pages say, except for Activity itself.
func same(t *testing.T, when string, got, want map[string]string) {
	t.Helper()
	for page, text := range want {
		if got[page] != text {
			t.Errorf("%s: %s%s", when, page, apartAt(got[page], text))
		}
	}
}
