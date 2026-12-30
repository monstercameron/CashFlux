// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package wholeapp

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// line is a payment, or a part of one, as the test itself knows it. minor is in dollars and below zero for what was
// spent. who is empty for what is nobody's in particular.
type line struct {
	category string
	day      time.Time
	minor    int64
	who      []string
}

// debtPayment is what a debt asks for each month.
type debtPayment struct {
	debt  domain.Account
	due   time.Time
	minor int64
}

// household is one of two to four people with everything that belongs to one of them, to some or to all.
type household struct {
	rng      *rand.Rand
	today    time.Time
	people   []string
	accounts []domain.Account
	payments []domain.Transaction
	lines    []line
	bills    []domain.Recurring
	debts    []debtPayment
	budgets  []domain.Budget
	goals    []domain.Goal
	tasks    []domain.Task
	seen     map[string]int
}

// A euro is two dollars, so that every sum is exact.
var worth = map[string]int64{"USD": 1, "EUR": 2}

var (
	names      = map[string]string{"ana": "Ana", "ben": "Ben", "cleo": "Cleo", "dan": "Dan"}
	categories = []domain.Category{
		{ID: "food", Name: "Food", Kind: domain.KindExpense}, {ID: "fun", Name: "Fun", Kind: domain.KindExpense}, {ID: "travel", Name: "Travel", Kind: domain.KindExpense},
		{ID: "medical", Name: "Medical", Kind: domain.KindExpense}, {ID: "pay", Name: "Salary", Kind: domain.KindIncome},
	}
)

func day(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func pick[T any](h *household, of ...T) T { return of[h.rng.IntN(len(of))] }

func (h *household) chance(one int) bool { return h.rng.IntN(one) == 0 }

func newHousehold(seed uint64, seen map[string]int) *household {
	h := &household{rng: rand.New(rand.NewPCG(seed, 20261227)), seen: seen}
	h.today = day(time.March, 8+h.rng.IntN(18))
	h.people = []string{"ana", "ben", "cleo", "dan"}[:2+h.rng.IntN(3)]
	joint := h.account("joint", domain.TypeChecking, domain.GroupOwnerID)
	joint.Currency, joint.OpeningBalance.Currency = "USD", "USD" // debts are paid from it
	h.accounts = append(h.accounts, joint)
	for _, person := range h.people {
		if !h.chance(5) {
			h.accounts = append(h.accounts, h.account("cash-"+person, domain.TypeChecking, person))
		} else {
			h.seen["nothing of their own"]++
		}
	}
	for i := range 2 + h.rng.IntN(4) {
		h.accounts = append(h.accounts, h.account(fmt.Sprint("more-", i), pick(h, domain.TypeSavings, domain.TypeCreditCard, domain.TypeLoan, domain.TypeInvestment, domain.TypeCreditCard), ""))
	}
	for i := range 40 {
		h.pay(i)
	}
	h.payDebts()
	for i := range 3 + h.rng.IntN(5) {
		h.bill(i)
	}
	h.plan()
	return h
}

// account makes an account. Without an owner it is anybody's: of one person, of all, in parts, or shared by the
// person who added it.
func (h *household) account(id string, kind domain.AccountType, owner string) domain.Account {
	a := domain.Account{ID: id, Name: "Account " + id, Type: kind, Class: domain.ClassAsset, Scope: domain.ScopeIndividual, OwnerID: owner, Currency: pick(h, "USD", "USD", "USD", "EUR"), BalanceAsOf: h.today}
	if owner == "" {
		a.OwnerID = pick(h, h.people...)
		switch h.rng.IntN(5) {
		case 0:
			a.OwnerID = domain.GroupOwnerID
		case 1:
			a.Scope = domain.ScopeShared
			h.seen["shared by a member"]++
		case 2:
			a.OwnershipShares = map[string]int{h.people[0]: 55, h.people[1]: 45}
			h.seen["in parts"]++
		}
	}
	if a.OwnerID == domain.GroupOwnerID {
		a.Scope = domain.ScopeShared
	}
	opening := int64(200000 + h.rng.IntN(900000))
	switch {
	case kind == domain.TypeCreditCard || kind == domain.TypeLoan:
		a.Class, a.LiabilitySign, opening = domain.ClassLiability, domain.LiabilityNegativeOwed, -opening
	case kind != domain.TypeInvestment && h.chance(7):
		opening = -int64(h.rng.IntN(100000))
		h.seen["overdrawn"]++
	}
	a.OpeningBalance = money.New(opening, a.Currency)
	return a
}

// from are the accounts that people pay from.
func (h *household) from() []domain.Account {
	return slices.DeleteFunc(slices.Clone(h.accounts), func(a domain.Account) bool {
		return a.Type == domain.TypeLoan || a.Type == domain.TypeInvestment
	})
}

// alone is the one person an account belongs to, or empty.
func alone(a domain.Account) string {
	if a.OwnerID == domain.GroupOwnerID || a.Scope == domain.ScopeShared || len(a.OwnershipShares) > 0 {
		return ""
	}
	return a.OwnerID
}

// sees reports whether an account is in the view of a person: it is theirs, a part of it is, or it is shared.
func sees(person string, a domain.Account) bool {
	switch {
	case person == "" || a.OwnerID == domain.GroupOwnerID || a.Scope == domain.ScopeShared:
		return true
	case len(a.OwnershipShares) > 0:
		return a.OwnershipShares[person] > 0
	}
	return a.OwnerID == person
}

// holds reports whether something with an owner is in the view of a person.
func holds(person, owner string) bool {
	return person == "" || owner == person || owner == domain.GroupOwnerID || owner == ""
}

// of reports whether a line is a person's. Everybody has all lines.
func (l line) of(person string) bool { return person == "" || slices.Contains(l.who, person) }

// pay buys something or gets a pay, for nobody, one person or two, in one part or in two that can each name somebody.
func (h *household) pay(i int) {
	a := pick(h, h.from()...)
	p := domain.Transaction{ID: fmt.Sprintf("p%02d", i), AccountID: a.ID, Payee: fmt.Sprint("Shop ", i), Reviewed: true, Cleared: true, Source: domain.TxnSourceManual}
	p.Date = day(time.January, 1).AddDate(0, 0, h.rng.IntN(int(h.today.Sub(day(time.January, 1)).Hours()/24)+1))
	if i == 0 {
		p.Date = day(time.January, 1) // the records have all of January
	}
	if h.chance(2) {
		p.Date = day(time.March, 1).AddDate(0, 0, h.rng.IntN(h.today.Day()))
	}
	p.CategoryID = pick(h, "food", "fun", "travel", "medical")
	sign := int64(-1)
	if a.Class == domain.ClassAsset && h.chance(4) {
		p.CategoryID, sign = "pay", 1
	}
	who := []string{alone(a)}
	switch h.rng.IntN(4) {
	case 0:
		who = []string{pick(h, h.people...)}
		p.MemberIDs = who
	case 1:
		who = slices.Clone(h.people[:2])
		p.MemberIDs = who
		h.seen["of two people"]++
	}
	who = slices.DeleteFunc(who, func(id string) bool { return id == "" })
	parts := 1
	if sign < 0 && h.chance(4) {
		parts = 2
	}
	var total int64
	for n := range parts {
		minor := sign * int64(100+h.rng.IntN(9000))
		own, category := who, p.CategoryID
		if parts > 1 {
			category = []string{"food", "fun", "medical"}[h.rng.IntN(2)+n]
			part := domain.CategorySplit{CategoryID: category, Amount: money.New(minor, a.Currency)}
			if h.chance(2) {
				part.MemberID = pick(h, h.people...)
				own = []string{part.MemberID}
				h.seen["a part with a member"]++
			}
			p.Splits = append(p.Splits, part)
		}
		total += minor
		h.lines = append(h.lines, line{category, p.Date, minor * worth[a.Currency], own})
	}
	if parts > 1 {
		p.CategoryID = ""
	}
	p.Amount = money.New(total, a.Currency)
	h.payments = append(h.payments, p)
}

// payDebts gives each debt a payment a month, which was made in January and February and is still to come in March.
func (h *household) payDebts() {
	for i := range h.accounts {
		a := &h.accounts[i]
		if a.Class != domain.ClassLiability {
			continue
		}
		a.DueDayOfMonth, a.MinPayment = h.today.Day()+1+h.rng.IntN(28-h.today.Day()), money.New(int64(2000+h.rng.IntN(9000)), a.Currency)
		h.debts = append(h.debts, debtPayment{*a, day(time.March, a.DueDayOfMonth), a.MinPayment.Amount * worth[a.Currency]})
		for month := time.January; month < time.March; month++ {
			id, out := fmt.Sprintf("debt-%s-%d", a.ID, month), a.MinPayment.Amount*worth[a.Currency]
			side := func(id, account, other string, amount money.Money) domain.Transaction {
				return domain.Transaction{ID: id, AccountID: account, TransferAccountID: other, TransferGroupID: id[:len(id)-2], Desc: "Transfer", Date: day(month, a.DueDayOfMonth), Amount: amount, Reviewed: true, Cleared: true}
			}
			h.payments = append(h.payments, side(id+"-o", "joint", a.ID, money.New(-out, "USD")), side(id+"-i", a.ID, "joint", a.MinPayment))
		}
	}
}

// bill is a payment of every month that nobody has made yet in March. It is larger than any other payment.
func (h *household) bill(i int) {
	r := domain.Recurring{ID: fmt.Sprint("bill-", i), Label: fmt.Sprint("Bill number ", i), Cadence: domain.CadenceMonthly, CategoryID: pick(h, "food", "fun", "travel", "medical"), CreatedAt: day(time.March, 1)}
	currency := "USD"
	if h.chance(6) {
		h.seen["a bill from nowhere"]++
	} else {
		a := pick(h, h.from()...)
		r.AccountID, currency = a.ID, a.Currency
	}
	r.NextDue = h.today.AddDate(0, 0, h.rng.IntN(32-h.today.Day()))
	if h.chance(4) {
		r.NextDue = h.today.AddDate(0, 0, -1-h.rng.IntN(min(6, h.today.Day()-1)))
		h.seen["late"]++
	}
	r.Amount = money.New(-int64(20000+1013*i+h.rng.IntN(900)), currency)
	h.bills = append(h.bills, r)
}

// plan makes budgets, goals and to-dos of everybody and of each.
func (h *household) plan() {
	budget := func(id, category, owner string) {
		b := domain.Budget{ID: id, Name: "Budget " + id, CategoryID: category, OwnerID: owner, Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: money.New(int64(50000+h.rng.IntN(400000)), "USD"), EffectiveFrom: day(time.January, 1)}
		if owner == domain.GroupOwnerID {
			b.Scope = domain.ScopeShared
		}
		h.budgets = append(h.budgets, b)
	}
	budget("food-all", "food", domain.GroupOwnerID)
	if h.chance(2) {
		budget("travel-all", "travel", domain.GroupOwnerID)
	}
	for _, person := range h.people {
		if !h.chance(3) {
			budget("fun-"+person, "fun", person)
		}
		if h.chance(4) {
			budget("food-"+person, "food", person)
			h.seen["two budgets for a bill"]++
		}
	}
	cash := slices.DeleteFunc(h.from(), func(a domain.Account) bool { return a.Class == domain.ClassLiability })
	for i := range 2 + h.rng.IntN(4) {
		owner := domain.GroupOwnerID
		if !h.chance(3) {
			owner = pick(h, h.people...)
		}
		g := domain.Goal{ID: fmt.Sprint("goal-", i), Name: fmt.Sprint("Goal number ", i), OwnerID: owner, Scope: domain.ScopeIndividual, TargetAmount: money.New(9000000, "USD"), MonthlyContribution: money.New(int64(1000+h.rng.IntN(20000)), "USD"), CreatedAt: day(time.January, 1), FundingOrder: i + 1}
		if owner == domain.GroupOwnerID {
			g.Scope = domain.ScopeShared
		}
		if h.chance(2) {
			in := pick(h, cash...)
			g.Allocations = []domain.GoalAllocation{{AccountID: in.ID, Amount: money.New(int64(1000+h.rng.IntN(30000)), in.Currency)}}
		}
		h.goals = append(h.goals, g)
	}
	for i := range h.rng.IntN(6) {
		h.tasks = append(h.tasks, domain.Task{ID: fmt.Sprint("task-", i), Title: fmt.Sprint("To-do number ", i), MemberID: pick(h, append([]string{""}, h.people...)...), Status: domain.StatusOpen, Priority: domain.PriorityMedium, Source: domain.SourceManual, Due: h.today.AddDate(0, 0, 3)})
	}
}

// records are the household as it is stored.
func (h *household) records(settings store.Settings) store.Dataset {
	out := store.Dataset{Settings: settings, Accounts: h.accounts, Categories: categories, Transactions: h.payments, Recurring: h.bills, Budgets: h.budgets, Goals: h.goals, Tasks: h.tasks}
	for i, id := range h.people {
		role := domain.RoleOwner
		if i > 0 {
			role = domain.RoleAdmin
		}
		out.Members = append(out.Members, domain.Member{ID: id, Name: names[id], IsDefault: i == 0, Role: role})
	}
	return out
}
