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
	// Lent are the ids of the cards for which nobody saved a payment: Accounts has them with that of their bills (WithBills).
	// Only their bills are listed, never the card itself.
	Lent map[string]bool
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
	// ByHand says whether somebody marked a due date as paid without naming a payment. Without it nobody did.
	ByHand func(billID string, due time.Time) bool
	// Rates compare a debt with a bill in another currency. Without a rate the smallest payment of the lender
	// is what the bill asks for.
	Rates currency.Rates
	// Categories are the names of the categories by id. With the words of an entry they say what is interest on a card.
	Categories map[string]string
	// Past has what was before a bill stopped. Only Given asks for it.
	Past  Past
	cache *purchasesCache
	tried []planned // what the app books, in a household that only tries it out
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
}

type ledgerCache struct {
	mu    sync.Mutex
	buys  map[purchasesKey]purchases
	moves map[purchasesKey]cachedMoves
}

type purchasesCache struct {
	once        sync.Once
	payers      bills.Payers
	ledger      *ledgerCache
	mu          sync.Mutex
	payments    map[paymentsKey]*Payments
	months      map[time.Time]Household // asIn, by the first day of the month
	asked       map[string]*cachedAsked // by the id of the debt
	standIns    map[string]*cachedStandIn
	monthsCache *monthCache
	charges     map[chargesKey]*cachedCharge
	duePlans    map[duePlanKey]*duePlan
}

// Remembering returns a copy of h that caches normalized purchase lookups, computed payment moves,
// and Payments instances (with their cached once-per-cent assignments) per account and balance
// convention. Call it only when Refunds, Today, Dealt, and the slices returned by Rows will not
// change after the first Payments call.
func (h Household) Remembering() Household {
	return h.RememberingWith(Household{})
}

// RememberingWith is Remembering reusing prev's immutable purchase and move caches (which depend
// only on account, rows, refunds, today, and rates, never on Dealt or TakenBack).
func (h Household) RememberingWith(prev Household) Household {
	ledger := &ledgerCache{
		buys:  make(map[purchasesKey]purchases),
		moves: make(map[purchasesKey]cachedMoves),
	}
	if prev.cache != nil && prev.cache.ledger != nil {
		ledger = prev.cache.ledger
	}
	h.cache = &purchasesCache{
		ledger:      ledger,
		payments:    make(map[paymentsKey]*Payments),
		months:      make(map[time.Time]Household),
		asked:       make(map[string]*cachedAsked),
		standIns:    make(map[string]*cachedStandIn),
		monthsCache: newMonthCache(),
		charges:     make(map[chargesKey]*cachedCharge),
		duePlans:    make(map[duePlanKey]*duePlan),
	}
	return h
}

func (c *purchasesCache) bought(account domain.Account, convention reconcile.Convention, rows []domain.Transaction) purchases {
	key := purchasesKey{accountID: account.ID, convention: convention}
	c.ledger.mu.Lock()
	buys, ok := c.ledger.buys[key]
	c.ledger.mu.Unlock()
	if ok {
		return buys
	}
	built := bought(account, rows)
	c.ledger.mu.Lock()
	if existing, exists := c.ledger.buys[key]; exists {
		built = existing
	} else {
		c.ledger.buys[key] = built
	}
	c.ledger.mu.Unlock()
	return built
}

func (c *purchasesCache) movesOf(account domain.Account, convention reconcile.Convention, rows []domain.Transaction, refunds map[string]bool, today time.Time, rates currency.Rates) ([]move, time.Time) {
	key := purchasesKey{accountID: account.ID, convention: convention}
	c.ledger.mu.Lock()
	got, ok := c.ledger.moves[key]
	c.ledger.mu.Unlock()
	if ok {
		return got.moves, got.first
	}
	loadBuys := func(conv reconcile.Convention) purchases {
		return c.bought(account, conv, rows)
	}
	moves, first := buildMoves(account, rows, refunds, today, convention, loadBuys, rates)
	c.ledger.mu.Lock()
	if existing, exists := c.ledger.moves[key]; exists {
		got = existing
	} else {
		got = cachedMoves{moves: moves, first: first}
		c.ledger.moves[key] = got
	}
	c.ledger.mu.Unlock()
	return got.moves, got.first
}

// Payments returns the payments of a debt. What somebody marked as paid in Bills counts, for the bill
// of the debt itself and for the item that stands for it.
func (h Household) Payments(account domain.Account) (*Payments, error) {
	if billed, ok := domain.AccountByID(h.Accounts, account.ID); ok && hasBill(billed) && !hasBill(account) {
		account.DueDayOfMonth, account.MinPayment = billed.DueDayOfMonth, billed.MinPayment // see WithBills
	}
	stated, known := h.Stated(account)
	convention := reconcile.ConventionFor(account)
	key := paymentsKey{accountID: account.ID, convention: convention, stated: stated, known: known, hasDealt: h.Dealt != nil}
	if h.cache != nil {
		h.cache.mu.Lock()
		cached := h.cache.payments[key]
		h.cache.mu.Unlock()
		if cached != nil && sameDebtTerms(&cached.account, &account) {
			return cached, nil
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
	p, err := newPaymentsCached(account, rows, h.Refunds, stated, known, h.Today, nil, nil, loadMoves, h.Rates)
	if err != nil {
		return nil, err
	}
	p.confirmed = confirmedOn(account, h.now())
	h.asks(p, account, rows)
	if h.cache == nil {
		return p, nil
	}
	h.cache.mu.Lock()
	if existing := h.cache.payments[key]; existing != nil && sameDebtTerms(&existing.account, &account) {
		p = existing
	} else {
		h.cache.payments[key] = p
	}
	h.cache.mu.Unlock()
	return p, nil
}

// asks tells payments which due dates the household is asked for. Everything that says which due date a payment is for goes
// by it: the pages, and the taxes and insurance that are booked (Book.payments).
func (h Household) asks(p *Payments, account domain.Account, rows []domain.Transaction) {
	if h.cache == nil {
		h = h.Remembering() // p keeps what it read as well, and which bills pay the debt is the same for all its months
	}
	mc := h.cache.monthsCache
	paying := mc.payingOf(h, account)
	for _, item := range paying {
		if p.listedFrom.IsZero() || item.NextDue.Before(p.listedFrom) {
			p.listedFrom = item.NextDue
		}
	}
	p.read = func(due time.Time) (month, error) { return mc.monthOf(h, account, due, paying) }
	p.names, p.worthOf = bookedDues(paying, p.moves), h.worthOf(account, rows)
}

// ofDebt is the payment day of a debt in the month of a day. An item that stands for the debt can be due
// on another day of it.
func ofDebt(account domain.Account, day time.Time) time.Time {
	return bills.NextDue(account.DueDayOfMonth, dateutil.MonthStart(dateutil.CalendarDayUTC(day)))
}

// Done reports whether nothing is left to pay for a due date of a debt: for all that the bills ask for in that month that
// stand for its payment. A payment that the app is going to book by itself is done when it is booked: an earlier one does not keep the app from
// booking it. Nothing is left either when the open bills before it pay the debt off (NothingLeft).
func (h Household) Done(account domain.Account, due time.Time) (bool, error) {
	if done, err := h.DoneApart(account, due); err != nil || done {
		return done, err
	}
	return h.NothingLeft(account.ID, due)
}

// DoneApart is Done without what the open bills before a due date pay: it is about what was paid until now.
func (h Household) DoneApart(account domain.Account, due time.Time) (bool, error) {
	payments, err := h.Payments(account)
	if err != nil {
		return false, err
	}
	m, err := payments.month(dateutil.CalendarDayUTC(due))
	if err != nil || slices.ContainsFunc(m.asks, func(a ask) bool { return a.itself && !a.extra }) {
		return false, err
	}
	return payments.Done(due)
}

// Settled reports whether nothing is left to do about a due date of a bill, as Dealt does, and for a
// bill of a debt also whether its payment was found, or whether the debt is paid off by then (NothingLeft). It is
// a bills.Settled.
func (h Household) Settled(billID string, due time.Time) (bool, error) {
	if done, err := h.settledApart(billID, due); err != nil || done {
		return done, err
	}
	return h.NothingLeft(billID, due)
}

// SettledByLater reports whether a debt due date is currently settled only because a payment from
// a later due date's window was pulled back onto it. When true, "Mark as paid" says something new
// (that the earlier due date was paid outside CashFlux), freeing the later payment for its own due
// date (self-healing). When false, an already-settled due date was paid on time, already marked or
// confirmed, or paid off, so marking it as paid says nothing new.
func (h Household) SettledByLater(billID string, due time.Time) (bool, error) {
	if done, err := h.Dealt(billID, due); err != nil || done {
		return false, err
	}
	at, found, err := h.at(billID, due)
	if err != nil || !found {
		return false, err
	}
	if at.asks.marked || at.asks.over || at.asks.itself {
		return false, nil
	}
	if at.payments.known && at.payments.owed <= 0 {
		return false, nil
	}
	if !at.payments.pays(at.due, at.got, at.asks.amount) {
		return false, nil
	}
	m, err := at.payments.month(at.due)
	if err != nil {
		return false, err
	}
	cutoff, err := at.payments.begins(at.payments.next(at.due))
	if err != nil {
		return false, err
	}
	if len(m.asks) > 1 {
		if ownEnd := at.asks.day.AddDate(0, 0, GraceDays+1); ownEnd.Before(cutoff) {
			cutoff = ownEnd
		}
	}
	return slices.ContainsFunc(at.got.pieces, func(p piece) bool { return !p.day.Before(cutoff) }), nil
}

// MarkAt reports whether marking (billID, due) as paid says something new (ok), and the timestamp
// to record when it does. For a debt due date already settled on time (or already marked, confirmed,
// or paid off), ok is false. For one settled only because a later payment was taken for it, ok is
// true, and when a payment also arrived on h.Now's calendar day the mark is dated on a day without
// a payment (starting from the due date and looking back) so it frees the later payment rather than
// attaching to a payment of that day.
func (h Household) MarkAt(billID string, due time.Time) (ok bool, at time.Time, err error) {
	if _, debt := h.owing(billID); !debt {
		return true, h.Now, nil
	}
	done, err := h.Settled(billID, due)
	if err != nil || !done {
		return !done, h.Now, err
	}
	byLater, err := h.SettledByLater(billID, due)
	if err != nil || !byLater {
		return false, time.Time{}, err
	}
	place, found, err := h.at(billID, due)
	if err != nil || !found {
		return false, time.Time{}, err
	}
	// The mark goes to a day on which nothing came in: money of its day is the payment that was meant (bills.PaidAt).
	free := func(day time.Time) bool { return !place.payments.paidOnDay(place.asks, day) }
	if free(dateutil.CalendarDayUTC(h.Now)) {
		return true, h.Now, nil
	}
	day := place.asks.day
	for range daysBack {
		if free(day) {
			break
		}
		day = day.AddDate(0, 0, -1)
	}
	return true, bills.PaidAt(h.Now, day), nil
}

// daysBack is how many days MarkAt looks back for one without a payment. One that the app booked for the due date counts on every day.
const daysBack = 31

// settledApart is Settled without what the other bills of a debt pay.
func (h Household) settledApart(billID string, due time.Time) (bool, error) {
	if done, err := h.Dealt(billID, due); err != nil || done {
		return done, err
	}
	at, found, err := h.at(billID, due)
	if err != nil {
		return false, err
	}
	if !found {
		return h.onlyBills(billID, due)
	}
	return at.asks.marked || at.asks.over || !at.asks.itself && (at.payments.known && at.payments.owed <= 0 || at.payments.pays(at.due, at.got, at.asks.amount)), nil
}

// onlyBills reports whether a line is that of a debt in a month in which several due dates of bills stand for its payment.
// They ask for it then, and not the debt, also when all of them were paid before its own day.
func (h Household) onlyBills(billID string, due time.Time) (bool, error) {
	account, ok := h.owing(billID)
	if !ok || account.ID != billID || !hasBill(account) {
		return false, nil
	}
	payments, err := h.Payments(account)
	if err != nil {
		return false, err
	}
	m, err := payments.month(ofDebt(account, dateutil.CalendarDayUTC(due)))
	return err == nil && len(m.asks) > 1 && !slices.ContainsFunc(m.asks, func(a ask) bool { return a.bill == account.ID }), err
}

// place is a due date of a bill of a debt, with what was given to it.
type place struct {
	payments *Payments
	due      time.Time // the payment day of the debt in its month
	asks     ask
	got      share
}

// at finds a due date of a bill, and is false for one that is no payment of a debt.
func (h Household) at(billID string, named time.Time) (place, bool, error) {
	account, ok := h.owing(billID)
	if !ok || !hasBill(account) {
		return place{}, false, nil
	}
	named = dateutil.CalendarDayUTC(named)
	due := ofDebt(account, named)
	if leastOn(account, due) <= 0 {
		return place{}, false, nil
	}
	payments, err := h.Payments(account)
	if err != nil {
		return place{}, false, err
	}
	out := place{payments: payments, due: due}
	m, err := payments.month(out.due)
	if err != nil {
		return place{}, false, err
	}
	k := m.find(account.ID, billID, named)
	if k < 0 {
		return place{}, false, nil
	}
	got, err := payments.given(out.due)
	out.asks, out.got = m.asks[k], got.part(k)
	return out, err == nil, err
}

// PaymentIn returns the day on which the payment of a debt is due in the month of one of its payment days, the first one that
// is open, and what is left of it: what Bills lists there, of the bills that stand for it or of the debt itself. kept says that it is a bill, which
// is open until somebody deals with it.
func (h Household) PaymentIn(account domain.Account, due time.Time) (day time.Time, rest money.Money, kept bool, err error) {
	rest = money.Zero(account.Currency)
	payments, err := h.Payments(account)
	if err != nil {
		return day, rest, false, err
	}
	m, err := payments.month(dateutil.CalendarDayUTC(due))
	if err != nil {
		return day, rest, false, err
	}
	for _, asks := range m.asks {
		if asks.extra {
			continue
		}
		kept = kept || asks.bill != account.ID
		if !rest.IsPositive() {
			day = asks.day
		}
		bill := bills.Bill{AccountID: asks.bill, Amount: asks.amount, DueDate: asks.day, Scheduled: asks.named}
		if done, err := h.Settled(asks.bill, asks.named); err != nil {
			return day, rest, kept, err
		} else if done {
			continue
		}
		left, err := h.Rest(bill)
		if err != nil {
			return day, rest, kept, err
		}
		own, known, err := h.in(left, account.Currency)
		if err != nil {
			return day, rest, kept, err
		}
		if !known {
			own = absMoney(account.PaymentOn(due))
		}
		if rest, err = rest.Add(own); err != nil {
			return day, rest, kept, err
		}
	}
	return day, rest, kept, nil
}

// PaidWith returns the day of the last payment that was found for a due date of the bill of a debt. It is zero
// without one, and when somebody dealt with the due date otherwise.
func (h Household) PaidWith(billID string, due time.Time) (time.Time, error) {
	if done, err := h.Dealt(billID, due); err != nil || done {
		return time.Time{}, err
	}
	at, _, err := h.at(billID, due)
	return at.got.last, err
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
	at, found, err := h.at(bill.AccountID, bill.Named())
	if err == nil && !found {
		at, found, err = h.at(cmp.Or(bill.AnchorAccountID, bill.AccountID), bill.Named())
	}
	if err != nil || !found || at.asks.itself {
		return bill.Amount, err
	}
	rest, given := bill.Amount, at.got
	if paid := given.in(rest.Currency); paid > 0 && (rest.Currency == at.payments.account.Currency || rest.Currency == given.code && !given.unknown) {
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
	out = out.Remembering()
	out.cache.payers = then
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

// PaidBy returns the debt that a bill pays, however often it comes, when what is paid on the debt counts for the bill.
func (h Household) PaidBy(billID string) (domain.Account, bool) {
	account, ok := h.owing(billID)
	return account, ok && hasBill(account)
}

// Owing returns the debt that a bill pays, also when what is paid on the debt counts for no bill: a yearly one is only
// lowered by what is owed.
func (h Household) Owing(billID string) (domain.Account, bool) { return h.owing(billID) }

// Item returns the monthly item that stands for the payments of a debt: the one that pays it, or else one for
// the same amount on the same day, which Bills shows as one with it. When several debts and items are alike, the first item
// by id is that of the first debt by id, and so on, as in bills.DedupeObligations.
func (h Household) Item(account domain.Account) (domain.Recurring, bool) {
	if !hasBill(account) {
		return domain.Recurring{}, false
	}
	if payers := h.payers(); payers.Covered(account.ID) {
		return payers.StandIn(account.ID)
	}
	place := h.placeOf(account)
	if place < 0 {
		return domain.Recurring{}, false
	}
	return h.Items[place], true
}

// placeOf returns where the item that stands for a debt is among all of them, and -1 without one. A household that
// remembers looks for it once: every month of every debt asks.
func (h Household) placeOf(account domain.Account) int {
	if h.cache == nil {
		return h.findItem(account)
	}
	h.cache.mu.Lock()
	got := h.cache.standIns[account.ID]
	h.cache.mu.Unlock()
	if got != nil && sameDebtTerms(got.account, &account) {
		return got.place
	}
	place := h.findItem(account)
	interned := h.cache.monthsCache.internAccount(account)
	h.cache.mu.Lock()
	defer h.cache.mu.Unlock()
	h.cache.standIns[account.ID] = &cachedStandIn{account: interned, place: place}
	return place
}

func (h Household) findItem(account domain.Account) int {
	payers := h.payers()
	// named returns the item that says that it pays a debt.
	named := func(debt *domain.Account) int {
		return slices.IndexFunc(h.Items, func(item domain.Recurring) bool {
			to, ok := payers.Debt(item.ID)
			return ok && to.ID == debt.ID && stands(&item, debt)
		})
	}
	if place := named(&account); place >= 0 {
		return place
	}
	var alike []int
	for i := range h.Items {
		item := &h.Items[i]
		if _, says := payers.Debt(item.ID); !says && !item.PaysNoDebt && item.PaysAccountID == "" && stands(item, &account) {
			alike = append(alike, i)
		}
	}
	if len(alike) == 0 {
		return -1
	}
	before := 0
	for i := range h.Accounts {
		other := &h.Accounts[i]
		if other.ID < account.ID && other.DueDayOfMonth == account.DueDayOfMonth && other.MinPayment.Currency == account.MinPayment.Currency && hasBill(*other) && least(*other) == least(account) && !payers.Covered(other.ID) && named(other) < 0 {
			before++
		}
	}
	slices.SortFunc(alike, func(a, b int) int { return cmp.Compare(h.Items[a].ID, h.Items[b].ID) })
	if before >= len(alike) {
		return -1
	}
	return alike[before]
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
	return !account.Archived && account.Class == domain.ClassLiability && account.Type != domain.TypeUtilities && account.DueDayOfMonth > 0 && !account.MinPayment.IsZero()
}
