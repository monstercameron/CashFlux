// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// warnDays is how far ahead a shortage is worth telling about.
const warnDays = 30

// ConcernKind says what needs attention.
type ConcernKind string

// The kinds of concerns, worst first. The comments say which fields of Concern they fill.
const (
	// Overdrawn: an account is Amount below zero.
	Overdrawn ConcernKind = "overdrawn"
	// OverLimit: a card is Amount over its Limit.
	OverLimit ConcernKind = "overLimit"
	// WillRunShort: a cash account is expected to be Amount below zero at the end of Day. Cause is
	// the largest payment of that day, if it has a name.
	WillRunShort ConcernKind = "willRunShort"
	// OtherCurrency: Count entries on the account are in the currencies of Missing, which are not its own, and its
	// balance leaves them out. SeparateCurrencies settles it.
	OtherCurrency ConcernKind = "otherCurrency"
	// NoRate: Count accounts are not counted, because the currencies in Missing have no exchange
	// rate. It is about no single account.
	NoRate ConcernKind = "noRate"
	// Overbooked: goals have set aside Amount in an account that holds only Balance. Transfers that wait
	// are not in it.
	Overbooked ConcernKind = "overbooked"
	// Unfinished: comparing the account with its statement of Day was started and not finished.
	// Day is zero when it was not filled in.
	Unfinished ConcernKind = "unfinished"
	// Spare: a rule suggests to move Amount out of the account.
	Spare ConcernKind = "spare"
)

var concernOrder = []ConcernKind{Overdrawn, OverLimit, WillRunShort, OtherCurrency, NoRate, Overbooked, Unfinished, Spare}

// NeedsMoney reports that money moved to the account settles the concern. It puts the balance in question, so the row
// of the account mentions it.
func (k ConcernKind) NeedsMoney() bool {
	return k == Overdrawn || k == OverLimit || k == WillRunShort
}

// isWork reports that a concern asks for nothing but work: to finish matching a statement, to move spare money, to add
// an exchange rate, to put entries into another account. Whoever may not edit is not told. Opening says which
// currencies have no rate, and the frame of the app names every entry that a balance leaves out.
func (k ConcernKind) isWork() bool {
	return k == OtherCurrency || k == NoRate || k == Unfinished || k == Spare
}

// toldTo leaves out what is only work for others.
func toldTo(concerns []Concern, canEdit bool) []Concern {
	return slices.DeleteFunc(concerns, func(c Concern) bool { return !canEdit && c.Kind.isWork() })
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

// BelowZero reports that the account of Overbooked holds less than nothing, so that no amount can be said to be there.
func (c Concern) BelowZero() bool { return c.Balance.IsNegative() }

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
		amount := c.Amount
		if c.Kind == Overbooked { // what is missing there, as on Goals
			amount = goalplan.Room{Balance: c.Balance, Aside: c.Amount}.Over()
		}
		converted, _ := b.inBase(amount)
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
		overdraft, below := accountkind.Overdrawn(account, balance)
		excess, over := accountkind.OverLimit(account, balance, b.today)
		switch {
		case below:
			add(Concern{Kind: Overdrawn, Amount: overdraft})
		case over:
			add(Concern{Kind: OverLimit, Amount: excess, Limit: account.CreditLimit})
		case transfer.CanSend(account):
			if short, ok, err := b.runsShort(account); err != nil {
				return nil, err
			} else if ok {
				add(short)
			}
		}
		if room, ok := b.room(account); ok && !account.IsLiability() && room.Over().IsPositive() {
			add(Concern{Kind: Overbooked, Amount: room.Aside, Balance: balance})
		}
	}
	if c, ok := b.strays[account.ID]; ok {
		out = append(out, c)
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

// straying finds the entries that the balance of their account leaves out, by account.
func straying(accounts map[string]domain.Account, transactions []domain.Transaction) map[string]Concern {
	out := map[string]Concern{}
	for i := range transactions {
		t := &transactions[i]
		if account, ok := accounts[t.AccountID]; ok && strays(t, account) {
			c := out[account.ID]
			c.Kind, c.AccountID, c.Account, c.Count = OtherCurrency, account.ID, account.Name, c.Count+1
			if !slices.Contains(c.Missing, t.Amount.Currency) {
				c.Missing = append(c.Missing, t.Amount.Currency)
				slices.Sort(c.Missing)
			}
			out[account.ID] = c
		}
	}
	return out
}

// room is what goals have set aside in an account and what it holds, as Goals says it. dues.Held is another
// amount: spare money has to leave alone what is still to come too. It is false when it is not known.
func (b *books) room(account domain.Account) (goalplan.Room, bool) {
	if b.cachedRooms != nil {
		room, ok := b.cachedRooms[account.ID]
		return room, ok
	}
	balance, ok := b.stored[account.ID]
	if !ok {
		return goalplan.Room{}, false
	}
	room, err := goalplan.NewRoom(account, balance, money.Zero(account.Currency), b.goals, b.rates)
	return room, err == nil
}

// withoutRate is about the accounts whose amount cannot be converted and is missing in the totals.
func (b *books) withoutRate(list []domain.Account) Concern {
	out := Concern{Kind: NoRate}
	for _, account := range list {
		if !accountkind.Counts(account) {
			continue
		}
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

// ahead plays what is known to move an account in the coming days. It is false when nothing is known,
// or when the balance grows beyond counting.
func (b *books) ahead(account domain.Account, days int) (dues.Forecast, bool, error) {
	expected, known, err := b.dues.AccountForecast(account.ID, b.today.AddDate(0, 0, days))
	if errors.Is(err, money.ErrOverflow) {
		return dues.Forecast{}, false, nil
	}
	return expected, known, err
}

// runsShort says when an account is expected to go below zero for the first time.
func (b *books) runsShort(account domain.Account) (Concern, bool, error) {
	if b.cachedShort != nil {
		c, ok := b.cachedShort[account.ID]
		return c, ok, nil
	}
	short, ok, err := b.dues.RunsShort(account.ID, b.today.AddDate(0, 0, warnDays))
	return Concern{Kind: WillRunShort, Amount: short.Amount, Day: short.Day, Cause: short.Cause}, ok, err
}
