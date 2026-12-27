// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A purchase in the category of a sinking fund is paid with the money of that fund. The fund
// remembers what each purchase took and from where, so that deleting, merging or correcting the
// purchase gives back exactly that. The arithmetic is proved in formal/lean/CashFlux/Goals.lean and
// the order of events is specified in formal/goals/Spending.tla.

// TransactionChange is one transaction before and after a change. Before is nil for a new one and
// After for one that is deleted.
type TransactionChange struct{ Before, After *domain.Transaction }

// SkipReason says why a fund could not follow a purchase.
type SkipReason string

const (
	// SkippedNoRate means that there is no exchange rate between the purchase and money in the fund.
	SkippedNoRate SkipReason = "no-rate"
	// SkippedUnrecorded means that the purchase was booked before funds remembered what it took, so
	// that nobody knows what to give back.
	SkippedUnrecorded SkipReason = "unrecorded"
)

// SkippedFund is a fund that could not follow a purchase completely.
type SkippedFund struct {
	GoalID, GoalName, TransactionID string
	Reason                          SkipReason
	// Currency is the one without a rate.
	Currency string
}

// Spending is what a change of transactions does to the goals.
type Spending struct {
	// Goals are the ones that change, in the order they were given.
	Goals   []domain.Goal
	Skipped []SkippedFund
}

// spent returns what a transaction spends in a category, as a positive amount in its own currency.
// Transfers, corrections of a balance and entries left out of reports spend nothing.
func spent(t *domain.Transaction, categoryID string) (money.Money, error) {
	if t == nil {
		return money.Money{}, nil
	}
	none := money.Zero(t.Amount.Currency)
	if categoryID == "" || t.IsTransfer() || t.IsBalanceCheckpoint() || !t.CountsInReports() || !t.Amount.IsNegative() {
		return none, nil
	}
	if len(t.Splits) == 0 {
		if t.CategoryID != categoryID {
			return none, nil
		}
		return t.Amount.NegChecked()
	}
	total := none
	for _, line := range t.Splits {
		if line.CategoryID != categoryID {
			continue
		}
		sum, err := total.Sub(line.Amount)
		if err != nil {
			return none, err
		}
		total = sum
	}
	if total.IsNegative() {
		return none, nil
	}
	return total, nil
}

// followsSpending reports whether purchases are paid with the money of a goal.
func followsSpending(g domain.Goal) bool {
	return g.IsSinkingFund && !g.Archived && g.IsFinancial() && g.CategoryID != ""
}

// ApplySpending works out what the funds of a household hold after transactions were added, changed
// or deleted. First every change gives back what the transaction took before, then the new
// transactions take what they spend. A purchase is taken once: what the first fund of its category
// cannot give comes from the next one, and never more than there is.
//
// account says whether an account still exists. What was taken from one that is gone does not come
// back, because its money is gone too. The goals passed in are not changed.
func ApplySpending(all []domain.Goal, changes []TransactionChange, account func(id string) bool, rates currency.Rates) (Spending, error) {
	return ApplySpendingAsOf(all, changes, account, rates, time.Time{})
}

// ApplySpendingAsOf is ApplySpending on a calendar day. When today is non-zero, purchases dated
// after today are recorded as Pending without taking money out of the fund until their day arrives
// (see Effective).
func ApplySpendingAsOf(all []domain.Goal, changes []TransactionChange, account func(id string) bool, rates currency.Rates, today time.Time) (Spending, error) {
	if !today.IsZero() {
		today = dateutil.CalendarDayUTC(today)
	}
	s := spender{goals: slices.Clone(all), changed: map[int]bool{}, account: account, rates: rates, today: today}
	for i, g := range s.goals {
		for _, entry := range g.Spent {
			if s.recorded == nil {
				s.recorded = map[string][]int{}
			}
			if at := s.recorded[entry.TransactionID]; !slices.Contains(at, i) {
				s.recorded[entry.TransactionID] = append(at, i)
			}
		}
	}
	var takes []take
	for _, change := range changes {
		same, err := s.sameSpending(change)
		if err != nil {
			return Spending{}, err
		}
		if same {
			continue
		}
		next := take{by: change.After}
		if change.Before != nil {
			if next.without, err = s.giveBack(change.Before); err != nil {
				return Spending{}, err
			}
		}
		if next.by != nil {
			takes = append(takes, next)
		}
	}
	slices.SortStableFunc(takes, func(a, b take) int {
		if byDay := a.by.Date.Compare(b.by.Date); byDay != 0 {
			return byDay
		}
		return strings.Compare(a.by.ID, b.by.ID)
	})
	for _, next := range takes {
		if err := s.take(next); err != nil {
			return Spending{}, err
		}
	}
	out := Spending{Skipped: s.skipped}
	for i, g := range s.goals {
		if s.changed[i] {
			out.Goals = append(out.Goals, g)
		}
	}
	return out, nil
}

// HasDuePending reports whether any goal has a future-dated purchase whose day has arrived on or
// before today.
func HasDuePending(all []domain.Goal, today time.Time) bool {
	if today.IsZero() {
		return false
	}
	today = dateutil.CalendarDayUTC(today)
	for i := range all {
		for _, entry := range all[i].Spent {
			if entry.Pending && !entry.Day.After(today) {
				return true
			}
		}
	}
	return false
}

// Effective returns goals with any pending future-dated purchases whose day has arrived on or before
// today applied as if they took effect on their own day. When none are due, all is returned as-is
// without allocating.
func Effective(all []domain.Goal, txns []domain.Transaction, accounts []domain.Account, rates currency.Rates, today time.Time) ([]domain.Goal, error) {
	if !HasDuePending(all, today) {
		return all, nil
	}
	today = dateutil.CalendarDayUTC(today)
	dueIDs := map[string]bool{}
	cleaned := slices.Clone(all)
	for i := range cleaned {
		g := &cleaned[i]
		hasDue := false
		for _, entry := range g.Spent {
			if entry.Pending && !entry.Day.After(today) {
				dueIDs[entry.TransactionID] = true
				hasDue = true
			}
		}
		if !hasDue {
			continue
		}
		kept := make([]domain.GoalSpending, 0, len(g.Spent))
		for _, entry := range g.Spent {
			if entry.Pending && !entry.Day.After(today) {
				continue
			}
			kept = append(kept, entry)
		}
		if len(kept) == 0 {
			kept = nil
		}
		g.Spent = kept
	}
	var changes []TransactionChange
	for i := range txns {
		t := &txns[i]
		if !dueIDs[t.ID] || dateutil.CalendarDayUTC(t.Date).After(today) {
			continue
		}
		changes = append(changes, TransactionChange{After: t})
	}
	if len(changes) == 0 {
		return cleaned, nil
	}
	exists := func(string) bool { return true }
	if len(accounts) > 0 {
		byID := make(map[string]bool, len(accounts))
		for _, a := range accounts {
			byID[a.ID] = true
		}
		exists = func(id string) bool { return byID[id] }
	}
	res, err := ApplySpendingAsOf(cleaned, changes, exists, rates, today)
	if err != nil {
		return nil, err
	}
	for _, updated := range res.Goals {
		if i := slices.IndexFunc(cleaned, func(g domain.Goal) bool { return g.ID == updated.ID }); i >= 0 {
			cleaned[i] = updated
		}
	}
	return cleaned, nil
}

// PendingFuture records any existing future-dated report-counting purchases in g's category as
// Pending on g so that creating or linking a sinking fund before their day lets them draw from g
// when their day arrives.
func PendingFuture(g domain.Goal, txns []domain.Transaction, today time.Time) domain.Goal {
	if !followsSpending(g) || today.IsZero() {
		return g
	}
	today = dateutil.CalendarDayUTC(today)
	seen := make(map[string]bool, len(g.Spent))
	for _, entry := range g.Spent {
		seen[entry.TransactionID] = true
	}
	var added []domain.GoalSpending
	for i := range txns {
		t := &txns[i]
		if seen[t.ID] {
			continue
		}
		day := dateutil.CalendarDayUTC(t.Date)
		if !day.After(today) {
			continue
		}
		if amt, err := spent(t, g.CategoryID); err == nil && amt.IsPositive() {
			added = append(added, domain.GoalSpending{TransactionID: t.ID, Day: day, Pending: true})
			seen[t.ID] = true
		}
	}
	if len(added) == 0 {
		return g
	}
	slices.SortStableFunc(added, func(a, b domain.GoalSpending) int {
		if byDay := a.Day.Compare(b.Day); byDay != 0 {
			return byDay
		}
		return strings.Compare(a.TransactionID, b.TransactionID)
	})
	g.Spent = append(slices.Clone(g.Spent), added...)
	return g
}

type spender struct {
	goals    []domain.Goal
	changed  map[int]bool
	recorded map[string][]int // transaction -> the goals that remember it
	account  func(string) bool
	rates    currency.Rates
	today    time.Time
	skipped  []SkippedFund
}

// take is a transaction that takes money out of funds, except out of those in without.
type take struct {
	by      *domain.Transaction
	without map[int]bool
}

// sameSpending reports whether a change leaves what a transaction takes from funds as it was, such
// as a new note or a date change that does not cross today or move a pending purchase.
func (s *spender) sameSpending(change TransactionChange) (bool, error) {
	before, after := change.Before, change.After
	if before == nil || after == nil || before.ID != after.ID {
		return false, nil
	}
	if before.AccountID != after.AccountID || before.GoalID != after.GoalID {
		return false, nil
	}
	beforeFuture := !s.today.IsZero() && dateutil.CalendarDayUTC(before.Date).After(s.today)
	afterFuture := !s.today.IsZero() && dateutil.CalendarDayUTC(after.Date).After(s.today)
	dayChanged := beforeFuture != afterFuture || (afterFuture && !dateutil.CalendarDayUTC(before.Date).Equal(dateutil.CalendarDayUTC(after.Date)))
	categories := map[string]bool{before.CategoryID: true, after.CategoryID: true}
	for _, t := range []*domain.Transaction{before, after} {
		for _, line := range t.Splits {
			categories[line.CategoryID] = true
		}
	}
	for id := range categories {
		x, errX := spent(before, id)
		y, errY := spent(after, id)
		if err := errors.Join(errX, errY); err != nil {
			return false, fmt.Errorf("transaction %q: %w", before.ID, err)
		}
		if x.Amount != y.Amount || !x.IsZero() && x.Currency != y.Currency {
			return false, nil
		}
		if dayChanged && (!x.IsZero() || !y.IsZero()) {
			return false, nil
		}
	}
	return true, nil
}

// giveBack returns what a transaction took to where it came from. It reports the funds whose money
// the transaction may have used before funds remembered it; those keep what they have.
func (s *spender) giveBack(t *domain.Transaction) (unrecorded map[int]bool, err error) {
	at := s.recorded[t.ID]
	if len(at) == 0 {
		return s.unrecorded(t)
	}
	for _, i := range at {
		g := &s.goals[i]
		s.changed[i] = true
		var kept []domain.GoalSpending
		for _, entry := range g.Spent {
			if entry.TransactionID != t.ID {
				kept = append(kept, entry)
				continue
			}
			// A pending future purchase has not taken money yet, and a finished goal does not take money any more.
			if entry.Pending || g.Archived || !g.IsFinancial() || entry.Amount.IsZero() {
				continue
			}
			back, err := s.putBack(g, entry)
			if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
				// The money of the goal is in another currency by now. The entry stays until there is a rate.
				s.skip(*g, t, SkippedNoRate, entry.Amount.Currency)
				kept = append(kept, entry)
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("goal %q: %w", g.ID, err)
			}
			if back {
				*g = g.RecordMove(moveOf(domain.GoalMoveBack, t, entry))
			}
		}
		g.Spent = kept
	}
	delete(s.recorded, t.ID)
	return nil, nil
}

// unrecorded returns the funds a transaction belongs to without a record of what it took.
func (s *spender) unrecorded(t *domain.Transaction) (map[int]bool, error) {
	if !s.today.IsZero() && dateutil.CalendarDayUTC(t.Date).After(s.today) {
		return nil, nil
	}
	out := map[int]bool{}
	for i, g := range s.goals {
		if !followsSpending(g) {
			continue
		}
		amount, err := spent(t, g.CategoryID)
		if err != nil {
			return nil, fmt.Errorf("transaction %q: %w", t.ID, err)
		}
		if !amount.IsPositive() {
			continue
		}
		out[i] = true
		if g.CreatedAt.IsZero() || !t.Date.Before(g.CreatedAt.AddDate(0, 0, -1)) {
			s.skip(g, t, SkippedUnrecorded, "")
		}
	}
	return out, nil
}

// putBack returns one amount to where it was taken from, and reports whether it did.
func (s *spender) putBack(g *domain.Goal, entry domain.GoalSpending) (bool, error) {
	if entry.AccountID == "" {
		if g.CurrentAmount.IsZero() {
			g.CurrentAmount = entry.Amount
			return true, nil
		}
		amount, err := s.rates.Convert(entry.Amount, g.CurrentAmount.Currency)
		if err == nil {
			g.CurrentAmount, err = g.CurrentAmount.Add(amount)
		}
		return err == nil, err
	}
	if !s.account(entry.AccountID) {
		return false, nil
	}
	allocations := slices.Clone(g.Allocations)
	for i, a := range allocations {
		if a.AccountID != entry.AccountID || a.Amount.Currency != entry.Amount.Currency {
			continue
		}
		sum, err := a.Amount.Add(entry.Amount)
		allocations[i].Amount = sum
		g.Allocations = allocations
		return err == nil, err
	}
	g.Allocations = append(allocations, domain.GoalAllocation{AccountID: entry.AccountID, Amount: entry.Amount})
	return true, nil
}

// moveOf is what the history of a goal says about a purchase. It has the day of the purchase, also
// when that is entered or deleted later, so that a goal has at the end of each month what it had by
// then.
func moveOf(kind domain.GoalMoveKind, t *domain.Transaction, entry domain.GoalSpending) domain.GoalMove {
	payee := t.Payee
	if payee == "" {
		payee = t.Desc
	}
	return domain.GoalMove{Kind: kind, Day: dateutil.CalendarDayUTC(t.Date), AccountID: entry.AccountID,
		Amount: entry.Amount, TransactionID: t.ID, Payee: payee}
}

// take takes what a transaction spends out of the funds of each of its categories.
func (s *spender) take(next take) error {
	t := next.by
	var categories []string
	for _, i := range s.fundsFor(t) {
		if id := s.goals[i].CategoryID; !slices.Contains(categories, id) {
			categories = append(categories, id)
		}
	}
	day := dateutil.CalendarDayUTC(t.Date)
	future := !s.today.IsZero() && day.After(s.today)
	for _, category := range categories {
		left, err := spent(t, category)
		if err != nil {
			return fmt.Errorf("transaction %q: %w", t.ID, err)
		}
		if !left.IsPositive() {
			continue
		}
		if future {
			for _, i := range s.fundsFor(t) {
				g := &s.goals[i]
				if g.CategoryID != category {
					continue
				}
				if next.without[i] {
					break
				}
				g.Spent = append(slices.Clone(g.Spent), domain.GoalSpending{TransactionID: t.ID, Day: day, Pending: true})
				s.changed[i] = true
			}
			continue
		}
		first, took, skipped := -1, false, false
		for _, i := range s.fundsFor(t) {
			g := &s.goals[i]
			if g.CategoryID != category {
				continue
			}
			// What an earlier version of the purchase took here is not known. Taking it all again
			// from this fund or from the next one would count it twice.
			if next.without[i] {
				skipped = true
				break
			}
			if first < 0 {
				first = i
			}
			entries, rest, missing, err := s.from(g, t, left)
			if err != nil {
				return fmt.Errorf("goal %q: %w", g.ID, err)
			}
			for _, code := range missing {
				s.skip(*g, t, SkippedNoRate, code)
			}
			if len(entries) > 0 {
				g.Spent = append(slices.Clone(g.Spent), entries...)
				for _, entry := range entries {
					*g = g.RecordMove(moveOf(domain.GoalMoveSpent, t, entry))
				}
				s.changed[i], took = true, true
			}
			if left = rest; left.IsZero() {
				break
			}
		}
		if !took && !skipped && first >= 0 {
			g := &s.goals[first]
			g.Spent = append(slices.Clone(g.Spent), domain.GoalSpending{TransactionID: t.ID, Amount: money.Zero(g.TargetAmount.Currency)})
			s.changed[first] = true
		}
	}
	return nil
}

// fundsFor returns the funds in the order in which a purchase takes from them: the one it names,
// and then the order in which goals get their money.
func (s *spender) fundsFor(t *domain.Transaction) []int {
	index := make(map[string]int, len(s.goals))
	var funds []domain.Goal
	for i, g := range s.goals {
		if followsSpending(g) {
			index[g.ID] = i
			funds = append(funds, g)
		}
	}
	funds = FundingOrdered(funds)
	slices.SortStableFunc(funds, func(a, b domain.Goal) int {
		switch named := t.GoalID != ""; {
		case named && a.ID == t.GoalID && b.ID != t.GoalID:
			return -1
		case named && b.ID == t.GoalID && a.ID != t.GoalID:
			return 1
		}
		return 0
	})
	out := make([]int, len(funds))
	for i, g := range funds {
		out[i] = index[g.ID]
	}
	return out
}

// from takes up to amount out of one goal: first what is set aside in the account that paid, then
// money that is not tied to an account, then the other accounts. It returns what was taken where,
// how much of the amount is left, and the currencies that could not be compared with it.
func (s *spender) from(g *domain.Goal, t *domain.Transaction, amount money.Money) (entries []domain.GoalSpending, left money.Money, missing []string, err error) {
	left = amount
	unrated := map[string]bool{}
	allocations := slices.Clone(g.Allocations)
	record := func(accountID string, have *money.Money) error {
		if left.IsZero() || !have.IsPositive() {
			return nil
		}
		used, rest, err := s.part(left, *have)
		if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
			unrated[have.Currency] = true
			return nil
		}
		if err != nil {
			return err
		}
		left = rest
		if used.IsZero() {
			return nil
		}
		if *have, err = have.Sub(used); err != nil {
			return err
		}
		entries = append(entries, domain.GoalSpending{TransactionID: t.ID, AccountID: accountID, Amount: used})
		return nil
	}
	for i := range allocations {
		if allocations[i].AccountID == t.AccountID {
			if err := record(t.AccountID, &allocations[i].Amount); err != nil {
				return nil, amount, nil, err
			}
		}
	}
	saved := g.CurrentAmount
	if err := record("", &saved); err != nil {
		return nil, amount, nil, err
	}
	for i := range allocations {
		if allocations[i].AccountID != t.AccountID {
			if err := record(allocations[i].AccountID, &allocations[i].Amount); err != nil {
				return nil, amount, nil, err
			}
		}
	}
	g.CurrentAmount = saved
	g.Allocations = slices.DeleteFunc(allocations, func(a domain.GoalAllocation) bool { return a.Amount.IsZero() })
	return entries, left, slices.Sorted(maps.Keys(unrated)), nil
}

// part takes as much of amount as have allows. used is in the currency of have and left in that of
// amount.
func (s *spender) part(amount, have money.Money) (used, left money.Money, err error) {
	if have.Currency == "" {
		return used, amount, currency.ErrUnknownRate
	}
	needed, err := s.rates.Convert(amount, have.Currency)
	if err != nil {
		return used, amount, err
	}
	if needed.Amount <= have.Amount {
		return needed, money.Zero(amount.Currency), nil
	}
	worth, err := s.rates.Convert(have, amount.Currency)
	if err != nil {
		return used, amount, err
	}
	if worth.Amount > amount.Amount {
		worth = amount
	}
	left, err = amount.Sub(worth)
	return have, left, err
}

func (s *spender) skip(g domain.Goal, t *domain.Transaction, reason SkipReason, code string) {
	s.skipped = append(s.skipped, SkippedFund{GoalID: g.ID, GoalName: g.Name, TransactionID: t.ID, Reason: reason, Currency: code})
}
