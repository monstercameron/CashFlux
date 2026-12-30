// SPDX-License-Identifier: MIT

package apphost_test

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// amBooks is a second way to work out every figure about accounts, for the test to hold the pages against. It adds up
// the records themselves in whole numbers and calls none of the functions that the pages use.
type amBooks struct {
	base     string
	today    time.Time
	people   []string
	accounts []domain.Account
	entries  map[string][]domain.Transaction
	goals    []domain.Goal
	// worth is what one whole unit of a currency is worth in the main one. A currency without a rate is not in it.
	worth map[string]*big.Rat
}

var amUnits = map[string]int64{"USD": 100, "EUR": 100, "GBP": 100, "JPY": 1, "KWD": 1000}

// amOwing are the kinds of accounts that owe.
var amOwing = map[domain.AccountType]string{domain.TypeCreditCard: "cards", domain.TypeLineOfCredit: "cards", domain.TypeLoan: "loans", domain.TypeMortgage: "loans"}

func (b *amBooks) kind(a domain.Account) string {
	switch a.Type {
	case domain.TypeChecking, domain.TypeSavings, domain.TypeCash:
		if a.LockUntil.After(b.today) {
			return "locked"
		}
		return "cash"
	case domain.TypeInvestment, domain.TypeRetirement:
		return "invested"
	case domain.TypeProperty, domain.TypeVehicle:
		return "property"
	}
	if kind, ok := amOwing[a.Type]; ok {
		return kind
	}
	return "other"
}

// held is what an account holds at the end of a day. What is owed is below zero.
func (b *amBooks) held(a domain.Account, day time.Time) int64 {
	sum := a.OpeningBalance.Amount
	for _, t := range b.entries[a.ID] {
		if !t.Date.After(day) {
			sum += t.Amount.Amount
		}
	}
	return sum
}

func (b *amBooks) now(a domain.Account) int64 { return b.held(a, b.today) }

// exact is an amount in whole units of the main currency, to the last digit. It is nil without a rate.
func (b *amBooks) exact(minor int64, code string) *big.Rat {
	if b.worth[code] == nil {
		return nil
	}
	return new(big.Rat).Mul(big.NewRat(minor, amUnits[code]), b.worth[code])
}

// amRound rounds half away from zero.
func amRound(r *big.Rat) int64 {
	n, d := new(big.Int).Abs(r.Num()), r.Denom()
	n.Mul(n, big.NewInt(2)).Add(n, d)
	q := n.Quo(n, new(big.Int).Mul(d, big.NewInt(2))).Int64()
	if r.Sign() < 0 {
		return -q
	}
	return q
}

// in converts an amount to another currency.
func (b *amBooks) in(minor int64, from, to string) (int64, bool) {
	if from == to {
		return minor, true
	}
	r := b.exact(minor, from)
	if r == nil || b.worth[to] == nil {
		return 0, false
	}
	r.Quo(r, b.worth[to])
	return amRound(r.Mul(r, big.NewRat(amUnits[to], 1))), true
}

// amSum is a total in the main currency with the currencies that it lacks.
type amSum struct {
	minor   int64
	missing map[string]bool
}

func (b *amBooks) add(s *amSum, minor int64, code string) {
	converted, ok := b.in(minor, code, b.base)
	if !ok && minor != 0 {
		if s.missing == nil {
			s.missing = map[string]bool{}
		}
		s.missing[code] = true
	}
	s.minor += converted
}

func (s amSum) String() string {
	var codes []string
	for code := range s.missing {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	return fmt.Sprint(s.minor, " without ", codes)
}

func amTotal(t kernel.Total) string {
	return fmt.Sprint(t.Amount.Amount, " without ", append([]string(nil), t.Missing...))
}

// amSees reports whether an account is on the page of a member: their own, those they own a part of, those of everybody
// and those of nobody.
func amSees(a domain.Account, viewer string) bool {
	_, part := a.OwnershipShares[viewer]
	return viewer == "" || a.OwnerID == viewer || a.OwnerID == domain.GroupOwnerID || a.Scope == domain.ScopeShared || part || a.OwnerID == "" && len(a.OwnershipShares) == 0
}

// inUse are the accounts of a page in the order that every page has: what is worth most in the main currency first, those
// without a rate last, and the first by name of two that are equal.
func (b *amBooks) inUse(viewer string) []domain.Account {
	var out []domain.Account
	for _, a := range b.accounts {
		if !a.Archived && amSees(a, viewer) {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(x, y domain.Account) int {
		p, rated := b.in(b.now(x), x.Currency, b.base)
		q, other := b.in(b.now(y), y.Currency, b.base)
		rated, other = rated || b.now(x) == 0, other || b.now(y) == 0
		if rated != other {
			if rated {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(q, p), cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	return out
}

// amShare is what one account adds to a side, always above zero, and its whole percent of that side.
type amShare struct {
	id      string
	minor   int64
	code    string
	percent int64
}

// sides takes what is owned and what is owed apart. The balance decides the side.
func (b *amBooks) sides(viewer string) (own, owe []amShare) {
	for _, a := range b.inUse(viewer) {
		held := b.now(a)
		if held == 0 || a.ExcludeFromNetWorth {
			continue
		}
		s := amShare{id: a.ID, minor: max(held, -held), code: a.Currency}
		if converted, ok := b.in(s.minor, s.code, b.base); ok {
			s.minor, s.code = converted, b.base
		} else {
			s.code = "no rate for " + s.code
		}
		if held > 0 {
			own = append(own, s)
		} else {
			owe = append([]amShare{s}, owe...)
		}
	}
	for _, side := range [][]amShare{own, owe} {
		b.percents(side)
	}
	return own, owe
}

// percents orders a side by what counts and gives out exactly 100 percent: everybody the whole percents they have, and
// those that are left over to the ones that lose most by the rounding.
func (b *amBooks) percents(side []amShare) {
	name := map[string]string{}
	for _, a := range b.accounts {
		name[a.ID] = strings.ToLower(a.Name)
	}
	total := int64(0)
	rated := func(s amShare) bool { return s.code == b.base }
	slices.SortFunc(side, func(x, y amShare) int {
		if rated(x) != rated(y) {
			if rated(x) {
				return -1
			}
			return 1
		}
		larger := cmp.Compare(y.minor, x.minor)
		if !rated(x) {
			larger = 0
		}
		return cmp.Or(larger, cmp.Compare(name[x.id], name[y.id]), cmp.Compare(x.id, y.id))
	})
	var weights []int64
	for _, s := range side {
		if rated(s) {
			total += s.minor
			weights = append(weights, s.minor)
		}
	}
	if total > 0 {
		for i, percent := range amDivide(100, weights) {
			side[i].percent = percent
		}
	}
}

// amDivide shares out an amount by weights to the last unit, by the largest remainders and the first of two equal ones.
func amDivide(amount int64, weights []int64) []int64 {
	total, given := new(big.Int), int64(0)
	for _, w := range weights {
		total.Add(total, big.NewInt(w))
	}
	size, out, rest, order := max(amount, -amount), make([]int64, len(weights)), make([]*big.Int, len(weights)), make([]int, len(weights))
	for i, w := range weights {
		q, r := new(big.Int).QuoRem(new(big.Int).Mul(big.NewInt(size), big.NewInt(w)), total, new(big.Int))
		out[i], rest[i], order[i] = q.Int64(), r, i
		given += out[i]
	}
	slices.SortStableFunc(order, func(x, y int) int { return rest[y].Cmp(rest[x]) })
	for _, i := range order[:size-given] {
		out[i]++
	}
	if amount < 0 {
		for i := range out {
			out[i] = -out[i]
		}
	}
	return out
}

// amAmounts are the totals of a page.
type amAmounts struct{ own, owe, net, cash, cards, overdrawn amSum }

func (b *amBooks) amounts(viewer string) amAmounts {
	var out amAmounts
	for _, a := range b.inUse(viewer) {
		held, kind := b.now(a), b.kind(a)
		if a.ExcludeFromNetWorth {
			continue
		}
		b.add(&out.net, held, a.Currency)
		switch {
		case held > 0:
			b.add(&out.own, held, a.Currency)
			if kind == "cash" {
				b.add(&out.cash, held, a.Currency)
			}
		case held < 0:
			b.add(&out.owe, -held, a.Currency)
			if kind == "cards" {
				b.add(&out.cards, -held, a.Currency)
			}
			if kind == "cash" {
				b.add(&out.overdrawn, -held, a.Currency)
			}
		}
	}
	return out
}

// set is what goals have set aside in an account, in its currency, with the currencies that cannot be converted.
func (b *amBooks) set(a domain.Account) (int64, bool) {
	sum, known := int64(0), true
	for _, g := range b.goals {
		for _, part := range g.Allocations {
			if part.AccountID == a.ID && part.Amount.Amount != 0 {
				converted, ok := b.in(part.Amount.Amount, cmp.Or(part.Amount.Currency, a.Currency), a.Currency)
				sum, known = sum+converted, known && ok
			}
		}
	}
	return sum, known
}

func (b *amBooks) byID(id string) domain.Account {
	return b.accounts[slices.IndexFunc(b.accounts, func(a domain.Account) bool { return a.ID == id })]
}

// amIn writes an amount as the pages do, for the comparison.
func amIn(minor int64, code string) string { return money.New(minor, code).String() }
