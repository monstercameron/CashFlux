// SPDX-License-Identifier: MIT

package transferpair

import (
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// WithOtherSides returns ids and, for each transfer among them, the id of the row that books the same
// movement in the other account. Nothing is listed twice.
//
// A row that names a transfer group only ever goes with that group, whatever else looks like it. Rows
// from before groups existed go together when they lie on the same day and move the same amount the
// other way between the same two accounts. Amounts in two currencies are compared in the base
// currency, when both have a rate.
func WithOtherSides(all []domain.Transaction, ids []string, rates currency.Rates, accounts ...domain.Account) []string {
	index := NewSides(all, rates, accounts...)
	asked := make(map[string]bool, len(ids))
	for _, id := range ids {
		asked[id] = true
	}
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if other, ok := index.find(id, seen, asked); ok {
			seen[other] = true
			out = append(out, other)
		}
	}
	return out
}

// OtherSide returns the row that books the same transfer as t in the other account.
func OtherSide(t domain.Transaction, all []domain.Transaction, rates currency.Rates, accounts ...domain.Account) (domain.Transaction, bool) {
	index := NewSides(all, rates, accounts...)
	index.extra = map[string]domain.Transaction{t.ID: t}
	return index.Of(t.ID)
}

// Sides finds the other side of any transfer without going through all rows for each. WithOtherSides
// and OtherSide say what belongs together.
type Sides struct {
	rates    currency.Rates
	accounts []domain.Account
	all      []domain.Transaction
	byID     map[string]int
	extra    map[string]domain.Transaction
	grouped  map[groupedSide]string
	alike    map[alikeSide][]string
}

// Clone returns a copy whose internal maps and slices are detached from the receiver.
func (s Sides) Clone() Sides {
	var alike map[alikeSide][]string
	if s.alike != nil {
		alike = make(map[alikeSide][]string, len(s.alike))
		for k, v := range s.alike {
			alike[k] = slices.Clone(v)
		}
	}
	return Sides{
		rates:    s.rates,
		accounts: slices.Clone(s.accounts),
		all:      slices.Clone(s.all),
		byID:     maps.Clone(s.byID),
		extra:    maps.Clone(s.extra),
		grouped:  maps.Clone(s.grouped),
		alike:    alike,
	}
}

// groupedSide is one side of a transfer whose rows name their group.
type groupedSide struct{ group, account, other string }

// alikeSide is what tells the sides of a transfer without a group.
type alikeSide struct {
	account, other string
	day            int64
	amount         money.Money
	out            bool
}

// NewSides returns the Sides of a household's transactions.
func NewSides(all []domain.Transaction, rates currency.Rates, accounts ...domain.Account) Sides {
	return sidesOf(all, func(*domain.Transaction) bool { return true }, rates, accounts)
}

// NewSidesFor returns Sides that know the other side of some transfers only. It looks at every row, but keeps none that
// cannot be such a side: that one lies between the same two accounts, in the same group or at the same time.
func NewSidesFor(some, all []domain.Transaction, rates currency.Rates, accounts ...domain.Account) Sides {
	type link struct {
		a, b, group string
		day         int64
	}
	of := func(t *domain.Transaction) link {
		l := link{a: min(t.AccountID, t.TransferAccountID), b: max(t.AccountID, t.TransferAccountID), group: t.TransferGroupID}
		if l.group == "" {
			l.day = t.Date.UnixNano()
		}
		return l
	}
	links := make(map[link]bool, len(some))
	for i := range some {
		links[of(&some[i])] = true
	}
	return sidesOf(all, func(t *domain.Transaction) bool { return links[of(t)] }, rates, accounts)
}

// sidesOf returns the Sides of the transfers that are wanted.
func sidesOf(all []domain.Transaction, wanted func(t *domain.Transaction) bool, rates currency.Rates, accounts []domain.Account) Sides {
	s := Sides{rates: rates, accounts: accounts, all: all, byID: map[string]int{},
		grouped: map[groupedSide]string{}, alike: map[alikeSide][]string{}}
	for i := range all {
		t := &all[i]
		if !t.IsTransfer() || !wanted(t) {
			continue
		}
		s.byID[t.ID] = i
		if t.TransferGroupID != "" {
			s.grouped[groupedSide{t.TransferGroupID, t.AccountID, t.TransferAccountID}] = t.ID
		} else if side, ok := s.side(t); ok {
			s.alike[side] = append(s.alike[side], t.ID)
		}
	}
	return s
}

func (s Sides) lookup(id string) (domain.Transaction, bool) {
	if s.extra != nil {
		if t, ok := s.extra[id]; ok {
			return t, true
		}
	}
	if i, ok := s.byID[id]; ok {
		return s.all[i], true
	}
	return domain.Transaction{}, false
}

// knows reports whether there is a row with this id to look up.
func (s Sides) knows(id string) bool {
	_, given := s.extra[id]
	_, found := s.byID[id]
	return given || found
}

// Of returns the row that books the same transfer as the given one in the other account.
func (s Sides) Of(id string) (domain.Transaction, bool) {
	if !s.knows(id) {
		return domain.Transaction{}, false // as nearly every transaction, which is no transfer
	}
	other, ok := s.find(id, map[string]bool{id: true}, nil)
	if !ok {
		return domain.Transaction{}, false
	}
	return s.lookup(other)
}

// find returns the other side of a row that is not in seen yet. When several fit, one that was asked
// for comes first: of two equal transfers on one day, a person who picked both sides of one keeps
// the other.
func (s Sides) find(id string, seen, asked map[string]bool) (string, bool) {
	t, ok := s.lookup(id)
	if !ok || !t.IsTransfer() {
		return "", false
	}
	if t.TransferGroupID != "" {
		other, ok := s.grouped[groupedSide{t.TransferGroupID, t.TransferAccountID, t.AccountID}]
		return other, ok && !seen[other]
	}
	side, ok := s.side(&t)
	if !ok {
		return "", false
	}
	side.account, side.other, side.out = side.other, side.account, !side.out
	first := ""
	for _, other := range s.alike[side] {
		if seen[other] {
			continue
		}
		if asked[other] {
			return other, true
		}
		if first == "" {
			first = other
		}
	}
	return first, first != ""
}

func (s Sides) side(t *domain.Transaction) (alikeSide, bool) {
	amount, err := t.Amount.AbsChecked()
	if err != nil || t.TransferAccountID == "" {
		return alikeSide{}, false
	}
	if s.rates.Base != "" {
		if converted, err := s.rates.Convert(amount, s.rates.Base); err == nil {
			amount = converted
		}
	}
	return alikeSide{account: t.AccountID, other: t.TransferAccountID, day: t.Date.UnixNano(), amount: amount,
		out: !isIncoming(t, s.accounts)}, true
}
