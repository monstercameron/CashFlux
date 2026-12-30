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

// A purchase takes from a fund on its own day, or when it is entered if that is later, and a refund
// linked to it gives back on the day of the refund, or when it is linked. What a goal holds therefore
// never depends on whether something else was saved in between: Settle does what has fallen due first,
// in the order of the days, and Apply follows with what is changed now.

// TransactionChange is one transaction before and after a change. Before is nil for a new one and
// After for one that is deleted. The transaction can be the same and only its refunds differ.
type TransactionChange struct {
	Before, After *domain.Transaction
	// RefundsBefore and RefundsAfter are the refunds linked to it.
	RefundsBefore, RefundsAfter Refunds
}

// Funds are the goals of a household with what they need to follow its purchases.
type Funds struct {
	Goals []domain.Goal
	// Categories says for goals that the same command changed for which category they paid before it, and
	// "" for one that paid for none.
	Categories map[string]string
	// Merged maps categories that were merged away in this command to the category that took their place.
	// A purchase whose only change follows Merged enters nothing and leaves every goal as it was.
	Merged map[string]string
	// Account says whether an account still exists. What was taken from one that is gone does not come
	// back, because its money is gone too.
	Account func(id string) bool
	Rates   currency.Rates
	// Today is the calendar day. Without it every purchase takes at once.
	Today time.Time
}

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
// or deleted, whatever their day. See Funds.Apply.
func ApplySpending(all []domain.Goal, changes []TransactionChange, account func(id string) bool, rates currency.Rates) (Spending, error) {
	return Funds{Goals: all, Account: account, Rates: rates}.Apply(changes)
}

// Apply works out what the funds hold after transactions were added, changed or deleted. First every
// change gives back what the transaction took before, then the new transactions take what they spend. A
// purchase is taken once: what the first fund of its category cannot give comes from the next one, and
// never more than there is. One that is dated ahead waits as Pending until its day.
//
// What waited until today has to be settled before, see Settle. The goals of f are not changed.
func (f Funds) Apply(changes []TransactionChange) (Spending, error) {
	s := f.spender()
	var events []event
	for _, change := range changes {
		same, err := s.sameSpending(change)
		if err != nil {
			return Spending{}, err
		}
		if same {
			again, err := s.refundsChanged(change)
			if err != nil {
				return Spending{}, err
			}
			events = append(events, again...)
			continue
		}
		var without map[int]bool
		if change.Before != nil {
			if without, err = s.giveBack(change.Before); err != nil {
				return Spending{}, err
			}
		}
		if change.After != nil {
			events = append(events, s.eventsOf(change.After, change.RefundsAfter, without)...)
		} else if change.Before != nil {
			s.unname(change.Before.ID)
		}
	}
	return s.play(events)
}

// unname takes the id of a deleted transaction out of what goals remember, which keeps the day, the amount
// and the payee. Nothing may point to a transaction that is gone: the kernel would refuse to delete it again
// after an undo.
func (s *spender) unname(id string) {
	for i := range s.goals {
		g := &s.goals[i]
		if at := slices.IndexFunc(g.Moves, func(m domain.GoalMove) bool { return m.TransactionID == id }); at >= 0 {
			g.Moves = slices.Clone(g.Moves)
			for ; at < len(g.Moves); at++ {
				if g.Moves[at].TransactionID == id {
					g.Moves[at].TransactionID = ""
				}
			}
			s.changed[i] = true
		}
		if at := slices.IndexFunc(g.Contributions, func(c domain.GoalContribution) bool { return c.TxnID == id }); at >= 0 {
			g.Contributions = slices.Clone(g.Contributions)
			for ; at < len(g.Contributions); at++ {
				if g.Contributions[at].TxnID == id {
					g.Contributions[at].TxnID = ""
				}
			}
			s.changed[i] = true
		}
	}
}

// spender returns what works on a copy of the goals.
func (f Funds) spender() *spender {
	s := &spender{goals: slices.Clone(f.Goals), changed: map[int]bool{}, account: f.Account, rates: f.Rates, categories: f.Categories, merged: f.Merged}
	if !f.Today.IsZero() {
		s.today = dateutil.CalendarDayUTC(f.Today)
	}
	return s
}

// event is something that moves the money of funds on a day: a purchase, or a refund of it.
type event struct {
	day     time.Time
	refund  bool
	by      *domain.Transaction
	refunds Refunds
	without map[int]bool // funds the purchase does not take from
}

// eventsOf returns a purchase and what its refunds did up to today. A refund does nothing before the
// purchase itself.
func (s *spender) eventsOf(t *domain.Transaction, refunds Refunds, without map[int]bool) []event {
	bought := dateutil.CalendarDayUTC(t.Date)
	out := []event{{day: bought, by: t, refunds: refunds, without: without}}
	if s.ahead(bought) {
		return out
	}
	for _, day := range refunds.days(t) {
		if !s.ahead(day) {
			out = append(out, event{day: day, refund: true, by: t, refunds: refunds})
		}
	}
	return out
}

// ahead reports whether a day has not come yet.
func (s *spender) ahead(day time.Time) bool { return !s.today.IsZero() && day.After(s.today) }

// play lets events happen in the order of their days. On one day purchases come before refunds, and
// those of one kind go by their ids.
func (s *spender) play(events []event) (Spending, error) {
	slices.SortStableFunc(events, func(a, b event) int {
		if byDay := a.day.Compare(b.day); byDay != 0 {
			return byDay
		}
		if a.refund != b.refund {
			if b.refund {
				return -1
			}
			return 1
		}
		return strings.Compare(a.by.ID, b.by.ID)
	})
	for _, e := range events {
		var err error
		if e.refund {
			err = s.refund(e)
		} else {
			err = s.take(e)
		}
		if err != nil {
			return Spending{}, err
		}
	}
	for _, e := range events {
		s.expect(e.by, e.refunds)
	}
	out := Spending{Skipped: s.skipped}
	for i, g := range s.goals {
		if s.changed[i] {
			out.Goals = append(out.Goals, g)
		}
	}
	return out, nil
}

type spender struct {
	goals      []domain.Goal
	changed    map[int]bool
	categories map[string]string // of goals before the command, see Funds
	merged     map[string]string // categories merged away in this command, see Funds
	account    func(string) bool
	rates      currency.Rates
	today      time.Time
	skipped    []SkippedFund
}

// remembering returns the goals that remember a transaction.
func (s *spender) remembering(id string) []int {
	var out []int
	for i := range s.goals {
		if slices.ContainsFunc(s.goals[i].Spent, func(e domain.GoalSpending) bool { return e.TransactionID == id }) {
			out = append(out, i)
		}
	}
	return out
}

// afterMerge returns t with merged categories replaced by their heirs.
func (s *spender) afterMerge(t *domain.Transaction) *domain.Transaction {
	if len(s.merged) == 0 {
		return t
	}
	out := *t
	if to, ok := s.merged[out.CategoryID]; ok {
		out.CategoryID = to
	}
	if len(out.Splits) > 0 {
		out.Splits = slices.Clone(out.Splits)
		for i := range out.Splits {
			if to, ok := s.merged[out.Splits[i].CategoryID]; ok {
				out.Splits[i].CategoryID = to
			}
		}
	}
	return &out
}

// rebaseMerged updates Spent.Basis when a merge combines split lines into one category so that a
// later Mend (such as Redo or sync) does not mistake the combined total for a new purchase.
func (s *spender) rebaseMerged(before, after *domain.Transaction) error {
	for _, i := range s.remembering(before.ID) {
		g := &s.goals[i]
		var spentCopy []domain.GoalSpending
		for j, e := range g.Spent {
			if e.TransactionID != before.ID || e.Pending || e.Basis == "" {
				continue
			}
			afterCat := s.paidFor(*g, e, after)
			next, err := basisOf(after, afterCat)
			if err != nil {
				return fmt.Errorf("transaction %q: %w", before.ID, err)
			}
			if e.Basis == next {
				continue
			}
			matches, err := s.basisMatchesBefore(before, *g, e.Basis, afterCat)
			if err != nil {
				return fmt.Errorf("transaction %q: %w", before.ID, err)
			}
			if !matches {
				continue
			}
			if spentCopy == nil {
				spentCopy = slices.Clone(g.Spent)
			}
			spentCopy[j].Basis = next
		}
		if spentCopy != nil {
			g.Spent = spentCopy
			s.changed[i] = true
		}
	}
	return nil
}

func (s *spender) basisMatchesBefore(before *domain.Transaction, g domain.Goal, basis, afterCat string) (bool, error) {
	check := func(cat string) (bool, error) {
		if cat == "" {
			return false, nil
		}
		b, err := basisOf(before, cat)
		return b == basis, err
	}
	if ok, err := check(afterCat); err != nil || ok {
		return ok, err
	}
	if ok, err := check(s.categories[g.ID]); err != nil || ok {
		return ok, err
	}
	for from, to := range s.merged {
		if to != afterCat {
			continue
		}
		if ok, err := check(from); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// redateMoves moves a settled purchase's history entries from beforeDay to afterDay when only its
// calendar day changed, keeping linked refund returns on their own days.
func (s *spender) redateMoves(id string, beforeDay, afterDay time.Time) {
	type returnKey struct {
		account  string
		currency string
		amount   int64
	}
	for i := range s.goals {
		g := &s.goals[i]
		returned := map[returnKey]int{}
		for _, e := range g.Spent {
			if e.TransactionID != id || e.Pending {
				continue
			}
			for _, r := range e.Returned {
				if dateutil.CalendarDayUTC(r.Day).Equal(beforeDay) {
					returned[returnKey{e.AccountID, r.Amount.Currency, r.Amount.Amount}]++
				}
			}
		}
		var movesCopy []domain.GoalMove
		for j := len(g.Moves) - 1; j >= 0; j-- {
			m := g.Moves[j]
			if m.TransactionID != id || !dateutil.CalendarDayUTC(m.Day).Equal(beforeDay) {
				continue
			}
			if m.Kind == domain.GoalMoveBack {
				key := returnKey{m.AccountID, m.Amount.Currency, m.Amount.Amount}
				if returned[key] > 0 {
					returned[key]--
					continue
				}
			}
			if movesCopy == nil {
				movesCopy = slices.Clone(g.Moves)
			}
			movesCopy[j].Day = afterDay
		}
		if movesCopy != nil {
			g.Moves = movesCopy
			s.changed[i] = true
		}
	}
}

// sameSpending reports whether a change leaves what a transaction takes from funds as it was, such
// as a new note, a category merge, or a settled purchase's date change (whose Moves are re-dated
// in place without re-drawing funds).
func (s *spender) sameSpending(change TransactionChange) (bool, error) {
	before, after := change.Before, change.After
	if before == nil || after == nil || before.ID != after.ID {
		return false, nil
	}
	if before.AccountID != after.AccountID || before.GoalID != after.GoalID {
		return false, nil
	}
	beforeDay := dateutil.CalendarDayUTC(before.Date)
	afterDay := dateutil.CalendarDayUTC(after.Date)
	beforeFuture, afterFuture := s.ahead(beforeDay), s.ahead(afterDay)
	dayChanged := beforeFuture != afterFuture || (afterFuture && !beforeDay.Equal(afterDay))
	redate := !beforeFuture && !afterFuture && !beforeDay.Equal(afterDay)
	same := func(from *domain.Transaction, was, is string) (bool, error) {
		x, errX := spent(from, was)
		y, errY := spent(after, is)
		if err := errors.Join(errX, errY); err != nil {
			return false, fmt.Errorf("transaction %q: %w", before.ID, err)
		}
		if x.IsZero() && y.IsZero() {
			return true, nil
		}
		return x.Amount == y.Amount && x.Currency == y.Currency && !dayChanged, nil
	}
	sameAll := func(from *domain.Transaction) (bool, error) {
		categories := map[string]bool{from.CategoryID: true, after.CategoryID: true}
		for _, t := range []*domain.Transaction{from, after} {
			for _, line := range t.Splits {
				categories[line.CategoryID] = true
			}
		}
		for id := range categories {
			equal, err := same(from, id, id)
			if err != nil || !equal {
				return false, err
			}
		}
		return true, nil
	}
	if all, err := sameAll(before); err != nil || all {
		if all && redate {
			s.redateMoves(before.ID, beforeDay, afterDay)
		}
		return all, err
	}
	// Future purchases have not moved any money yet; let Apply re-point their Pending marks so
	// they still draw from the merged-into category's goals on their day.
	if len(s.merged) > 0 && !afterFuture {
		if all, err := sameAll(s.afterMerge(before)); err != nil {
			return false, err
		} else if all {
			if redate {
				s.redateMoves(before.ID, beforeDay, afterDay)
			}
			return true, s.rebaseMerged(before, after)
		}
	}
	if len(s.categories) == 0 {
		return false, nil
	}
	// Categories that became one take their goals along: nothing changes for a fund that paid for the
	// purchase before and does so now.
	for _, g := range s.goals {
		is := PaysFor(g)
		was, changed := s.categories[g.ID]
		if !changed {
			was = is
		}
		remembers := slices.ContainsFunc(g.Spent, func(e domain.GoalSpending) bool { return e.TransactionID == before.ID })
		if remembers && (was == "" || is == "") {
			return false, nil
		}
		if equal, err := same(before, was, is); err != nil || !equal {
			return false, err
		}
	}
	if redate {
		s.redateMoves(before.ID, beforeDay, afterDay)
	}
	return true, nil
}

// giveBack returns what a transaction took to where it came from. It reports the funds whose money
// the transaction may have used before funds remembered it; those keep what they have.
func (s *spender) giveBack(t *domain.Transaction) (unrecorded map[int]bool, err error) {
	at := s.remembering(t.ID)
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
			back, err := s.putBack(g, entry.AccountID, entry.Kept())
			if currency.NoRate(err) {
				// The money of the goal is in another currency by now. The entry stays until there is a rate.
				s.skip(*g, t, SkippedNoRate, entry.Amount.Currency)
				kept = append(kept, entry)
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("goal %q: %w", g.ID, err)
			}
			if back {
				day := dateutil.CalendarDayUTC(t.Date)
				*g = g.RecordMove(moveOf(domain.GoalMoveBack, t, entry.AccountID, entry.Amount, day))
				for _, r := range entry.Returned { // came back already, on its own day
					*g = g.RecordMove(moveOf(domain.GoalMoveSpent, t, entry.AccountID, r.Amount, r.Day))
				}
			}
		}
		g.Spent = kept
	}
	return nil, nil
}

// unrecorded returns the funds a transaction belongs to without a record of what it took.
func (s *spender) unrecorded(t *domain.Transaction) (map[int]bool, error) {
	if s.ahead(dateutil.CalendarDayUTC(t.Date)) {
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

// putBack returns an amount to where it was taken from, and reports whether it did.
func (s *spender) putBack(g *domain.Goal, accountID string, back money.Money) (bool, error) {
	if back.IsZero() {
		return true, nil
	}
	if accountID == "" {
		if g.CurrentAmount.IsZero() {
			g.CurrentAmount = back
			return true, nil
		}
		amount, err := s.rates.Convert(back, g.CurrentAmount.Currency)
		if err == nil {
			g.CurrentAmount, err = g.CurrentAmount.Add(amount)
		}
		return err == nil, err
	}
	if !s.account(accountID) {
		return false, nil
	}
	allocations := slices.Clone(g.Allocations)
	for i, a := range allocations {
		if a.AccountID != accountID || a.Amount.Currency != back.Currency {
			continue
		}
		sum, err := a.Amount.Add(back)
		allocations[i].Amount = sum
		g.Allocations = allocations
		return err == nil, err
	}
	g.Allocations = append(allocations, domain.GoalAllocation{AccountID: accountID, Amount: back})
	return true, nil
}

// moveOf is what the history of a goal says about a purchase. It has the day of the purchase or of its
// refund, also when that is entered or deleted later, so that a goal has at the end of each month what
// it had by then.
func moveOf(kind domain.GoalMoveKind, t *domain.Transaction, accountID string, amount money.Money, day time.Time) domain.GoalMove {
	payee := t.Payee
	if payee == "" {
		payee = t.Desc
	}
	return domain.GoalMove{Kind: kind, Day: day, AccountID: accountID, Amount: amount, TransactionID: t.ID, Payee: payee}
}

// take takes what a transaction spends out of the funds of each of its categories.
func (s *spender) take(next event) error {
	t := next.by
	var categories []string
	for _, i := range s.fundsFor(t) {
		if id := s.goals[i].CategoryID; !slices.Contains(categories, id) {
			categories = append(categories, id)
		}
	}
	for _, category := range categories {
		left, err := spent(t, category)
		if err != nil {
			return fmt.Errorf("transaction %q: %w", t.ID, err)
		}
		if !left.IsPositive() {
			continue
		}
		if s.ahead(next.day) {
			s.wait(next, category)
			continue
		}
		first, took, skipped, err := s.draw(t, category, left, next.without, next.day)
		if err != nil {
			return err
		}
		if !took && !skipped && first >= 0 {
			g := &s.goals[first]
			basis, err := basisOf(t, category)
			if err != nil {
				return fmt.Errorf("transaction %q: %w", t.ID, err)
			}
			nothing := domain.GoalSpending{TransactionID: t.ID, Amount: money.Zero(g.TargetAmount.Currency), Basis: basis}
			if len(t.Splits) > 0 {
				nothing.CategoryID = category
			}
			g.Spent = append(slices.Clone(g.Spent), nothing)
			s.changed[first] = true
		}
	}
	return nil
}

// wait notes a purchase that is dated ahead on the funds it will take from.
func (s *spender) wait(next event, category string) {
	for _, i := range s.fundsFor(next.by) {
		g := &s.goals[i]
		if g.CategoryID != category {
			continue
		}
		if next.without[i] {
			break
		}
		g.Spent = append(slices.Clone(g.Spent), domain.GoalSpending{TransactionID: next.by.ID, Day: next.day, Pending: true})
		s.changed[i] = true
	}
}

// draw takes up to left out of the funds of a category, one after the other. It returns the first of
// them, whether any gave something, and whether it stopped at one that is not to give.
func (s *spender) draw(t *domain.Transaction, category string, left money.Money, without map[int]bool, day time.Time) (first int, took, skipped bool, err error) {
	first = -1
	before := s.fundsUsed(t.ID)
	basis, err := basisOf(t, category)
	if err != nil {
		return first, false, false, fmt.Errorf("transaction %q: %w", t.ID, err)
	}
	for _, i := range s.fundsFor(t) {
		g := &s.goals[i]
		if g.CategoryID != category {
			continue
		}
		// What an earlier version of the purchase took here is not known. Taking it all again
		// from this fund or from the next one would count it twice.
		if without[i] {
			return first, took, true, nil
		}
		if first < 0 {
			first = i
		}
		entries, rest, missing, err := s.from(g, t, left)
		if err != nil {
			return first, took, false, fmt.Errorf("goal %q: %w", g.ID, err)
		}
		for _, code := range missing {
			s.skip(*g, t, SkippedNoRate, code)
		}
		if len(entries) > 0 {
			for at := range entries {
				entries[at].Fund, entries[at].Basis = before, basis
				if len(t.Splits) > 0 {
					entries[at].CategoryID = category
				}
			}
			before++
			g.Spent = append(slices.Clone(g.Spent), entries...)
			for _, entry := range entries {
				*g = g.RecordMove(moveOf(domain.GoalMoveSpent, t, entry.AccountID, entry.Amount, day))
			}
			s.changed[i], took = true, true
		}
		if left = rest; left.IsZero() {
			break
		}
	}
	return first, took, false, nil
}

// fundsUsed returns how many goals a purchase took from so far.
func (s *spender) fundsUsed(id string) int {
	used := 0
	for i := range s.goals {
		for _, e := range s.goals[i].Spent {
			if e.TransactionID == id && !e.Pending && !e.Amount.IsZero() {
				used = max(used, e.Fund+1)
			}
		}
	}
	return used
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
		if currency.NoRate(err) {
			unrated[have.Currency] = true
			return nil
		}
		if err != nil {
			return err
		}
		paid, err := left.Sub(rest)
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
		if paid.Currency == used.Currency {
			paid = money.Money{}
		}
		entries = append(entries, domain.GoalSpending{TransactionID: t.ID, AccountID: accountID, Amount: used, Paid: paid})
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
