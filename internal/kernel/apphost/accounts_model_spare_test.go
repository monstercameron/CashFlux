// SPDX-License-Identifier: MIT

package apphost_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestSpareMoneyLeavesWhatIsStillToCome makes households with bills, income and payments for later days in several
// currencies, and works out what a rule may move a second way. Then it moves that, and looks whether the account still
// holds the amount to keep and the money of its goals on each of the next ninety days.
func TestSpareMoneyLeavesWhatIsStillToCome(t *testing.T) {
	seen := map[string]int{}
	for seed := range uint64(45) {
		h := newAMHome(t, seed+9500, map[string]int{})
		coming := map[string][]amComes{}
		for range 10 {
			h.comes(coming)
		}
		h.aside()
		for _, code := range []string{"USD", "EUR", "JPY", "KWD"} {
			for try := 0; seed%2 == 0 && h.worth[code] != nil && try < 9; try++ {
				h.rates(code)
			}
		}
		for _, a := range h.books().accounts {
			if a.Type == domain.TypeChecking || a.Type == domain.TypeSavings {
				h.sparing(a, coming[a.ID], seen)
			}
		}
	}
	t.Log(seen)
	for _, what := range []string{"moved", "nothing", "no rate", "less than the month alone allows"} {
		if seen[what] < 5 {
			t.Errorf("only %d times: %s", seen[what], what)
		}
	}
}

// amStays is what has to stay in an account for what comes, and whether everything that goes out has a rate.
func (h *amHome) amStays(b *amBooks, a domain.Account, comes []amComes) (month, stays int64, known bool) {
	held, low := b.now(a), b.now(a)
	known = true
	for i := range 91 {
		day := b.today.AddDate(0, 0, i)
		for _, c := range comes {
			if !c.day.Equal(day) {
				continue
			}
			value, ok := b.in(c.minor, c.code, a.Currency)
			known = known && (ok || c.minor > 0)
			held += value
			if day.Month() == b.today.Month() && day.Year() == b.today.Year() {
				month += max(0, -value)
			}
		}
		if i == 0 || held < low {
			low = held
		}
	}
	return month, max(month, b.now(a)-low), known
}

// sparing makes one rule for an account, does what it suggests and takes it back.
func (h *amHome) sparing(a domain.Account, comes []amComes, seen map[string]int) {
	h.Helper()
	b := h.books()
	at := slices.IndexFunc(b.accounts, func(to domain.Account) bool {
		return to.ID != a.ID && to.Currency == a.Currency && (to.Type == domain.TypeChecking || to.Type == domain.TypeSavings)
	})
	if at < 0 {
		return
	}
	keep, id := amOne(h, 0, h.rnd.Int64N(30_000)), h.id("w")
	made, err := h.host.Accounts.AddSweepRule(h.ctx, accounts.SweepDraft{ID: id, FromAccountID: a.ID, ToAccountID: b.accounts[at].ID, Keep: money.New(keep, a.Currency)})
	h.must(err)
	defer func() {
		_, err := h.host.Kernel.Undo(h.ctx, made)
		h.must(err)
	}()
	list, err := h.host.Accounts.Sweeps(h.ctx)
	h.must(err)
	aside, known := b.set(a)
	month, stays, rated := h.amStays(b, a, comes)
	want := max(0, b.now(a)-keep-aside-stays)
	if !known || !rated {
		seen["no rate"]++
		h.is(a.Name+", a reason and no suggestion", len(list.Suggestions) == 0 && list.Rules[0].Problem != nil, true)
		return
	}
	if want < b.now(a)-keep-aside-month {
		seen["less than the month alone allows"]++
	}
	if want == 0 {
		seen["nothing"]++
		h.is(a.Name+", nothing to spare", len(list.Suggestions), 0)
		return
	}
	h.is(a.Name+", suggestions", len(list.Suggestions), 1)
	s := list.Suggestions[0]
	h.is(a.Name+", spare", fmt.Sprint(s.Balance.Amount, s.Reserved.Amount, s.Coming.Amount, s.Amount.Amount), fmt.Sprint(b.now(a), aside, stays, want))
	h.notMoreThanFree(a, keep+want)
	seen["moved"]++
	moved, err := h.host.Accounts.ApproveSweep(h.ctx, s, "Swept")
	h.must(err)
	after, err := h.host.Accounts.Details(h.ctx, a.ID, 30)
	h.must(err)
	for _, day := range after.Ahead {
		h.is(a.Name+", enough on "+day.Day.Format("Jan 2"), day.Amount.Amount >= keep+aside, true)
	}
	h.is(a.Name+" runs short", slices.ContainsFunc(after.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.WillRunShort || c.Kind == accounts.Overbooked }), false)
	_, err = h.host.Kernel.Undo(h.ctx, moved.Receipt)
	h.must(err)
}

// notMoreThanFree holds an amount against what Goals calls free in the account.
func (h *amHome) notMoreThanFree(a domain.Account, amount int64) {
	h.Helper()
	page, err := h.host.Goals.Page(h.ctx, goals.View{})
	h.must(err)
	for _, place := range page.Places {
		if place.AccountID == a.ID && place.Free != nil {
			h.is(a.Name+", not more than is free on Goals", amount <= place.Free.Amount, true)
		}
	}
}
