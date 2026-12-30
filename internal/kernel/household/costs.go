// SPDX-License-Identifier: MIT

package household

import (
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settle"
)

const (
	longestWhat = 200
	mostParts   = 1000
)

// costForm returns the form of a cost, or of a new one when saved is nil.
func (f *facts) costForm(saved *domain.SharedExpense, stamp kernel.Stamp, actorID string) (CostForm, error) {
	out := CostForm{}
	codes := f.currencies()
	accounts, err := kernel.List(f.r, kernel.Accounts)
	if err != nil {
		return CostForm{}, err
	}
	for _, account := range accounts {
		codes = append(codes, code(account.Currency))
	}
	codes = slices.DeleteFunc(append(codes, f.base), func(c string) bool { return c == "" })
	out.Currencies = f.ordered(codes)
	for _, m := range f.people {
		out.People = append(out.People, Who{ID: m.ID, Name: m.Name})
	}
	if saved == nil {
		out.Edit.Currency, out.Edit.How = f.base, Equally
		if out.Edit.PayerID = actorID; !f.has(actorID) {
			out.Edit.PayerID = f.defaultID
		}
		for _, m := range f.people {
			out.Edit.SharedBy = append(out.Edit.SharedBy, m.ID)
		}
		return out, nil
	}
	d := f.cost(*saved)
	if d.unclear {
		return CostForm{}, kernel.ErrNotFound
	}
	for _, id := range f.peopleOf(d) {
		if !f.has(id) {
			out.People = append(out.People, f.who(id))
		}
	}
	draft := CostDraft{ID: d.ID, Amount: &d.Amount, Currency: d.Amount.Currency, PayerID: d.From.ID, Day: d.Day, What: d.What, TransactionID: saved.TransactionID}
	for _, part := range f.everyones(d) {
		draft.SharedBy = append(draft.SharedBy, part.Who.ID)
	}
	draft.How = divided(*saved, d)
	if draft.How == ByParts {
		draft.Parts = map[string]*int{}
		for id, n := range saved.Parts {
			draft.Parts[id] = &n
		}
	}
	out.AsSaved = draft.How == AsSaved
	out.Edit = CostEdit{CostDraft: draft, Stamp: stamp}
	return out, nil
}

// peopleOf returns everybody in a cost, in the order of its form.
func (f *facts) peopleOf(d deal) []string {
	ids := []string{d.From.ID}
	for _, part := range d.parts {
		ids = append(ids, part.Person)
	}
	slices.SortFunc(ids, f.byPlace)
	return slices.Compact(ids)
}

// divided says how a saved cost was divided. The numbers of parts count only as long as they explain
// the saved amounts: another version may have changed one and not the other.
func divided(saved domain.SharedExpense, d deal) Division {
	if len(saved.Parts) > 0 {
		if explains(saved.Parts, d) {
			return ByParts
		}
		return AsSaved
	}
	least, most := d.parts[0].Amount, d.parts[0].Amount
	for _, part := range d.parts {
		least, most = min(least, part.Amount), max(most, part.Amount)
	}
	if most-least <= 1 {
		return Equally
	}
	return AsSaved
}

// explains reports whether every saved amount is the exact share of its parts, rounded either way.
func explains(parts map[string]int, d deal) bool {
	var whole int64
	for _, n := range parts {
		if n < 0 || n > mostParts {
			return false
		}
		whole += int64(n)
	}
	if whole == 0 || len(parts) != len(d.parts) {
		return false
	}
	for _, part := range d.parts {
		n, ok := parts[part.Person]
		if !ok {
			return false
		}
		low, err := money.MulDiv(d.Amount.Amount, int64(n), whole, money.RoundTowardZero)
		if err != nil || part.Amount < low || part.Amount > low+1 || n == 0 && part.Amount != 0 {
			return false
		}
	}
	return true
}

// checked is a draft that can be saved.
type checked struct {
	amount money.Money
	payer  string
	// people share the cost, in the order of the form, and amounts are their parts.
	people        []string
	amounts       []int64
	parts         map[string]int
	day           time.Time
	what          string
	transactionID string
}

// check looks at a draft. before is the cost as it was, or nil for a new one.
func (f *facts) check(draft CostDraft, before *domain.SharedExpense) (checked, error) {
	var problems kernel.Problems
	var old deal
	was := map[string]bool{}
	if before != nil {
		if old = f.cost(*before); old.unclear {
			return checked{}, kernel.ErrNotFound
		}
		for _, id := range f.peopleOf(old) {
			was[id] = true
		}
	}
	known := func(id string) bool { return f.has(id) || was[id] }
	out := checked{payer: draft.PayerID, day: dateutil.DayStart(draft.Day), what: strings.TrimSpace(draft.What), transactionID: strings.TrimSpace(draft.TransactionID)}
	if err := f.checkTransaction(&out, draft.ID, before, &problems); err != nil {
		return checked{}, err
	}
	form, err := f.costForm(nil, "", "")
	if err != nil {
		return checked{}, err
	}
	currency := code(draft.Currency)
	switch {
	case draft.Amount == nil || !draft.Amount.IsPositive():
		problems.Add("amount", ProblemAmount)
	case draft.Amount.ExceedsMax():
		problems.Add("amount", ProblemTooLarge)
	case code(draft.Amount.Currency) != currency:
		problems.Add("currency", ProblemCurrency)
	}
	if !slices.Contains(form.Currencies, currency) {
		problems.Add("currency", ProblemCurrency)
	}
	switch {
	case draft.PayerID == "":
		problems.Add("payerId", ProblemPayer)
	case !known(draft.PayerID):
		problems.Add("payerId", ProblemPersonGone)
	}
	out.people = slices.Clone(draft.SharedBy)
	slices.SortFunc(out.people, f.byPlace)
	out.people = slices.Compact(out.people)
	switch {
	case len(out.people) == 0:
		problems.Add("sharedBy", ProblemSharedBy)
	case slices.ContainsFunc(out.people, func(id string) bool { return !known(id) }):
		problems.Add("sharedBy", ProblemPersonGone)
	}
	if draft.Day.IsZero() {
		out.day = f.today
	} else if out.day.After(f.today) {
		problems.Add("day", ProblemFutureDay)
	}
	if utf8.RuneCountInString(out.what) > longestWhat {
		problems.Add("what", ProblemLong, longestWhat)
	}
	weights := f.weights(&out, draft, &problems)
	if err := problems.Err(); err != nil {
		return checked{}, err
	}
	out.amount = money.New(draft.Amount.Amount, currency)
	if err := out.divide(draft.How, weights, before, old, &problems); err != nil {
		return checked{}, err
	}
	bears := false
	for i, amount := range out.amounts {
		bears = bears || amount > 0 && out.people[i] != out.payer
	}
	if problems.Err() == nil && !bears {
		if slices.ContainsFunc(out.people, func(id string) bool { return id != out.payer }) {
			problems.Add("amount", ProblemSplitTooSmall)
		} else {
			problems.Add("sharedBy", ProblemOnlyPayer)
		}
	}
	return out, problems.Err()
}

func (f *facts) checkTransaction(out *checked, draftID string, before *domain.SharedExpense, problems *kernel.Problems) error {
	if before != nil {
		out.transactionID = before.TransactionID
		return nil
	}
	if out.transactionID == "" {
		return nil
	}
	_, ok, err := kernel.Get(f.r, kernel.Transactions, out.transactionID)
	switch {
	case err != nil:
		return err
	case !ok:
		problems.Add("transactionId", ProblemTransactionGone)
	case f.alreadySplit(out.transactionID, draftID):
		problems.Add("transactionId", ProblemAlreadySplit)
	}
	return nil
}

// weights returns how many parts everybody has, and keeps them for a cost that is divided by parts.
func (f *facts) weights(c *checked, draft CostDraft, problems *kernel.Problems) []int64 {
	weights := make([]int64, len(c.people))
	for i := range weights {
		weights[i] = 1
	}
	if draft.How != ByParts {
		if draft.How != Equally && draft.How != AsSaved {
			problems.Add("how", ProblemDivision)
		}
		return weights
	}
	c.parts = map[string]int{}
	whole, fine := int64(0), true
	for i, id := range c.people {
		if n := draft.Parts[id]; n != nil {
			if *n < 0 || *n > mostParts {
				problems.Add("parts."+id, ProblemPartsRange)
				fine = false
			}
			weights[i] = int64(*n)
		}
		c.parts[id] = int(weights[i])
		whole += weights[i]
	}
	if fine && whole == 0 && len(c.people) > 0 {
		problems.Add("parts."+c.people[0], ProblemPartsNone)
	}
	return weights
}

// divide gives everyone their part. A cost that is divided as before keeps the parts it was saved
// with: they may come from an order of people that is no longer the same.
func (c *checked) divide(how Division, weights []int64, before *domain.SharedExpense, old deal, problems *kernel.Problems) error {
	same := before != nil && old.Amount == c.amount && len(old.parts) == len(c.people)
	saved := make([]int64, len(c.people))
	for i, id := range c.people {
		at := slices.IndexFunc(old.parts, func(p settle.Part) bool { return p.Person == id })
		if at < 0 {
			same = false
			break
		}
		saved[i] = old.parts[at].Amount
	}
	if same && divided(*before, old) == how && maps.Equal(c.parts, before.Parts) || same && how == AsSaved && divided(*before, old) == AsSaved {
		c.amounts = saved
		if how == AsSaved {
			c.parts = before.Parts
		}
		return nil
	}
	if how == AsSaved {
		problems.Add("how", ProblemDivision)
		return nil
	}
	var err error
	c.amounts, err = money.Allocate(c.amount.Amount, weights)
	return err
}

// record puts a draft into a cost, which keeps what a draft does not hold.
func (c checked) record(into domain.SharedExpense) domain.SharedExpense {
	into.Desc, into.Date, into.PayerID, into.Parts, into.TransactionID = c.what, c.day, c.payer, c.parts, c.transactionID
	into.Shares = make([]domain.SharedExpenseShare, len(c.people))
	for i, id := range c.people {
		into.Shares[i] = domain.SharedExpenseShare{MemberID: id, Amount: money.New(c.amounts[i], c.amount.Currency)}
	}
	return into
}

func (f *facts) alreadySplit(transactionID, ignoreID string) bool {
	return slices.ContainsFunc(f.deals, func(d deal) bool {
		return d.Kind == Cost && d.transactionID == transactionID && d.ID != ignoreID
	})
}

func (f *facts) partsOfDraft(draft CostDraft) ([]Part, error) {
	var before *domain.SharedExpense
	saved, ok, err := kernel.Get(f.r, kernel.SharedExpenses, draft.ID)
	if err != nil {
		return nil, err
	}
	if ok {
		before = &saved
	}
	c, err := f.check(draft, before)
	if err != nil {
		return nil, err
	}
	out := make([]Part, len(c.people))
	for i, id := range c.people {
		out[i] = Part{Who: f.who(id), Amount: money.New(c.amounts[i], c.amount.Currency)}
	}
	return out, nil
}

// pay turns a debt that was paid into a payment.
func (f *facts) pay(tx *kernel.Tx, p PaymentDraft) error {
	s, err := f.settle()
	if err != nil {
		return err
	}
	var problems kernel.Problems
	at := slices.IndexFunc(s.debts, func(d Debt) bool { return d.ID == p.DebtID })
	if at < 0 {
		_, paid, err := kernel.Get(tx, kernel.Settlements, paymentID(p.DebtID))
		if err != nil {
			return err
		}
		if paid {
			problems.Add("debtId", ProblemPaid)
		} else {
			problems.Add("debtId", ProblemDebtChanged)
		}
		return problems.Err()
	}
	debt, amount, day := s.debts[at], s.debts[at].Amount, f.today
	if p.Amount != nil {
		amount = money.New(p.Amount.Amount, code(p.Amount.Currency))
		switch {
		case !amount.IsPositive():
			problems.Add("amount", ProblemAmount)
		case amount.ExceedsMax():
			problems.Add("amount", ProblemTooLarge)
		case amount.Currency != debt.Amount.Currency:
			problems.Add("amount", ProblemCurrency)
		case amount.Amount > debt.Amount.Amount:
			problems.Add("amount", ProblemTooMuch, debt.Amount)
		}
	}
	if !p.Day.IsZero() {
		if day = dateutil.DayStart(p.Day); day.After(f.today) {
			problems.Add("day", ProblemFutureDay)
		}
	}
	if err := problems.Err(); err != nil {
		return err
	}
	return kernel.Create(tx, kernel.Settlements, domain.Settlement{
		ID: paymentID(debt.ID), FromID: debt.From.ID, ToID: debt.To.ID, Amount: amount, Date: day, CreatedAt: tx.Now(),
	})
}
