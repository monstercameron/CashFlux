// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package wholeapp

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// sums are the figures of one person, or of everybody, added up from the test's own books by the rules in
// docs/port/DECISIONS.md. All are in dollars, in cents, and never below zero but for net and left.
type sums struct {
	cash, overdrawn                       int64
	late, bills, aside, goals, left, free int64
	lateBills, openBills                  int
	own, owe, net                         int64
	in, out                               int64
	without                               map[string]int64 // what no budget counts, by category
}

// balance is what is in an account at the end of today, in its own currency; a debt is below zero.
func (h *household) balance(a domain.Account) int64 {
	total := a.OpeningBalance.Amount
	for _, p := range h.payments {
		if p.AccountID == a.ID {
			total += p.Amount.Amount
		}
	}
	return total
}

func (h *household) find(id string) (domain.Account, bool) {
	at := slices.IndexFunc(h.accounts, func(a domain.Account) bool { return a.ID == id })
	if at < 0 {
		return domain.Account{}, false
	}
	return h.accounts[at], true
}

// billSeen reports whether a bill is in the view of a person: whose account it is paid from, or everybody's.
func (h *household) billSeen(person string, bill domain.Recurring) bool {
	a, known := h.find(bill.AccountID)
	return !known || sees(person, a)
}

// counts reports whether a budget counts a bill: any for a shared budget, and only from their own account for one of a
// person.
func (h *household) counts(b domain.Budget, bill domain.Recurring) bool {
	if b.CategoryID != bill.CategoryID {
		return false
	}
	a, known := h.find(bill.AccountID)
	return b.Scope == domain.ScopeShared || known && alone(a) == b.OwnerID
}

func (h *household) sumsOf(person string) sums {
	out := sums{without: map[string]int64{}}
	for _, a := range h.accounts {
		if !sees(person, a) {
			continue
		}
		held := h.balance(a)
		is := held * worth[a.Currency]
		out.net += is
		if is > 0 {
			out.own += is
		} else {
			out.owe -= is
		}
		if a.Type != domain.TypeChecking && a.Type != domain.TypeSavings {
			continue
		}
		if held <= 0 {
			out.overdrawn -= is
			continue
		}
		out.cash += is
		set := int64(0)
		for _, g := range h.goals {
			for _, part := range g.Allocations {
				if part.AccountID == a.ID {
					set += part.Amount.Amount
				}
			}
		}
		out.aside += min(set, held) * worth[a.Currency]
	}
	due := func(day time.Time, minor int64) {
		if day.Before(h.today) {
			out.late, out.lateBills = out.late+minor, out.lateBills+1
		} else {
			out.bills, out.openBills = out.bills+minor, out.openBills+1
		}
	}
	for _, bill := range h.bills {
		// What a card is charged is paid with the card.
		if a, _ := h.find(bill.AccountID); h.billSeen(person, bill) && a.Type != domain.TypeCreditCard {
			due(bill.NextDue, -bill.Amount.Amount*worth[bill.Amount.Currency])
		}
	}
	for _, d := range h.debts {
		if sees(person, d.debt) {
			due(d.due, d.minor)
		}
	}
	for _, g := range h.goals {
		if holds(person, g.OwnerID) {
			out.goals += g.MonthlyContribution.Amount
		}
	}
	out.left = out.cash - out.overdrawn - out.late - out.bills - out.aside - out.goals
	out.free = max(out.left+out.goals, 0)
	for _, l := range h.lines {
		if l.day.Before(day(time.March, 1)) || !l.of(person) {
			continue
		}
		if l.category == "pay" {
			out.in += l.minor
			continue
		}
		out.out -= l.minor
		if !slices.ContainsFunc(h.budgets, func(b domain.Budget) bool {
			return b.CategoryID == l.category && (b.Scope == domain.ScopeShared || slices.Contains(l.who, b.OwnerID))
		}) {
			out.without[l.category] -= l.minor
		}
	}
	return out
}

// spent is what a budget has counted this month.
func (h *household) spent(b domain.Budget) (total int64) {
	for _, l := range h.lines {
		if l.category == b.CategoryID && !l.day.Before(day(time.March, 1)) && (b.Scope == domain.ScopeShared || slices.Contains(l.who, b.OwnerID)) {
			total -= l.minor
		}
	}
	return total
}

// dollars writes an amount as a page does, and without the cents when there are none, as screen.says does.
func dollars(minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "−", -minor
	}
	whole := fmt.Sprint(minor / 100)
	for at := len(whole) - 3; at > 0; at -= 3 {
		whole = whole[:at] + "," + whole[at:]
	}
	if minor%100 == 0 {
		return sign + "$" + whole
	}
	return fmt.Sprintf("%s$%s.%02d", sign, whole, minor%100)
}

// between is what a text has between two others, or nothing.
func between(text, from, to string) string {
	_, rest, ok := strings.Cut(text, from)
	if !ok {
		return ""
	}
	part, _, _ := strings.Cut(rest, to)
	return part
}
