// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/acctproject"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

const (
	// warnDays is how far ahead a shortage is worth telling about.
	warnDays = 30
	// expectDays is how far ahead the balance of an account is worked out.
	expectDays = 90
)

// ConcernKind says what needs attention.
type ConcernKind string

// The kinds of concerns, worst first. The comments say which fields of Concern they fill.
const (
	// Overdrawn: a cash account is Amount below zero.
	Overdrawn ConcernKind = "overdrawn"
	// OverLimit: a card is Amount over its Limit.
	OverLimit ConcernKind = "overLimit"
	// WillRunShort: a cash account is expected to be Amount below zero at the end of Day. Cause is
	// the largest payment of that day, if it has a name.
	WillRunShort ConcernKind = "willRunShort"
	// NoRate: Count accounts are not counted, because the currencies in Missing have no exchange
	// rate. It is about no single account.
	NoRate ConcernKind = "noRate"
	// Overbooked: Amount is set aside in an account that holds only Balance.
	Overbooked ConcernKind = "overbooked"
	// Unfinished: comparing the account with its statement of Day was started and not finished.
	// Day is zero when it was not filled in.
	Unfinished ConcernKind = "unfinished"
	// Spare: a rule suggests to move Amount out of the account.
	Spare ConcernKind = "spare"
)

var concernOrder = []ConcernKind{Overdrawn, OverLimit, WillRunShort, NoRate, Overbooked, Unfinished, Spare}

// aboutBalance reports whether a concern puts the balance of its account in question, so that the
// row of the account mentions it.
func (k ConcernKind) aboutBalance() bool {
	return k == Overdrawn || k == OverLimit || k == WillRunShort
}

// Concern is something about accounts that needs attention.
type Concern struct {
	Kind      ConcernKind
	AccountID string
	Account   string
	Cause     string
	Amount    money.Money
	Limit     money.Money
	Balance   money.Money
	Day       time.Time
	Count     int
	Missing   []string
}

// concerns are what needs attention in some of the accounts in use: by kind, the largest amounts
// first.
func (b *books) concerns(list []domain.Account) ([]Concern, error) {
	var out []Concern
	for _, account := range list {
		found, err := b.concernsOf(account)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	if c := b.withoutRate(list); c.Count > 0 {
		out = append(out, c)
	}
	size := func(c Concern) int64 {
		converted, _ := b.inBase(c.Amount)
		return converted.Amount
	}
	slices.SortStableFunc(out, func(x, y Concern) int {
		return cmp.Or(cmp.Compare(slices.Index(concernOrder, x.Kind), slices.Index(concernOrder, y.Kind)), cmp.Compare(size(y), size(x)))
	})
	return out, nil
}

func (b *books) concernsOf(account domain.Account) ([]Concern, error) {
	var out []Concern
	add := func(c Concern) {
		c.AccountID, c.Account = account.ID, account.Name
		out = append(out, c)
	}
	if balance, ok := b.stated(account); ok {
		cash := transfer.CanSend(account)
		limit := account.CreditLimit
		switch {
		case cash && balance.IsNegative():
			add(Concern{Kind: Overdrawn, Amount: balance.Neg()})
		case accountkind.Of(account, b.today) == accountkind.Cards && limit.IsPositive() && limit.Currency == account.Currency && -balance.Amount > limit.Amount:
			add(Concern{Kind: OverLimit, Amount: money.New(-balance.Amount-limit.Amount, account.Currency), Limit: limit})
		case cash:
			if short, ok := b.runsShort(account); ok {
				add(short)
			}
		}
		// An amount set aside that cannot be worked out has its own message on the page of goals.
		if held, problem := b.of(account); problem == nil && !account.IsLiability() && held.reserved > max(0, held.balance) {
			add(Concern{Kind: Overbooked, Amount: money.New(held.reserved, account.Currency), Balance: balance})
		}
	}
	match, started, err := unfinished(b.r, account)
	if err != nil {
		return nil, err
	}
	if started {
		add(Concern{Kind: Unfinished, Day: match.Statement.Day})
	}
	for _, suggestion := range b.sweeps.Suggestions {
		if suggestion.FromAccountID == account.ID {
			add(Concern{Kind: Spare, Amount: suggestion.Amount})
		}
	}
	return out, nil
}

// withoutRate is about the accounts whose amount cannot be converted.
func (b *books) withoutRate(list []domain.Account) Concern {
	out := Concern{Kind: NoRate}
	for _, account := range list {
		amount, ok := b.stated(account)
		if !ok || amount.IsZero() {
			continue
		}
		if _, ok := b.inBase(amount); !ok {
			out.Count++
			out.Missing = append(out.Missing, amount.Currency)
		}
	}
	slices.Sort(out.Missing)
	out.Missing = slices.Compact(out.Missing)
	return out
}

// runsShort says when an account is expected to go below zero for the first time.
func (b *books) runsShort(account domain.Account) (Concern, bool) {
	expected, ok := b.expected(account, warnDays)
	if !ok {
		return Concern{}, false
	}
	day, short, err := expected.FirstNegative(b.today)
	if err != nil || !short {
		return Concern{}, false
	}
	closing := expected.Start
	for _, d := range expected.Drivers {
		if !d.Date.After(day) {
			closing += d.Amount
		}
	}
	return Concern{Kind: WillRunShort, Amount: money.New(-closing, account.Currency), Day: day, Cause: largestPayment(expected, day)}, true
}

// largestPayment names the largest amount that leaves on a day.
func largestPayment(expected acctproject.Projection, day time.Time) string {
	cause, most := "", int64(0)
	for _, d := range expected.Drivers {
		if d.Date.Equal(day) && d.Amount < most {
			cause, most = d.Label, d.Amount
		}
	}
	return cause
}

// expected works out the balance of the coming days from what repeats on the account and from the
// transactions that are booked for later. It is false when nothing is known about them.
func (b *books) expected(account domain.Account, days int) (acctproject.Projection, bool) {
	stored, ok := b.stored[account.ID]
	if !ok {
		return acctproject.Projection{}, false
	}
	known, err := b.planned.ProjectFor(account, stored, b.today, days)
	if err != nil {
		return acctproject.Projection{}, false
	}
	drivers := slices.Clone(known.Drivers)
	for _, t := range b.transactions {
		if t.AccountID == account.ID && t.Date.After(b.today) {
			drivers = append(drivers, acctproject.Driver{Label: t.Desc, Date: t.Date, Amount: b.read(account, t.Amount.Amount)})
		}
	}
	all, err := acctproject.Project(known.Start, b.today, drivers, days)
	return all, err == nil && all.Known()
}
