// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// statement is one of today for an account, with what the page says about it. The ticked entries have to come to what the
// sketch has.
func (s *story) statement(id string, balance int64) (accounts.Statement, money.Money) {
	s.t.Helper()
	a, there := s.now.accounts[id]
	if !there {
		return accounts.Statement{Balance: new(money.New(balance, "USD"))}, money.Money{}
	}
	stated := accounts.Statement{Balance: new(money.New(balance, a.currency)), Day: s.h.Kernel.Today()}
	now, err := s.h.Accounts.Reconciliation(s.ctx, id, &stated)
	s.ok(err)
	if now.Cleared.Amount != a.matched() || now.Difference.Amount != balance-a.matched() || now.Matches != (balance == a.matched()) {
		s.fail("the ticked entries of %s are %v and the difference is %v, not %d and %d", id, now.Cleared, now.Difference, a.matched(), balance-a.matched())
	}
	if open := len(now.Open); open != len(a.holds)-len(a.ticked)-len(slices.DeleteFunc(slices.Collect(maps.Keys(a.holds)), func(id string) bool { return id != "said" })) {
		s.fail("%d entries of %s are open", open, id)
	}
	return stated, now.Difference
}

func (s *story) keepStatement() act {
	id := s.some()
	stated, _ := s.statement(id, s.rnd.Int64N(900_000))
	return act{what: "begins to match " + id, needs: kernel.EditRecords, refused: !s.there(id) || s.now.accounts[id].away,
		run: func() (kernel.Receipt, error) { return s.h.Accounts.KeepStatement(s.ctx, id, stated) }, does: func(*sketch) {}}
}

// entryOf is an entry of an account that can be ticked, or one that is none of its.
func (s *story) entryOf(id string) string {
	entries := slices.DeleteFunc(slices.Sorted(maps.Keys(s.now.accounts[id].holds)), func(id string) bool { return id == "said" })
	return pickOf(s, append(entries, "no-entry")[:max(1, len(entries))])
}

func (s *story) tick() act {
	id, on := s.some(), s.rnd.IntN(3) > 0
	entry := s.entryOf(id)
	return act{what: fmt.Sprintf("ticks %s of %s: %v", entry, id, on), needs: kernel.EditRecords, refused: entry == "no-entry" || s.now.accounts[id].away,
		run: func() (kernel.Receipt, error) { return s.h.Accounts.SetCleared(s.ctx, id, on, entry) },
		does: func(k *sketch) {
			k.change(id, func(a *drawn) {
				if delete(a.ticked, entry); on {
					a.ticked[entry] = true
				}
			})
		}}
}

func (s *story) adjust() act {
	id, form := s.some(), s.newID("adjust")
	stated, difference := s.statement(id, s.rnd.Int64N(900_000))
	entry := reconcile.AdjustmentID(form)
	return act{what: "books the difference of " + id, needs: kernel.EditRecords, refused: !s.there(id) || s.now.accounts[id].away,
		run: func() (kernel.Receipt, error) {
			return s.h.Accounts.AdjustToStatement(s.ctx, id, accounts.Adjustment{EntryID: form, Statement: stated, Difference: difference, Description: "Difference"})
		},
		does: func(k *sketch) {
			if !difference.IsZero() {
				k.change(id, func(a *drawn) { a.holds[entry], a.ticked[entry] = difference.Amount, true })
			}
		}}
}

// finish matches an account with a statement, which takes the place of what was said about its balance.
func (s *story) finish() act {
	id, forced := s.some(), s.rnd.IntN(2) == 0
	balance := s.now.accounts[id].matched()
	if forced {
		balance += 5
	}
	stated, difference := s.statement(id, balance)
	done := accounts.Finish{Statement: stated}
	if forced {
		done.Accepted = &difference
	}
	return act{what: fmt.Sprintf("finishes %s, forced %v", id, forced), needs: kernel.EditRecords, refused: !s.there(id) || s.now.accounts[id].away,
		run: func() (kernel.Receipt, error) {
			out, err := s.h.Accounts.FinishReconciliation(s.ctx, id, done)
			return out.Receipt, err
		},
		does: func(k *sketch) { k.change(id, func(a *drawn) { delete(a.holds, "said") }) }}
}

func (s *story) reopen() act {
	id := s.some()
	history := []accounts.Reconciled(nil)
	if s.there(id) {
		now, err := s.h.Accounts.Reconciliation(s.ctx, id, nil)
		s.ok(err)
		history = now.History
	}
	if s.there(id) && len(history) == 0 {
		return s.keepStatement()
	}
	return act{what: "opens the match of " + id + " again", needs: kernel.EditRecords, refused: !s.there(id) || s.now.accounts[id].away,
		run: func() (kernel.Receipt, error) {
			return s.h.Accounts.ReopenReconciliation(s.ctx, id, s.h.Kernel.Today())
		},
		does: func(*sketch) {}}
}

// giveUp takes back what was ticked and booked since a match began.
func (s *story) giveUp() act {
	id := s.some()
	var ticked, booked []string
	if s.there(id) {
		now, err := s.h.Accounts.Reconciliation(s.ctx, id, nil)
		s.ok(err)
		for _, row := range now.Ticked {
			ticked = append(ticked, row.ID)
		}
		booked = now.BookedIDs
	}
	return act{what: fmt.Sprint("gives up the match of ", id, " with ", ticked, " and ", booked), needs: kernel.EditRecords, refused: !s.there(id) || s.now.accounts[id].away,
		run: func() (kernel.Receipt, error) { return s.h.Accounts.CancelReconciliation(s.ctx, id, ticked, booked) },
		does: func(k *sketch) {
			k.change(id, func(a *drawn) {
				for _, entry := range slices.Concat(ticked, booked) {
					delete(a.ticked, entry)
				}
				for _, entry := range booked {
					delete(a.holds, entry)
				}
			})
		}}
}

func (s *story) approve() act {
	now, err := s.h.Accounts.Sweeps(s.ctx)
	s.ok(err)
	if len(now.Suggestions) == 0 {
		return s.sweep()
	}
	move := pickOf(s, now.Suggestions)
	if from := s.now.accounts[move.FromAccountID]; move.Amount.Amount < 1 || move.Amount.Amount > from.balance()-1000 || from.currency != move.Amount.Currency {
		s.fail("%+v is more than there is: %d", move, from.balance())
	}
	stale := s.rnd.IntN(5) == 0
	if stale {
		move.Amount.Amount++
	}
	if stale && s.may(kernel.EditRecords) {
		before := s.saved()
		if _, err := s.h.Accounts.ApproveSweep(s.ctx, move, "Spare"); err == nil || differs(before, s.saved()) != "" {
			s.fail("another amount than was suggested was moved: %v", err)
		}
		return s.dismiss()
	}
	return act{what: "moves the rest of " + move.FromAccountID, needs: kernel.EditRecords,
		run: func() (kernel.Receipt, error) {
			out, err := s.h.Accounts.ApproveSweep(s.ctx, move, "Spare")
			return out.Receipt, err
		},
		does: func(k *sketch) {
			k.change(move.FromAccountID, func(a *drawn) { a.holds[transfer.RowID(move.ID, "out")] = -move.Amount.Amount })
			k.change(move.ToAccountID, func(a *drawn) { a.holds[transfer.RowID(move.ID, "in")] = move.Amount.Amount })
		}}
}

func (s *story) dismiss() act {
	now, err := s.h.Accounts.Sweeps(s.ctx)
	s.ok(err)
	if len(now.Suggestions) == 0 {
		return s.sweep()
	}
	move := pickOf(s, now.Suggestions)
	return act{what: "leaves the rest in " + move.FromAccountID, needs: kernel.EditRecords,
		run: func() (kernel.Receipt, error) { return s.h.Accounts.DismissSweep(s.ctx, move) }, does: func(*sketch) {}}
}

// stray books something in another currency, as two devices leave it that used an account in two currencies.
func (s *story) stray() act {
	id := s.some()
	a, entry, amount := s.now.accounts[id], s.newID("stray"), 1+s.rnd.Int64N(9_000)
	if s.there(id) && !a.away && a.currency != "KWD" {
		s.ok(s.app.Store().PutTransaction(domain.Transaction{ID: entry, AccountID: id, Date: s.h.Kernel.Today(), Desc: "Abroad", Amount: money.New(amount, "KWD")}))
		s.ok(s.app.AfterReversal())
		s.now.change(id, func(a *drawn) { a.strays[entry] = amount })
		s.steps = append(s.steps, "another device leaves "+entry+" on "+id)
		s.past, s.all = nil, nil // what came from elsewhere is in no history
		s.compare()
	}
	return s.separate()
}

// separate gives what is in another currency an account of its own.
func (s *story) separate() act {
	id := s.some()
	for _, other := range slices.Sorted(maps.Keys(s.now.accounts)) {
		if len(s.now.accounts[other].strays) > 0 {
			id = other
		}
	}
	return act{what: "separates " + id, needs: kernel.EditRecords, refused: !s.there(id),
		run: func() (kernel.Receipt, error) { return s.h.Accounts.SeparateCurrencies(s.ctx, id) },
		does: func(k *sketch) {
			a, into := k.accounts[id], id+"-in-kwd"
			if len(a.strays) == 0 {
				return
			}
			if _, there := k.accounts[into]; !there {
				k.accounts[into] = drawn{name: a.name + " (KWD)", currency: "KWD", owner: a.owner, bank: a.bank, bankName: a.bankName, away: a.away,
					holds: map[string]int64{}, ticked: map[string]bool{}, strays: map[string]int64{}}
			}
			k.change(into, func(b *drawn) { maps.Copy(b.holds, a.strays) })
			k.change(id, func(a *drawn) { a.strays = map[string]int64{} })
		}}
}
