// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Household is what the payments of its debts are found in. It has the one answer to the question
// whether a payment day is done, so that the pages about debts and those about bills never disagree.
type Household struct {
	Accounts []domain.Account
	Items    []domain.Recurring
	// Rows returns the entries of an account and the expenses that were linked to its bill.
	Rows func(accountID string) []domain.Transaction
	// Stated returns the balance of an account at the end of today as a person reads it, and false
	// when it cannot be worked out.
	Stated func(account domain.Account) (int64, bool)
	// Refunds are the ids of the entries that somebody linked to a purchase as its refund.
	Refunds map[string]bool
	Today   time.Time
	// Now is this moment. Without it a balance was confirmed on the day that it has in UTC.
	Now time.Time
	// Dealt says whether somebody marked a due date, a transaction was matched to it, or the app has
	// booked it. It knows nothing about the payments that are found here.
	Dealt bills.Settled
	// TakenBack says whether somebody undid the booking of a due date of an item. The app does not book it
	// again (#779), so it is paid like one that it never books. Without it no booking was undone.
	TakenBack func(itemID string, due time.Time) (bool, error)
	// DealtOn returns the day on which a due date that is Dealt was paid, or else marked as paid, and zero
	// when it was skipped. Money that came in on that day belongs to it, also when it is late. Without it
	// nothing that came in late belongs to a due date that was marked.
	DealtOn func(billID string, due time.Time) (time.Time, error)
	// Rates compare a debt with a bill in another currency. Without a rate the smallest payment of the lender
	// is what the bill asks for.
	Rates currency.Rates
	cache *purchasesCache
}

type purchasesKey struct {
	accountID  string
	convention reconcile.Convention
}

type cachedMoves struct {
	moves []move
	first time.Time
}

type paymentsKey struct {
	accountID  string
	convention reconcile.Convention
	stated     int64
	known      bool
	hasDealt   bool
	knownFrom  time.Time
}

type purchasesCache struct {
	once     sync.Once
	payers   bills.Payers
	mu       sync.Mutex
	buys     map[purchasesKey]purchases
	moves    map[purchasesKey]cachedMoves
	payments map[paymentsKey]*Payments
	months   map[time.Time]Household // asIn, by the first day of the month
	asked    map[string]asked        // by the id of the debt
}

// Remembering returns a copy of h that caches normalized purchase lookups, computed payment moves,
// and Payments instances (with their cached once-per-cent assignments) per account and balance
// convention. Call it only when Refunds, Today, Dealt, and the slices returned by Rows will not
// change after the first Payments call.
func (h Household) Remembering() Household {
	h.cache = &purchasesCache{
		buys:     make(map[purchasesKey]purchases),
		moves:    make(map[purchasesKey]cachedMoves),
		payments: make(map[paymentsKey]*Payments),
		months:   make(map[time.Time]Household),
		asked:    make(map[string]asked),
	}
	return h
}

func (c *purchasesCache) bought(account domain.Account, convention reconcile.Convention, rows []domain.Transaction) purchases {
	key := purchasesKey{accountID: account.ID, convention: convention}
	c.mu.Lock()
	buys, ok := c.buys[key]
	c.mu.Unlock()
	if ok {
		return buys
	}
	built := bought(account, rows)
	c.mu.Lock()
	if existing, exists := c.buys[key]; exists {
		built = existing
	} else {
		c.buys[key] = built
	}
	c.mu.Unlock()
	return built
}

func (c *purchasesCache) movesOf(account domain.Account, convention reconcile.Convention, rows []domain.Transaction, refunds map[string]bool, today time.Time, rates currency.Rates) ([]move, time.Time) {
	key := purchasesKey{accountID: account.ID, convention: convention}
	c.mu.Lock()
	got, ok := c.moves[key]
	c.mu.Unlock()
	if ok {
		return got.moves, got.first
	}
	loadBuys := func(conv reconcile.Convention) purchases {
		return c.bought(account, conv, rows)
	}
	moves, first := buildMoves(account, rows, refunds, today, convention, loadBuys, rates)
	c.mu.Lock()
	if existing, exists := c.moves[key]; exists {
		got = existing
	} else {
		got = cachedMoves{moves: moves, first: first}
		c.moves[key] = got
	}
	c.mu.Unlock()
	return got.moves, got.first
}

// Payments returns the payments of a debt. What somebody marked as paid in Bills counts, for the bill
// of the debt itself and for the item that stands for it.
func (h Household) Payments(account domain.Account) (*Payments, error) {
	stated, known := h.Stated(account)
	convention := reconcile.ConventionFor(account)
	var knownFrom time.Time
	if item, ok := h.Item(account); ok && !item.NextDue.IsZero() {
		knownFrom = dateutil.CalendarDayUTC(item.NextDue)
	}
	if h.cache != nil {
		key := paymentsKey{
			accountID:  account.ID,
			convention: convention,
			stated:     stated,
			known:      known,
			hasDealt:   h.Dealt != nil,
			knownFrom:  knownFrom,
		}
		h.cache.mu.Lock()
		cached := h.cache.payments[key]
		h.cache.mu.Unlock()
		if cached != nil {
			return cached, nil
		}
	}
	var settled func(due time.Time) (bool, error)
	if h.Dealt != nil {
		settled = func(due time.Time) (bool, error) {
			return h.dealt(account, due)
		}
	}
	rows := h.Rows(account.ID)
	today := dateutil.CalendarDayUTC(h.Today)
	var loadMoves func(reconcile.Convention) ([]move, time.Time)
	if h.cache != nil {
		cache := h.cache
		loadMoves = func(convention reconcile.Convention) ([]move, time.Time) {
			return cache.movesOf(account, convention, rows, h.Refunds, today, h.Rates)
		}
	}
	p, err := newPaymentsCached(account, rows, h.Refunds, stated, known, h.Today, settled, nil, loadMoves, h.Rates)
	if err != nil {
		return nil, err
	}
	p.knownFrom = knownFrom
	if h.DealtOn != nil {
		p.dealtOn = func(due time.Time) (time.Time, error) { return h.dealtOn(account, due) }
	}
	p.names = h.booked(account, p.moves)
	if p.bill, err = h.billed(account, rows); err != nil {
		return nil, err
	}
	if h.cache == nil {
		return p, nil
	}
	key := paymentsKey{
		accountID:  account.ID,
		convention: convention,
		stated:     stated,
		known:      known,
		hasDealt:   h.Dealt != nil,
		knownFrom:  knownFrom,
	}
	h.cache.mu.Lock()
	if existing := h.cache.payments[key]; existing != nil {
		p = existing
	} else {
		h.cache.payments[key] = p
	}
	h.cache.mu.Unlock()
	return p, nil
}

func (h Household) dealt(account domain.Account, due time.Time) (bool, error) {
	if done, err := h.Dealt(account.ID, due); err != nil || done {
		return done, err
	}
	item, ok := h.ItemIn(account, due)
	if !ok {
		return false, nil
	}
	return h.Dealt(bills.RecurringBill(item.ID), inMonth(item, due))
}

// inMonth is the due date of a monthly item that is the one of its debt: that of the same month.
func inMonth(item domain.Recurring, due time.Time) time.Time {
	at := dateutil.CalendarDayUTC(item.NextDue)
	for months := Months(at, due); months != 0; months = Months(at, due) {
		next := item.DueAfter(at)
		if months < 0 {
			next = item.DueBefore(at)
		}
		if abs(Months(next, due)) >= abs(months) {
			return due // it does not come every month after all
		}
		at = next
	}
	return at
}

func abs(n int) int { return max(n, -n) }

// ofDebt is the payment day of a debt in the month of a day. An item that stands for the debt can be due
// on another day of it.
func ofDebt(account domain.Account, day time.Time) time.Time {
	return bills.NextDue(account.DueDayOfMonth, dateutil.MonthStart(dateutil.CalendarDayUTC(day)))
}

// Done reports whether nothing is left to pay for a due date of a debt. A payment that the app is going
// to book by itself is done when it is booked: an earlier one does not keep the app from booking it. Nothing is
// left either when the open bills before it pay the debt off (NothingLeft).
func (h Household) Done(account domain.Account, due time.Time) (bool, error) {
	if done, err := h.DoneApart(account, due); err != nil || done {
		return done, err
	}
	return h.NothingLeft(account.ID, due)
}

// DoneApart is Done without what the open bills before a due date pay: it is about what was paid until now.
func (h Household) DoneApart(account domain.Account, due time.Time) (bool, error) {
	if done, err := h.dealt(account, due); err != nil || done {
		return done, err
	}
	if books, err := h.booksItself(account, due); err != nil || books {
		return false, err
	}
	payments, err := h.Payments(account)
	if err != nil {
		return false, err
	}
	return payments.Done(due)
}

// Met reports whether a due date of a debt is Done or got at least the payment that is saved for it, which is
// all that the lender asks for.
func (h Household) Met(account domain.Account, due time.Time) (bool, error) {
	if done, err := h.Done(account, due); err != nil || done {
		return done, err
	}
	if books, err := h.booksItself(account, due); err != nil || books {
		return false, err
	}
	payments, err := h.Payments(account)
	if err != nil {
		return false, err
	}
	return payments.Met(due)
}

// booksItself reports whether the app is going to book a due date that is not dealt with.
func (h Household) booksItself(account domain.Account, due time.Time) (bool, error) {
	item, ok := h.ItemIn(account, due)
	if !ok || !item.Autopost || item.AccountID == "" {
		return false, nil
	}
	if due = inMonth(item, due); due.Before(dateutil.CalendarDayUTC(item.NextDue)) {
		return false, nil
	}
	if h.TakenBack == nil {
		return true, nil
	}
	back, err := h.TakenBack(item.ID, due)
	return !back, err
}

// Settled reports whether nothing is left to do about a due date of a bill, as Dealt does, and for the
// bill of a debt also whether its payment was found, or whether the debt is paid off by then (NothingLeft). It is
// a bills.Settled.
func (h Household) Settled(billID string, due time.Time) (bool, error) {
	if done, err := h.settledApart(billID, due); err != nil || done {
		return done, err
	}
	return h.NothingLeft(billID, due)
}

// settledApart is Settled without what the other bills of a debt pay.
func (h Household) settledApart(billID string, due time.Time) (bool, error) {
	if done, err := h.Dealt(billID, due); err != nil || done {
		return done, err
	}
	account, ok := h.DebtIn(billID, due)
	if !ok {
		return false, nil
	}
	return h.DoneApart(account, ofDebt(account, due))
}

// PaidWith returns the day of the last payment that was found for a due date of the bill of a debt. It is zero
// without one, and when somebody dealt with the due date otherwise.
func (h Household) PaidWith(billID string, due time.Time) (time.Time, error) {
	if done, err := h.Dealt(billID, due); err != nil || done {
		return time.Time{}, err
	}
	account, ok := h.DebtIn(billID, due)
	if !ok {
		return time.Time{}, nil
	}
	payments, err := h.Payments(account)
	if err != nil {
		return time.Time{}, err
	}
	return payments.lastPaid(ofDebt(account, due))
}

// Rest returns what is still to be paid of a bill that is not Settled. It is less than its amount when a
// part of the payment of a debt came in already, or when no more than that is owed: the open bills of a debt
// together ask for no more than what pays everything off, also those whose day has passed. It is a bills.Rest.
func (h Household) Rest(bill bills.Bill) (money.Money, error) {
	rest, err := h.restApart(bill)
	if err != nil {
		return rest, err
	}
	account, ok := h.owing(cmp.Or(bill.AnchorAccountID, bill.AccountID))
	if !ok {
		return rest, nil
	}
	return h.atMost(account, bill, rest)
}

// restApart is Rest without what the other bills of a debt pay and what is owed on it.
func (h Household) restApart(bill bills.Bill) (money.Money, error) {
	account, ok := h.DebtIn(cmp.Or(bill.AnchorAccountID, bill.AccountID), bill.Named())
	if !ok {
		return bill.Amount, nil
	}
	due := ofDebt(account, bill.Named())
	if books, err := h.booksItself(account, due); err != nil || books {
		return bill.Amount, err
	}
	payments, err := h.Payments(account)
	if err != nil {
		return money.Money{}, err
	}
	given, err := payments.given(due)
	if err != nil {
		return money.Money{}, err
	}
	rest := bill.Amount
	if paid := given.in(rest.Currency); paid > 0 && (rest.Currency == account.Currency || rest.Currency == given.code && !given.unknown) {
		rest.Amount = max(0, rest.Amount-paid)
	}
	return rest, nil
}

// asIn returns the household with the amounts and exchange rates of the month of a day: what stood for a payment
// then still does, whatever changed since.
func (h Household) asIn(day time.Time) Household {
	payers := h.payers()
	then := payers.In(day)
	if then.Same(payers) {
		return h
	}
	month := dateutil.MonthStart(dateutil.CalendarDayUTC(day))
	if h.cache != nil {
		h.cache.mu.Lock()
		defer h.cache.mu.Unlock()
		if out, ok := h.cache.months[month]; ok {
			return out
		}
	}
	out := h
	out.Accounts, out.Items = bills.AsIn(h.Accounts, h.Items, day)
	out.cache = &purchasesCache{payers: then}
	out.cache.once.Do(func() {})
	if h.cache != nil {
		h.cache.months[month] = out
	}
	return out
}

// PaidByItem reports whether items stand for the payment of a debt, so that it has none of its own.
func (h Household) PaidByItem(account domain.Account) bool {
	_, ok := h.Item(account)
	return ok || h.payers().Covered(account.ID)
}

// ItemIn is Item for the due date of a month.
func (h Household) ItemIn(account domain.Account, due time.Time) (domain.Recurring, bool) {
	then := h.asIn(due)
	if i := slices.IndexFunc(then.Accounts, func(other domain.Account) bool { return other.ID == account.ID }); i >= 0 {
		account = then.Accounts[i]
	}
	return then.Item(account)
}

// DebtIn is Debt for the due date of a month.
func (h Household) DebtIn(billID string, due time.Time) (domain.Account, bool) {
	account, ok := h.asIn(due).Debt(billID)
	if !ok {
		return account, false
	}
	return domain.AccountByID(h.Accounts, account.ID)
}

// Debt returns the debt that a bill is the payment of.
func (h Household) Debt(billID string) (domain.Account, bool) {
	id, repeats := bills.RecurringIDFromAccount(billID)
	for _, account := range h.Accounts {
		if !hasBill(account) {
			continue
		}
		if !repeats {
			if account.ID == billID {
				return account, true
			}
			continue
		}
		if item, ok := h.Item(account); ok && item.ID == id {
			return account, true
		}
	}
	return domain.Account{}, false
}

// Item returns the monthly item that stands for the payments of a debt: the one that pays it, or else one for
// the same amount on the same day, which Bills shows as one with it. When several debts and items are alike, the first item
// by id is that of the first debt by id, and so on, as in bills.DedupeObligations.
func (h Household) Item(account domain.Account) (domain.Recurring, bool) {
	if !hasBill(account) {
		return domain.Recurring{}, false
	}
	payers := h.payers()
	if payers.Covered(account.ID) {
		return payers.StandIn(account.ID)
	}
	// named returns the item that says that it pays a debt.
	named := func(debt *domain.Account) (domain.Recurring, bool) {
		for i := range h.Items {
			if to, ok := payers.Debt(h.Items[i].ID); ok && to.ID == debt.ID && stands(&h.Items[i], debt) {
				return h.Items[i], true
			}
		}
		return domain.Recurring{}, false
	}
	if item, ok := named(&account); ok {
		return item, true
	}
	var alike []domain.Recurring
	for i := range h.Items {
		item := &h.Items[i]
		if _, says := payers.Debt(item.ID); !says && !item.PaysNoDebt && item.PaysAccountID == "" && stands(item, &account) {
			alike = append(alike, *item)
		}
	}
	if len(alike) == 0 {
		return domain.Recurring{}, false
	}
	before := 0
	for i := range h.Accounts {
		other := &h.Accounts[i]
		if other.ID < account.ID && other.DueDayOfMonth == account.DueDayOfMonth && other.MinPayment.Currency == account.MinPayment.Currency && hasBill(*other) && least(*other) == least(account) && !payers.Covered(other.ID) {
			if _, ok := named(other); !ok {
				before++
			}
		}
	}
	slices.SortFunc(alike, func(a, b domain.Recurring) int { return cmp.Compare(a.ID, b.ID) })
	if before >= len(alike) {
		return domain.Recurring{}, false
	}
	return alike[before], true
}

// payers says which items pay which debts.
func (h Household) payers() bills.Payers {
	if h.cache == nil {
		return bills.PayersOf(h.Accounts, h.Items, h.Rates)
	}
	h.cache.once.Do(func() { h.cache.payers = bills.PayersOf(h.Accounts, h.Items, h.Rates) })
	return h.cache.payers
}

func stands(item *domain.Recurring, account *domain.Account) bool {
	return item.Active() && item.Cadence == domain.CadenceMonthly && item.Amount.Currency == account.MinPayment.Currency && item.Amount.Amount == -least(*account) && !item.NextDue.IsZero() &&
		dateutil.CalendarDayUTC(item.NextDue).Equal(bills.NextDue(account.DueDayOfMonth, item.NextDue))
}

// least is the size of the payment that is saved for a debt.
func least(account domain.Account) int64 { return sizeOf(account.MinPayment) }

// leastOn is least as it was on a day.
func leastOn(account domain.Account, day time.Time) int64 { return sizeOf(account.PaymentOn(day)) }

func sizeOf(payment money.Money) int64 {
	size, err := payment.AbsChecked()
	if err != nil {
		return math.MaxInt64
	}
	return size.Amount
}

func hasBill(account domain.Account) bool {
	return !account.Archived && account.Class == domain.ClassLiability && account.DueDayOfMonth > 0 && !account.MinPayment.IsZero()
}
