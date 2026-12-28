// SPDX-License-Identifier: MIT

package goalplan

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PaidOff names the entries of a goal that WithDebts makes: PaidOff and the id of the transaction on the
// debt, or PaidOff alone for what was paid before the goal began.
const PaidOff = "paid-off:"

// DebtOf returns the debt that a goal pays off: the one whose account it names. A goal that was put away
// keeps what it had then, and pays off nothing any more. One that has money set aside in accounts, which
// older versions allowed, goes on saving until somebody has said what it is for; see SeemsToPay.
func DebtOf(goal domain.Goal, accounts []domain.Account) (domain.Account, bool) {
	if len(goal.Allocations) > 0 && slices.ContainsFunc(goal.Allocations, func(a domain.GoalAllocation) bool { return a.Amount.IsPositive() }) {
		return domain.Account{}, false
	}
	return named(goal, accounts)
}

// DebtArchived reports whether goal pays off a debt whose account is currently archived.
// While its debt is archived, the goal asks for nothing and takes nothing off "You can spend",
// and comes back automatically when the debt is unarchived.
func DebtArchived(goal domain.Goal, accounts []domain.Account) bool {
	debt, ok := DebtOf(goal, accounts)
	return ok && debt.Archived
}

// PaidAmount returns the known amount paid off on a goal returned by WithDebts, in the goal's own
// currency, and false when no exchange rate was available so callers never persist the display
// sentinel written by WithDebts.
func PaidAmount(worked domain.Goal) (money.Money, bool) {
	code := worked.TargetAmount.Currency
	if code == "" || worked.CurrentAmount.Currency != code {
		return money.Zero(code), false
	}
	return worked.CurrentAmount, true
}

// SeemsToPay returns the debt that a goal may be there to pay off, among some debts: the one whose account
// it names, or else the one it looks like. It is a question to ask and never an answer.
func SeemsToPay(goal domain.Goal, debts []domain.Account) (domain.Account, bool) {
	if debt, ok := named(goal, debts); ok {
		return debt, true
	}
	return LooksLike(goal.Name, debts)
}

func named(goal domain.Goal, accounts []domain.Account) (domain.Account, bool) {
	if goal.AccountID == "" || goal.Archived || !goal.IsFinancial() {
		return domain.Account{}, false
	}
	i := slices.IndexFunc(accounts, func(a domain.Account) bool { return a.ID == goal.AccountID && a.IsLiability() })
	if i < 0 {
		return domain.Account{}, false
	}
	return accounts[i], true
}

// Owed turns the balance of a debt into what is owed. It is below zero when more was paid than that.
func Owed(debt domain.Account, balance money.Money) (money.Money, error) {
	if balance.Currency == "" {
		balance.Currency = debt.Currency
	}
	return balance.Mul(-debt.InflowSign())
}

// WithDebts returns the goals with those that pay off a debt worked out from it, and all others as they
// are. balances are those at the end of today, or nil for a caller that has none.
//
// Such a goal has what was paid off, and what people wrote down for it counts for nothing, so no payment
// counts twice. The debt it began with is the target, or what was owed on the day it was added when that
// was more: then the goal is to pay off a part. What it lacks is never more than what is owed; see
// CashFlux.DebtGoal. Money that is set aside for it somewhere is not paid yet, and is not in it. It counts
// on no growth.
//
// When nobody knows on what day a goal began and its target is less than what is owed, nobody knows what
// was paid for it either. It has what people wrote down then.
func WithDebts(goals []domain.Goal, accounts []domain.Account, balances map[string]money.Money, transactions []domain.Transaction, rates currency.Rates, today time.Time) ([]domain.Goal, error) {
	out := slices.Clone(goals)
	for i, goal := range out {
		debt, ok := DebtOf(goal, accounts)
		if !ok {
			continue
		}
		if balances == nil {
			var err error
			if balances, err = ledger.BalancesThrough(accounts, transactions, today); err != nil {
				return nil, err
			}
		}
		owed, err := Owed(debt, balances[debt.ID])
		if err != nil {
			return nil, err
		}
		if out[i], err = paying(goal, debt, owed, transactions, rates, dateutil.CalendarDayUTC(today)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// CountsFor reports whether an entry of the debt that a goal pays off came after the goal began, and so counts for it.
// Without a day on which it began every entry does.
func CountsFor(goal domain.Goal, t domain.Transaction) bool {
	began := goal.CreatedAt
	if goal.DebtStart != nil {
		began = goal.DebtStart.At
	}
	if began.IsZero() {
		return true
	}
	first, day := dateutil.CalendarDayUTC(began), dateutil.CalendarDayUTC(t.Date)
	return day.After(first) || goal.DebtStart != nil && day.Equal(first) && !slices.Contains(goal.DebtStart.Before, t.ID)
}

func paying(goal domain.Goal, debt domain.Account, owed money.Money, transactions []domain.Transaction, rates currency.Rates, today time.Time) (domain.Goal, error) {
	written := goal.Contributions
	goal.ExpectedReturnBips, goal.Allocations, goal.ContributionHistory = 0, nil, nil
	goal.Contributions, goal.Moves = nil, nil
	code := goal.TargetAmount.Currency
	so, err := followed(goal, debt, owed, transactions, rates, today)
	if currency.NoRate(err) {
		goal.CurrentAmount = money.New(1, debt.Currency) // Of names the currency, and nothing is known
		return goal, nil
	}
	if err != nil {
		return goal, err
	}
	if !so.known {
		for _, c := range written {
			if c.AccountID == "" {
				goal.Contributions = append(goal.Contributions, c)
			}
		}
		return goal, nil
	}
	has := func(owed int64) int64 { return paidOff(goal.TargetAmount.Amount, so.base, owed) }
	had := has(so.started)
	if had != 0 {
		goal.Contributions = append(goal.Contributions, domain.GoalContribution{ID: PaidOff, At: so.first, Amount: money.New(had, code), Opening: true})
	}
	for i, t := range so.entries {
		next := has(so.after[i])
		if next != had {
			goal.Contributions = append(goal.Contributions, domain.GoalContribution{ID: PaidOff + t.ID, At: t.Date, Amount: money.New(next-had, code)})
		}
		had = next
	}
	goal.CurrentAmount = money.New(has(so.now), code)
	return goal, nil
}

// course is what was owed on a debt since a goal to pay it off began, in the currency of the goal and never below zero.
type course struct {
	// known is false when nobody knows what was owed when the goal began. Only now is filled in then.
	known bool
	// first is the day on which it began, started what was owed then, and base what counts as the debt it began with.
	first         time.Time
	started, base int64
	// entries are those of the debt since then, the oldest first, and after what was owed after each of them.
	entries []domain.Transaction
	after   []int64
	now     int64
}

// followed takes what is owed today back to the day on which a goal for the debt began.
func followed(goal domain.Goal, debt domain.Account, owed money.Money, transactions []domain.Transaction, rates currency.Rates, today time.Time) (course, error) {
	in := func(amount money.Money) (int64, error) {
		there, err := rates.Convert(amount, goal.TargetAmount.Currency)
		return max(there.Amount, 0), err
	}
	now, err := in(owed)
	if err != nil {
		return course{}, err
	}
	began := goal.CreatedAt
	if goal.DebtStart != nil {
		began = goal.DebtStart.At
	}
	dated := !began.IsZero()
	out := course{known: dated || goal.TargetAmount.Amount >= now, first: dateutil.CalendarDayUTC(began), now: now, base: goal.TargetAmount.Amount}
	if !out.known {
		return out, nil
	}
	for i := range transactions {
		if transactions[i].AccountID != debt.ID {
			continue
		}
		day := dateutil.CalendarDayUTC(transactions[i].Date)
		if !day.After(today) && CountsFor(goal, transactions[i]) {
			out.entries = append(out.entries, transactions[i])
		}
	}
	// The latest first, they take what is owed back. Those of one day keep the order in which they were found then.
	slices.SortStableFunc(out.entries, func(a, b domain.Transaction) int { return b.Date.Compare(a.Date) })
	slices.Reverse(out.entries)
	out.after = make([]int64, len(out.entries))
	for i := len(out.entries) - 1; i >= 0; i-- {
		if out.after[i], err = in(owed); err != nil {
			return course{}, err
		}
		comes, err := out.entries[i].Amount.Mul(debt.InflowSign())
		if err == nil {
			owed, err = owed.Add(comes)
		}
		if err != nil {
			return course{}, err
		}
	}
	if out.started, err = in(owed); err != nil {
		return course{}, err
	}
	if dated {
		out.base = max(out.base, out.started)
	} else if out.first = today; len(out.entries) > 0 {
		out.first = dateutil.CalendarDayUTC(out.entries[0].Date)
	}
	return out, nil
}

// above returns by how much a debt is above what a goal began with, today and when this month began. The goal has paid
// off nothing then, and that much comes off first. Interest can bring it there, and what was bought with a card.
func (c course) above(today time.Time) (now, before int64) {
	if !c.known {
		return 0, 0
	}
	start, was := dateutil.MonthStart(today), c.started
	for i, t := range c.entries {
		if dateutil.CalendarDayUTC(t.Date).Before(start) {
			was = c.after[i]
		}
	}
	return max(c.now-c.base, 0), max(was-c.base, 0)
}

// Owes returns a goal for a debt that owes an amount today. What the debt is above what it was when the goal began is still
// to be paid as well, and Aside counts it, so that a payment counts in full and interest takes as much off again whether
// the goal has something already or not. See above in CashFlux.DebtGoal.
func (g Goal) Owes(debt domain.Account, owed money.Money, transactions []domain.Transaction, rates currency.Rates, today time.Time) (Goal, error) {
	code := g.TargetAmount.Currency
	there, err := rates.Convert(owed, code)
	if err != nil {
		return g, err
	}
	so, err := followed(g.Goal, debt, owed, transactions, rates, dateutil.CalendarDayUTC(today))
	if err != nil {
		return g, err
	}
	now, before := so.above(dateutil.CalendarDayUTC(today))
	g.DebtID, g.DebtBalance, g.Above = debt.ID, money.New(max(there.Amount, 0), code), money.New(now, code)
	if g.ToGo, err = g.ToGo.Add(g.Above); err == nil {
		g.Aside, err = g.Aside.Add(money.New(before-now, code))
	}
	return g, err
}

// AfterPause returns what is owed on the debt of a paused goal when the month begins in which the pause ends, and how much of
// it the goal lacks. Until then each month charges its interest and only the bills are paid, as in Paths. The interest of the
// month in which it ends is part of both, as that of a running month is.
func (g Goal) AfterPause() (owed, lacks int64, err error) {
	saver, err := g.Saver(0)
	if err != nil {
		return 0, 0, err
	}
	now, err := DebtMonthlyRate(saver.DebtAPR)
	if err != nil {
		return 0, 0, err
	}
	rates, err := debtRatesFrom(now, saver.DebtLater)
	if err != nil {
		return 0, 0, err
	}
	if lacks, err = money.Sub(saver.Target, saver.Have); err != nil {
		return 0, 0, err
	}
	lacks = max(lacks, 0)
	owed = max(saver.DebtBalance, lacks)
	for month := 1; month <= g.Wait && lacks > 0; month++ {
		paid := saver.comes(month-1, lacks)
		interest, err := rates.in(month).Of(owed-paid, money.RoundHalfAwayFromZero)
		if err == nil && paid == lacks {
			interest = 0 // the bills got there
		}
		if err == nil {
			owed, err = money.Add(owed, interest-paid)
		}
		if err == nil {
			lacks, err = money.Add(lacks, interest-paid)
		}
		if err != nil {
			return 0, 0, err
		}
	}
	return owed, lacks, nil
}

// paidOff is what a goal has that pays off a debt: what is gone of the debt it began with, and not more
// than its target. All amounts are not below zero, and base is not below target.
func paidOff(target, base, owed int64) int64 { return min(max(base-owed, 0), target) }

// StillAsks is what a goal that pays off a debt still asks for in a month when others pay some of its
// part: bills and planned transfers to the debt, and goals for the same debt that come before it. With
// them it never comes to more than the part, or than the others when they pay more; see CashFlux.DebtGoal.
func StillAsks(needs, others int64) int64 { return max(needs-max(others, 0), 0) }

// about are words that say that a goal is there to pay something off. They are English, like the names
// the app suggests; a goal in another language is found by the name of the account.
var about = [][]string{{"pay", "off"}, {"payoff"}, {"paying", "off"}, {"pay", "down"}, {"paying", "down"}, {"pay", "back"}, {"debt", "free"}}

// common are words that say what a debt is, and not which one.
var common = map[string]bool{"loan": true, "loans": true, "card": true, "credit": true, "debt": true, "mortgage": true}

// little are words that say nothing.
var little = map[string]bool{"the": true, "my": true, "our": true, "and": true, "for": true, "with": true, "account": true, "bank": true, "pay": true, "off": true}

// LooksLike picks the debt that a goal seems to pay off by their names, and false when it looks like
// none. It is a question to ask and never an answer. The whole name of an account in that of the goal
// counts most. Otherwise the goal has to say that it pays something off, and the debt that shares most
// words with it counts, of several the first.
func LooksLike(goal string, debts []domain.Account) (domain.Account, bool) {
	name := words(goal)
	best, most := domain.Account{}, 0
	for _, debt := range debts {
		other := words(debt.Name)
		points := 0
		switch {
		case within(name, other) && slices.ContainsFunc(other, func(word string) bool { return len(word) > 2 && !little[word] }):
			points = 1000 + len(other)
		case slices.ContainsFunc(about, func(phrase []string) bool { return within(name, phrase) }):
			for _, word := range other {
				switch {
				case len(word) < 3 || little[word] || !slices.Contains(name, word):
				case common[word]:
					points++
				default:
					points += 10
				}
			}
		}
		if points > most {
			best, most = debt, points
		}
	}
	return best, most > 0
}

// words are the words of a name in small letters.
func words(name string) []string {
	return strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// within reports whether some words stand together in others.
func within(all, some []string) bool {
	for i := 0; i+len(some) <= len(all); i++ {
		if slices.Equal(all[i:i+len(some)], some) {
			return true
		}
	}
	return false
}
