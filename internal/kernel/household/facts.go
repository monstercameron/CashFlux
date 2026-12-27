// SPDX-License-Identifier: MIT

package household

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/memberrole"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settle"
)

// leftKey is where the name of somebody who left is kept, so that old costs can still say it.
const leftKey = "cashflux:household:left:"

// facts are the people and what they have laid out for each other.
type facts struct {
	r     kernel.Reader
	today time.Time
	rates currency.Rates
	base  string
	zero  money.Money
	// people are in the order of the page.
	people    []domain.Member
	place     map[string]int
	roles     map[string]domain.MemberRole
	defaultID string
	// left holds the names of people in deals who are not in the household.
	left map[string]string
	// deals are the costs and payments, newest first.
	deals []deal
	// accounts, txns and links are read once per request so worths, counting, and details share them.
	accts     []domain.Account
	acctsRead bool
	acctsByID map[string]domain.Account
	txns      []domain.Transaction
	txnsRead  bool
	links     []domain.TxnLink
	linksRead bool
	// book is that of counting. It holds entries in [bookFrom, bookTo] when non-zero, otherwise all.
	book     *lookback.Book
	bookFrom time.Time
	bookTo   time.Time
}

// deal is a cost or a payment as it is saved.
type deal struct {
	Entry
	transactionID string
	created       time.Time
	// parts are what everyone bears, one for each person. A deal that is unclear has none.
	parts   []settle.Part
	unclear bool
}

func read(r kernel.Reader, today time.Time) (*facts, error) {
	f := &facts{r: r, today: today}
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	f.rates = kernelread.Rates(settings)
	f.base, f.zero = code(settings.BaseCurrency), money.Zero(settings.BaseCurrency)
	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return nil, err
	}
	f.setPeople(members)
	return f, f.readDeals()
}

func (f *facts) setPeople(members []domain.Member) {
	f.people, f.roles, f.defaultID = memberrole.Ordered(members), memberrole.Roles(members), memberrole.Default(members)
	f.place = make(map[string]int, len(f.people))
	for i, m := range f.people {
		f.place[m.ID] = i
	}
}

func (f *facts) accounts() ([]domain.Account, error) {
	if !f.acctsRead {
		var err error
		if f.accts, err = kernel.List(f.r, kernel.Accounts); err != nil {
			return nil, err
		}
		f.acctsRead = true
	}
	return f.accts, nil
}

func (f *facts) accountsByID() (map[string]domain.Account, error) {
	if f.acctsByID == nil {
		list, err := f.accounts()
		if err != nil {
			return nil, err
		}
		f.acctsByID = make(map[string]domain.Account, len(list))
		for _, a := range list {
			f.acctsByID[a.ID] = a
		}
	}
	return f.acctsByID, nil
}

func (f *facts) transactions() ([]domain.Transaction, error) {
	if !f.txnsRead {
		var err error
		if f.txns, err = kernel.List(f.r, kernel.Transactions); err != nil {
			return nil, err
		}
		f.txnsRead = true
	}
	return f.txns, nil
}

func (f *facts) txnLinks() ([]domain.TxnLink, error) {
	if !f.linksRead {
		var err error
		if f.links, err = kernel.List(f.r, kernel.TxnLinks); err != nil {
			return nil, err
		}
		f.linksRead = true
	}
	return f.links, nil
}

func (f *facts) has(personID string) bool { _, ok := f.place[personID]; return ok }

func (f *facts) readDeals() error {
	costs, err := kernel.List(f.r, kernel.SharedExpenses)
	if err != nil {
		return err
	}
	payments, err := kernel.List(f.r, kernel.Settlements)
	if err != nil {
		return err
	}
	if f.left, err = f.namesOfLeft(costs, payments); err != nil {
		return err
	}
	f.deals = make([]deal, 0, len(costs)+len(payments))
	for _, cost := range costs {
		f.deals = append(f.deals, f.cost(cost))
	}
	for _, payment := range payments {
		f.deals = append(f.deals, f.payment(payment))
	}
	slices.SortStableFunc(f.deals, func(a, b deal) int {
		return cmp.Or(b.Day.Compare(a.Day), b.created.Compare(a.created), cmp.Compare(a.ID, b.ID))
	})
	return nil
}

// namesOfLeft reads the names of everybody who is in a deal and not in the household.
func (f *facts) namesOfLeft(costs []domain.SharedExpense, payments []domain.Settlement) (map[string]string, error) {
	var ids []string
	for _, cost := range costs {
		ids = append(ids, cost.PayerID)
		for _, share := range cost.Shares {
			ids = append(ids, share.MemberID)
		}
	}
	for _, payment := range payments {
		ids = append(ids, payment.FromID, payment.ToID)
	}
	out := map[string]string{}
	for _, id := range ids {
		if _, known := out[id]; known || f.has(id) {
			continue
		}
		name, _, err := kernel.Value(f.r, kernel.Values, leftKey+id)
		if err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, nil
}

func (f *facts) who(personID string) Who {
	if i, ok := f.place[personID]; ok {
		return Who{ID: personID, Name: f.people[i].Name}
	}
	return Who{ID: personID, Name: f.left[personID], Left: true}
}

// byPlace orders people as on the page, and those who left after them by name.
func (f *facts) byPlace(a, b string) int {
	at := func(id string) int {
		if i, ok := f.place[id]; ok {
			return i
		}
		return len(f.people)
	}
	return cmp.Or(cmp.Compare(at(a), at(b)), cmp.Compare(f.left[a], f.left[b]), cmp.Compare(a, b))
}

func (f *facts) cost(c domain.SharedExpense) deal {
	out := deal{transactionID: c.TransactionID, created: c.CreatedAt, Entry: Entry{ID: c.ID, Kind: Cost, Day: dateutil.DayStart(c.Date), From: f.who(c.PayerID), What: c.Desc}}
	if c.Date.IsZero() {
		out.Day = time.Time{}
	}
	parts, total, ok := partsOf(c.Shares)
	if !ok || c.PayerID == "" {
		out.unclear = true
		return out
	}
	out.parts, out.Amount = parts, total
	return out
}

func (f *facts) payment(p domain.Settlement) deal {
	out := deal{created: p.CreatedAt, Entry: Entry{ID: p.ID, Kind: Payment, Day: dateutil.DayStart(p.Date), From: f.who(p.FromID), To: f.who(p.ToID)}}
	if p.Date.IsZero() {
		out.Day = time.Time{}
	}
	currency := code(p.Amount.Currency)
	if p.FromID == "" || p.ToID == "" || p.FromID == p.ToID || currency == "" || !p.Amount.IsPositive() {
		out.unclear = true
		return out
	}
	out.Amount = money.New(p.Amount.Amount, currency)
	out.parts = []settle.Part{{Person: p.ToID, Amount: p.Amount.Amount}}
	return out
}

// partsOf adds up the saved parts. It reports false when they make no sense: there is none, one is
// below zero or belongs to nobody, or they are in several currencies or too large.
func partsOf(shares []domain.SharedExpenseShare) ([]settle.Part, money.Money, bool) {
	var parts []settle.Part
	var total money.Money
	for i, share := range shares {
		currency := code(share.Amount.Currency)
		if i == 0 {
			total = money.Zero(currency)
		}
		if share.MemberID == "" || currency == "" || currency != total.Currency || share.Amount.IsNegative() {
			return nil, money.Money{}, false
		}
		sum, err := total.Add(money.New(share.Amount.Amount, currency))
		if err != nil {
			return nil, money.Money{}, false
		}
		total = sum
		at := slices.IndexFunc(parts, func(p settle.Part) bool { return p.Person == share.MemberID })
		if at < 0 {
			at, parts = len(parts), append(parts, settle.Part{Person: share.MemberID})
		}
		parts[at].Amount += share.Amount.Amount // Not above the total, which fits.
	}
	return parts, total, len(parts) > 0
}

// code is a currency code as it is compared: older versions kept what was typed.
func code(currency string) string { return strings.ToUpper(strings.TrimSpace(currency)) }

// unclear returns the deals nobody can add up.
func (f *facts) unclear() []Entry {
	var out []Entry
	for _, d := range f.deals {
		if d.unclear {
			out = append(out, d.Entry)
		}
	}
	return out
}

// currencies returns those of the costs and payments: the household's own first, the rest by code.
func (f *facts) currencies() []string {
	var out []string
	for _, d := range f.deals {
		if !d.unclear {
			out = append(out, d.Amount.Currency)
		}
	}
	return f.ordered(out)
}

func (f *facts) ordered(codes []string) []string {
	slices.SortFunc(codes, func(a, b string) int {
		switch {
		case a == b:
			return 0
		case a == f.base:
			return -1
		case b == f.base:
			return 1
		}
		return cmp.Compare(a, b)
	})
	return slices.Compact(codes)
}
