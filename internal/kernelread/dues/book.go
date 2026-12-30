// SPDX-License-Identifier: MIT

package dues

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// absMoney returns the magnitude of m, clamping math.MinInt64 so damaged records never panic.
func absMoney(m money.Money) money.Money {
	out, err := m.AbsChecked()
	if err != nil {
		return money.New(math.MaxInt64, m.Currency)
	}
	return out
}

// Book is what the list is made from, as it stands at one moment.
type Book struct {
	kernelread.DueDates
	// Today is a plain day.
	Today time.Time
	Rates currency.Rates
	// Keep is the cash that the household wants to have at all times.
	Keep     money.Money
	Accounts []domain.Account
	// Items are all of them, also paused and cancelled ones, each with its next due date as a plain
	// day.
	Items        []domain.Recurring
	Transactions []domain.Transaction

	r        kernel.Reader
	payable  repay.Household
	items    map[string]domain.Recurring
	accounts map[string]domain.Account
	payments map[string]int
	// cash are the accounts whose balances make up the household's cash.
	cash map[string]bool
	// behind are the payments of debts that were due and are open, by the id of the debt.
	behind map[string]bills.Bill
	// ahead remembers Ahead by its last day, because every forecast starts with it.
	ahead map[time.Time][]Due
	// future holds indices into Transactions dated after Today.
	future []int
	// balances remembers BalancesThrough(Accounts, Transactions, Today), because every forecast starts
	// with it.
	balances *balancesToday
	// came remembers arrivals.
	came *cameIn
	// auto remembers automatically.
	auto *automatic
}

type cameIn struct {
	known bool
	of    map[string]string
}

type balancesToday struct {
	known bool
	of    map[string]money.Money
	// err is about the first account that could not be worked out. All of those are missing in of.
	err error
}

// SetBalances supplies precomputed BalancesThrough(Accounts, Transactions, Today) so Forecast.start
// does not rescan all transactions.
func (b *Book) SetBalances(of map[string]money.Money) {
	b.balances = &balancesToday{known: true, of: of}
}

// today returns the balances at the end of today.
func (b Book) today() (map[string]money.Money, error) {
	if !b.balances.known {
		b.balances.of, b.balances.err = ledger.BalancesThrough(b.Accounts, b.Transactions, b.Today)
		b.balances.known = true
	}
	return b.balances.of, b.balances.err
}

// duesDeps are all tables read when building a cached dues snapshot.
var duesDeps = []string{
	kernel.Accounts.Table(),
	kernel.BalanceSnapshots.Table(),
	kernel.Cancellations.Table(),
	kernel.Categories.Table(),
	kernel.History.Table(),
	kernel.Recurring.Table(),
	kernel.SettingsTable,
	kernel.Transactions.Table(),
	kernel.TxnLinks.Table(),
	kernel.Values.Table(),
}

// cachedBook holds the immutable heavy tables and derived indices reused across queries until a
// dependency table changes or the local calendar day rolls over. It never retains a kernel.Reader.
type cachedBook struct {
	today        time.Time
	rates        currency.Rates
	keep         money.Money
	debts        *kernelread.Debts
	dueDates     kernelread.DueDates
	accounts     []domain.Account
	items        []domain.Recurring
	transactions []domain.Transaction
	itemsByID    map[string]domain.Recurring
	acctsByID    map[string]domain.Account
	payments     map[string]int
	cash         map[string]bool
	behind       map[string]bills.Bill
	future       []int
	balances     map[string]money.Money
	balancesErr  error
	takenBack    func(itemID string, due time.Time) (bool, error)
}

// Read loads the book, caching immutable ledger data and indices until a dependency changes.
// now is the kernel's clock.
func Read(r kernel.Reader, now time.Time) (Book, error) {
	snap, err := kernel.Cached(r, "dues.book", dateutil.DayZoneKey(now), duesDeps, nil, func() (*cachedBook, error) {
		return buildCachedBook(r, now)
	})
	if err != nil {
		return Book{}, err
	}
	return snap.materialize(r, now), nil
}

func buildCachedBook(r kernel.Reader, now time.Time) (*cachedBook, error) {
	debts, err := kernelread.ReadDebts(r, now)
	if err != nil {
		return nil, err
	}
	takenBack, err := kernelread.TakenBackSnapshot(r)
	if err != nil {
		return nil, err
	}
	bal, balErr := debts.Balances()
	dd, accts, rawItems, txns := debts.SharedLists()
	keep, err := Keep(r, debts.Rates)
	if err != nil {
		return nil, err
	}
	today := dateutil.CalendarDayUTC(now)
	items := slices.Clone(rawItems)
	itemsByID := make(map[string]domain.Recurring, len(items))
	for i, item := range items {
		items[i] = kernelread.ByDay(item)
		itemsByID[item.ID] = items[i]
	}
	acctsByID := make(map[string]domain.Account, len(accts))
	cash := make(map[string]bool, len(accts))
	for _, a := range accts {
		acctsByID[a.ID] = a
		cash[a.ID] = accountkind.Counts(a) && accountkind.Of(a, today) == accountkind.Cash
	}
	payments := make(map[string]int, len(txns))
	var future []int
	for i := range txns {
		payments[txns[i].ID] = i
		if dateutil.CalendarDayUTC(txns[i].Date).After(today) {
			future = append(future, i)
		}
	}
	booked := func(key string) (bool, error) {
		_, ok, err := kernel.Value(r, kernel.Values, key)
		return ok, err
	}
	payment := func(id string) (domain.Transaction, bool, error) {
		i, ok := payments[id]
		if !ok {
			return domain.Transaction{}, false, nil
		}
		return txns[i], true, nil
	}
	dd = dd.WithLookups(booked, payment)
	payable := debts.PayableWith(dd, now, takenBack)
	behindList, err := payable.Behind(accts)
	if err != nil {
		return nil, err
	}
	if err := kernel.Turn(r); err != nil {
		return nil, err
	}
	behind := make(map[string]bills.Bill, len(behindList))
	for _, bill := range behindList {
		behind[bill.AccountID] = bill
	}
	return &cachedBook{
		today:        today,
		rates:        debts.Rates,
		keep:         keep,
		debts:        debts,
		dueDates:     dd,
		accounts:     accts,
		items:        items,
		transactions: txns,
		itemsByID:    itemsByID,
		acctsByID:    acctsByID,
		payments:     payments,
		cash:         cash,
		behind:       behind,
		future:       future,
		balances:     bal,
		balancesErr:  balErr,
		takenBack:    takenBack,
	}, kernel.Turn(r)
}

func (s *cachedBook) materialize(r kernel.Reader, now time.Time) Book {
	booked := func(key string) (bool, error) {
		_, ok, err := kernel.Value(r, kernel.Values, key)
		return ok, err
	}
	payment := func(id string) (domain.Transaction, bool, error) {
		i, ok := s.payments[id]
		if !ok {
			return domain.Transaction{}, false, nil
		}
		return s.transactions[i], true, nil
	}
	dd := s.dueDates.WithLookups(booked, payment)
	payable := s.debts.PayableWith(dd, now, s.takenBack)
	return Book{
		DueDates:     dd,
		Today:        s.today,
		Rates:        s.rates,
		Keep:         s.keep,
		Accounts:     s.accounts,
		Items:        s.items,
		Transactions: s.transactions,
		r:            r,
		payable:      payable,
		items:        s.itemsByID,
		accounts:     s.acctsByID,
		payments:     s.payments,
		cash:         s.cash,
		behind:       s.behind,
		ahead:        map[time.Time][]Due{},
		future:       s.future,
		balances:     &balancesToday{known: true, of: s.balances, err: s.balancesErr},
		came:         &cameIn{},
		auto:         &automatic{},
	}
}

// ReadFromDebts builds a Book from an already-loaded kernelread.Debts snapshot.
func ReadFromDebts(r kernel.Reader, now time.Time, debts *kernelread.Debts) (Book, error) {
	bal, balErr := debts.Balances()
	b := Book{Today: dateutil.CalendarDayUTC(now), Rates: debts.Rates, r: r, payable: debts.Payable(), items: map[string]domain.Recurring{},
		accounts: map[string]domain.Account{}, balances: &balancesToday{known: true, of: bal, err: balErr}, cash: map[string]bool{}, ahead: map[time.Time][]Due{}, came: &cameIn{}, auto: &automatic{}}
	var err error
	b.DueDates, b.Accounts, b.Items, b.Transactions = debts.SharedLists()
	if b.Keep, err = Keep(r, b.Rates); err != nil {
		return b, err
	}
	for _, a := range b.Accounts {
		b.accounts[a.ID] = a
		b.cash[a.ID] = accountkind.Counts(a) && accountkind.Of(a, b.Today) == accountkind.Cash
	}
	behind, err := b.payable.Behind(b.Accounts)
	if err != nil {
		return b, err
	}
	if err := kernel.Turn(r); err != nil {
		return b, err
	}
	b.behind = make(map[string]bills.Bill, len(behind))
	for _, bill := range behind {
		b.behind[bill.AccountID] = bill
	}
	for i, item := range b.Items {
		b.Items[i] = kernelread.ByDay(item)
		b.items[item.ID] = b.Items[i]
	}
	b.payments = make(map[string]int, len(b.Transactions))
	for i := range b.Transactions {
		b.payments[b.Transactions[i].ID] = i
		if dateutil.CalendarDayUTC(b.Transactions[i].Date).After(b.Today) {
			b.future = append(b.future, i)
		}
	}
	return b, kernel.Turn(r)
}

// Keep reads the cash that the household wants to have at all times, in its currency.
func Keep(r kernel.Reader, rates currency.Rates) (money.Money, error) {
	amount, err := kernelread.AmountToKeep(r, rates)
	if err != nil {
		return money.Money{}, err
	}
	converted, err := rates.Convert(amount, rates.Base)
	if currency.NoRate(err) {
		return money.Zero(rates.Base), nil
	}
	return converted, err
}

// Payable returns the household bill tracker already loaded with this book.
func (b Book) Payable() repay.Household { return b.payable }

// Settled reports whether nothing is left to do about a due date of a bill, as kernelread.Payable.
func (b Book) Settled(billID string, due time.Time) (bool, error) {
	return b.payable.Settled(billID, due)
}

// Late returns the payments that are late, as kernelread.LateOf.
func (b Book) Late() ([]kernelread.Late, error) {
	return kernelread.LateOf(b.payable, b.Accounts, b.Items, b.Today, b.Rates)
}

// Rest returns what is still to be paid of a bill that is open.
func (b Book) Rest(bill bills.Bill) (money.Money, error) { return b.payable.Rest(bill) }

// Behind returns the payments of these debts that were due and are open, as repay.Household.Behind.
func (b Book) Behind(accounts []domain.Account) ([]bills.Bill, error) {
	var out []bills.Bill
	for _, account := range accounts {
		if bill, ok := b.behind[account.ID]; ok {
			out = append(out, bill)
		}
	}
	return out, nil
}

// isBehind returns the open payment of a debt whose day has passed, when a bill is that one.
func (b Book) isBehind(bill bills.Bill) (bills.Bill, bool) {
	open, ok := b.behind[bill.AccountID]
	return open, ok && open.DueDate.Equal(bill.DueDate)
}

// Next returns item with its next due date moved past those that are settled. The date is zero when nothing is
// left to pay from there on, because the debt that the item pays is paid off by then.
func (b Book) Next(item domain.Recurring) (domain.Recurring, error) {
	over := false
	item, err := kernelread.Next(item, func(billID string, due time.Time) (bool, error) {
		var err error
		if over, err = b.payable.NothingLeft(billID, due); err != nil || over {
			return false, err
		}
		return b.payable.Settled(billID, due)
	})
	if over {
		item.NextDue = time.Time{}
	}
	return item, err
}

// Item returns an item by its id.
func (b Book) Item(id string) (domain.Recurring, bool) { item, ok := b.items[id]; return item, ok }

// Account returns an account by its id.
func (b Book) Account(id string) (domain.Account, bool) { a, ok := b.accounts[id]; return a, ok }

// Payment returns a transaction by its id.
func (b Book) Payment(id string) (domain.Transaction, bool) {
	i, ok := b.payments[id]
	if !ok {
		return domain.Transaction{}, false
	}
	return b.Transactions[i], true
}

// Value converts an amount to the household's currency; nil without an exchange rate.
func (b Book) Value(amount money.Money) (*money.Money, error) { return b.in(amount, b.Rates.Base) }

func (b Book) in(amount money.Money, code string) (*money.Money, error) {
	converted, err := b.Rates.Convert(amount, code)
	if currency.NoRate(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &converted, nil
}

// bill describes one due date of a bill.
func (b Book) bill(bill bills.Bill, state State) (Due, error) {
	rest := bill.Amount
	behind, isBehind := b.isBehind(bill)
	if isBehind {
		rest = behind.Amount
	} else if state == Open || state == Overdue {
		var err error
		if rest, err = b.Rest(bill); err != nil {
			return Due{}, err
		}
	} else if state == Nothing {
		rest.Amount = 0
	}
	amount, err := rest.NegChecked()
	if err != nil {
		return Due{}, err
	}
	out := Due{BillID: bill.AccountID, DebtID: bill.AnchorAccountID, Name: bill.Name, Day: bill.DueDate, MovedFrom: bill.Scheduled, State: state,
		Amount: amount, Missed: bill.Missed, PaidByBiller: bill.Autopay}
	if id, ok := bills.RecurringIDFromAccount(bill.AccountID); ok {
		out.ItemID, out.PostsItself, out.AccountID = id, b.items[id].Autopost, b.items[id].AccountID
		if debt, ok := b.payable.PaidBy(bill.AccountID); ok && out.DebtID == "" {
			out.DebtID = debt.ID // it is late and listed by itself, or does not come once a month
		}
	} else {
		out.DebtID = bill.AccountID
	}
	if whole := absMoney(b.accounts[bill.AccountID].PaymentOn(bill.DueDate)); isBehind && behind.Part {
		out.Whole = &whole
	}
	return b.complete(out)
}

// income describes one due date of an income.
func (b Book) income(item domain.Recurring, p domain.Payment, state State) (Due, error) {
	return b.complete(Due{ItemID: item.ID, Name: item.Label, Day: p.Day, MovedFrom: movedFrom(p), State: state, Amount: item.AmountOn(p.Scheduled),
		AccountID: item.AccountID, PostsItself: item.Autopost, PaidByBiller: item.Autopay})
}

// movedFrom is the day in the rhythm of a payment that is due on another one.
func movedFrom(p domain.Payment) time.Time {
	if p.Day.Equal(p.Scheduled) {
		return time.Time{}
	}
	return p.Scheduled
}

// complete adds the payment, the value and whether it moves cash. An account that is gone says
// nothing, so what names it counts as cash like what names none.
func (b Book) complete(d Due) (Due, error) {
	if d.ItemID != "" {
		if t, ok := b.paymentOf(d.ItemID, d.Named()); ok {
			d.TransactionID, d.Paid, d.PaidOn = t.ID, &t.Amount, dateutil.CalendarDayUTC(t.Date)
		}
	}
	if _, known := b.accounts[d.AccountID]; known {
		d.OutsideCash = !b.cash[d.AccountID]
	} else {
		d.AccountID = ""
	}
	var err error
	d.Value, err = b.Value(d.Amount)
	return d, err
}

// paymentOf returns the transaction that pays a due date: the one matched to it, or the one that the app
// booked for it.
func (b Book) paymentOf(itemID string, due time.Time) (domain.Transaction, bool) {
	if t, ok := b.Payment(b.Matched[billmatch.Key(itemID, due)]); ok {
		return t, true
	}
	if _, marked := b.Marked[domain.OccurrenceKey(bills.RecurringBill(itemID), due)]; !marked {
		return domain.Transaction{}, false
	}
	for _, side := range []string{"transaction", "out"} {
		if t, ok := b.Payment(transfer.RowID(bills.BookingID(itemID, due), side)); ok {
			return t, true
		}
	}
	return domain.Transaction{}, false
}

// state works out what is known about a due date. The bill is empty for income.
func (b Book) state(bill bills.Bill, item domain.Recurring, p domain.Payment) (State, error) {
	ids := []string{bills.RecurringBill(item.ID)}
	if bill.AccountID != "" {
		ids = bill.Identities()
	}
	for _, id := range ids {
		if bills.Skipped(b.Marked[domain.OccurrenceKey(id, p.Scheduled)]) {
			return Skipped, nil
		}
		if done, err := b.Settled(id, p.Scheduled); err != nil || done {
			if nothing, err := b.unpaid(id, p.Scheduled); err != nil || nothing {
				return Nothing, err
			}
			return Settled, err
		}
	}
	if behind, ok := b.isBehind(bill); ok {
		return stateOf(behind), nil
	}
	switch {
	case !p.Day.Before(b.Today):
		return Open, nil
	case item.ID == "" || !kernelread.Asked(item, p, b.Today):
		return Unconfirmed, nil
	default:
		return Overdue, nil
	}
}

// unpaid reports whether nobody paid a settled due date, because nothing was left to pay.
func (b Book) unpaid(billID string, due time.Time) (bool, error) {
	if nothing, err := b.payable.NothingLeft(billID, due); err != nil || !nothing {
		return false, err
	}
	if dealt, err := b.DueDates.Settled(billID, due); err != nil || dealt {
		return false, err
	}
	paid, err := b.payable.PaidWith(billID, due)
	return paid.IsZero(), err
}

// stateOf is the state of a payment that is listed although its day has passed.
func stateOf(bill bills.Bill) State {
	if bill.Waiting {
		return Waiting
	}
	return Overdue
}

// Between lists every due date from from to to, both included, by day, also those that are dealt
// with. Transactions entered for a later day are not among them.
func (b Book) Between(from, to time.Time) ([]Due, error) {
	var out []Due
	all := bills.OccurrencesWithin(b.Accounts, nil, from, to, b.Rates)
	for _, item := range b.Items {
		if item.Paused {
			continue
		}
		archived := txnclassify.PaysArchived(item, b.Accounts) // only what was paid before
		payments := item.Payments(from, to)
		if item.Amount.IsNegative() {
			payments = append(payments, item.MovedOut(from, to)...)
		}
		for _, p := range payments {
			if archived || kernelread.BeforeItBegan(item, p, b.Today) {
				state, err := b.state(bills.Bill{}, item, p)
				if err != nil {
					return nil, err
				}
				if state != Settled && state != Skipped && state != Nothing {
					continue
				}
			}
			if item.Amount.IsNegative() {
				all = append(all, bills.Bill{AccountID: bills.RecurringBill(item.ID), Name: item.Label, Amount: absMoney(item.AmountOn(p.Scheduled)), DueDate: p.Day, Scheduled: movedFrom(p), Autopay: item.Autopay})
				continue
			}
			d, err := b.incomeOn(item, p)
			if err != nil {
				return nil, err
			}
			out = append(out, d)
		}
	}
	for _, bill := range bills.Within(bills.DedupeObligations(bills.PayersOf(b.Accounts, b.Items, b.Rates).Merge(all), b.Items), from, to) {
		itemID, _ := bills.RecurringIDFromAccount(bill.AccountID)
		state, err := b.state(bill, b.items[itemID], domain.Payment{Scheduled: bill.Named(), Day: bill.DueDate})
		if err != nil {
			return nil, err
		}
		d, err := b.bill(bill, state)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	byDay(out)
	return out, nil
}

// byDay sorts by day, and what comes in before what goes out on it.
func byDay(list []Due) {
	out := func(d Due) int {
		if d.Amount.IsNegative() {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(list, func(a, b Due) int { return cmp.Or(a.Day.Compare(b.Day), out(a)-out(b)) })
}

// Ahead lists everything that is still to come up to a day, by day: bills and income that are open from
// today on, what is entered for a later day, and what is late.
//
// A late bill is in it, also when it was due long ago. It is one line, however many of its due dates
// have passed: State is Overdue, Day the first one that is open, and Missed counts the others. Most
// people who are behind have paid and not said so, and counting every date would turn a forgotten item
// into a large debt. Every forecast counts that one payment today. What the biller collects is not late,
// because nobody has to act, and income that did not come is not waited for.
//
// A bill of a debt asks for what is left of it on its day: a transfer to the debt that is entered for a day before it pays it
// then, and is in the list itself.
//
// The last payment of a debt is in it too when the records say that it is missing (#765): Waiting as long
// as it can still be booked or when a part of it came in, and Overdue after that.
func (b Book) Ahead(to time.Time) ([]Due, error) {
	if known, ok := b.ahead[to]; ok {
		return known, nil
	}
	if !to.Before(b.Today) {
		var bestKey time.Time
		var best []Due
		for k, list := range b.ahead {
			if !to.After(k) && (bestKey.IsZero() || k.Before(bestKey)) {
				bestKey, best = k, list
			}
		}
		if !bestKey.IsZero() {
			out := make([]Due, 0, len(best))
			for _, d := range best {
				if !d.Day.After(to) {
					out = append(out, d)
				}
			}
			b.ahead[to] = out
			return out, nil
		}
	}
	out, err := b.aheadWith(to, nil)
	if err == nil {
		b.ahead[to] = out
	}
	return out, err
}

// aheadWith is Ahead once these moves are made, which are not in the list themselves.
func (b Book) aheadWith(to time.Time, moves []move) ([]Due, error) {
	open, err := bills.Outstanding(b.Accounts, b.Items, b.Settled, b.Today, to, b.Rates)
	if err != nil {
		return nil, err
	}
	if open, err = bills.WithBehind(open, b.Accounts, b.Behind); err != nil {
		return nil, err
	}
	out := make([]Due, 0, len(open))
	for _, bill := range open {
		state := Open
		if bill.DueDate.Before(b.Today) {
			state = stateOf(bill)
		}
		d, err := b.bill(bill, state)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	incomes, err := b.Incomes(to)
	if err != nil {
		return nil, err
	}
	entered, err := b.entered(to)
	if err != nil {
		return nil, err
	}
	if out, err = b.onTheirDays(out, moves); err != nil {
		return nil, err
	}
	out = slices.Grow(out, len(incomes)+len(entered))
	out = append(out, incomes...)
	out = append(out, entered...)
	byDay(out)
	return out, nil
}

// Listed is Ahead as it changes the household's cash: a transfer between two of its cash accounts is not
// in it, or only with what it makes less or more of the money (see acrossCash).
func (b Book) Listed(to time.Time) ([]Due, error) {
	all, err := b.Ahead(to)
	if err != nil {
		return nil, err
	}
	return b.acrossCash(all, func(id string) bool { return b.cash[id] })
}

// acrossCash returns the dues with each entered transfer between two accounts of the cash as what it
// changes there. When both sides come to the same, that is nothing, and neither is listed. Else the
// side that pays stands for both, with the difference as its amount: a fee, or another rate than the
// household's own. When a side has no exchange rate, nobody knows the difference and both stay, so that
// the currency is named as missing. A side whose other one has another day counts by itself: until both
// are there the money is on its way.
func (b Book) acrossCash(list []Due, inCash func(string) bool) ([]Due, error) {
	var from, to []int
	for i, d := range list {
		if at, ok := b.payments[d.TransactionID]; ok && d.State == Entered && inCash(b.Transactions[at].AccountID) && inCash(b.Transactions[at].TransferAccountID) {
			if d.Amount.IsNegative() {
				from = append(from, i)
			} else {
				to = append(to, i)
			}
		}
	}
	gone, out := map[int]bool{}, slices.Clone(list)
	// Sides that come to the same find each other first, for transfers without a group of their own.
	for _, even := range []bool{true, false} {
		for _, i := range from {
			for _, j := range to {
				if gone[i] || gone[j] || out[i].Amount != list[i].Amount || !b.sides(list[i], list[j]) {
					continue
				}
				left, known, err := b.difference(list[i], list[j])
				if err != nil {
					return nil, err
				}
				if !known || even != left.IsZero() {
					continue
				}
				gone[j] = true
				if even {
					gone[i] = true
					continue
				}
				out[i].Amount = left
				if out[i].Value, err = b.Value(left); err != nil {
					return nil, err
				}
			}
		}
	}
	kept := out[:0]
	for i, d := range out {
		if !gone[i] {
			kept = append(kept, d)
		}
	}
	return kept, nil
}

// sides reports whether two entered transactions are the two sides of one transfer on one day.
func (b Book) sides(from, to Due) bool {
	out, in := b.Transactions[b.payments[from.TransactionID]], b.Transactions[b.payments[to.TransactionID]]
	return from.Day.Equal(to.Day) && out.TransferGroupID == in.TransferGroupID && out.TransferAccountID == in.AccountID && in.TransferAccountID == out.AccountID
}

// difference is what a transfer leaves more (above zero) or less of the money. It is not known when one
// of two currencies has no exchange rate.
func (b Book) difference(from, to Due) (left money.Money, known bool, err error) {
	if from.Amount.Currency == to.Amount.Currency {
		left, err = to.Amount.Add(from.Amount)
		return left, true, err
	}
	if from.Value == nil || to.Value == nil {
		return money.Money{}, false, nil
	}
	left, err = to.Value.Add(*from.Value)
	return left, true, err
}
