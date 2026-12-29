// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// asked are the open bills of a debt up to a day, soonest first, with what each asks for when those before it are
// paid. Together they ask for no more than what pays the debt off.
type asked struct {
	until time.Time
	bills []bills.Bill
	// whole has what each of them asks for whatever is owed.
	whole []money.Money
	// ends is the day on which the bill that pays off the debt is due, and zero when there is none up to until. Nothing
	// is due after it. That is for due dates that are not in bills: those are after or before it by their place in the list,
	// whatever day they or it were moved from. over says that nothing is owed now, so that nothing is due at all.
	ends time.Time
	over bool
	// last are the places of the bills after which the app passes over what else is due by then (planned.last).
	last []int
}

// aheadOf is how many months more than needed are worked out at once, because lists ask for one day after another.
const aheadOf = 3

// NothingLeft reports whether a debt is paid off by a due date of a bill that pays it, with what is owed now and
// what its bills before that ask for. Such a bill has nothing to pay, now or later. It is false for a bill that
// pays no debt.
func (h Household) NothingLeft(billID string, due time.Time) (bool, error) {
	account, ok := h.owing(billID)
	if !ok {
		return false, nil
	}
	list, err := h.asked(account, due)
	if err != nil || list.over {
		return list.over, err
	}
	if left, found := list.of(bills.Bill{AccountID: billID, DueDate: due}); found {
		return left.Amount == 0, nil
	}
	return !list.ends.IsZero() && dateutil.CalendarDayUTC(due).After(list.ends), nil
}

// of returns what an open bill asks for, and false when it is not one of those that lists have. The debt itself and
// the bill that stands for it are one, by the month of the due date, because each can have a day of its own. Any
// other bill has only its own due dates: a weekly one has several in a month, each with its own amount.
func (a asked) of(bill bills.Bill) (money.Money, bool) {
	due, id := dateutil.CalendarDayUTC(bill.Named()), cmp.Or(bill.AnchorAccountID, bill.AccountID)
	i := slices.IndexFunc(a.bills, func(other bills.Bill) bool {
		return other.AccountID == bill.AccountID && dateutil.CalendarDayUTC(other.Named()).Equal(due)
	})
	if i < 0 {
		i = slices.IndexFunc(a.bills, func(other bills.Bill) bool {
			return other.AccountID != bill.AccountID && (other.AccountID == id || other.AnchorAccountID == id) && Months(other.Named(), due) == 0
		})
	}
	if i < 0 {
		return money.Money{}, false
	}
	return a.bills[i].Amount, true
}

// OwesNothing reports whether a bill pays a debt on which nothing is owed.
func (h Household) OwesNothing(billID string) (bool, error) {
	account, ok := h.owing(billID)
	if !ok {
		return false, nil
	}
	payments, err := h.Payments(account)
	return err == nil && payments.known && payments.owed <= 0, err
}

// owing returns the debt that a bill pays, also when it is one of several bills or something extra. Debt is only
// about the bill that is the payment of the debt.
func (h Household) owing(billID string) (domain.Account, bool) {
	if id, repeats := bills.RecurringIDFromAccount(billID); repeats {
		if account, ok := h.payers().Debt(id); ok {
			return account, true
		}
		return h.Debt(billID)
	}
	account, ok := domain.AccountByID(h.Accounts, billID)
	return account, ok && account.IsLiability()
}

// atMost returns what a bill of a debt asks for that would ask for rest by itself: no more than what pays the debt
// off once the bills before it are paid.
func (h Household) atMost(account domain.Account, bill bills.Bill, rest money.Money) (money.Money, error) {
	due := dateutil.CalendarDayUTC(bill.Named())
	list, err := h.asked(account, due)
	if err != nil {
		return money.Money{}, err
	}
	if left, found := list.of(bill); found && !list.over && left.Currency == rest.Currency {
		rest.Amount = min(rest.Amount, left.Amount)
		return rest, nil
	}
	if list.over || !list.ends.IsZero() && due.After(list.ends) {
		return money.Zero(rest.Currency), nil
	}
	// A due date that no list has, such as the second one that was missed, is taken by itself.
	bill.Amount = rest
	alone, err := h.payOff(account, []bills.Bill{bill})
	if err != nil {
		return money.Money{}, err
	}
	return alone.bills[0].Amount, nil
}

// asked works out the open bills of a debt up to a day at least.
func (h Household) asked(account domain.Account, until time.Time) (asked, error) {
	today := dateutil.CalendarDayUTC(h.Today)
	if until = dateutil.CalendarDayUTC(until); until.Before(today) {
		until = today
	}
	if h.cache != nil {
		h.cache.mu.Lock()
		known := h.cache.asked[account.ID]
		h.cache.mu.Unlock()
		if known != nil && sameDebtTerms(known.account, &account) && (known.asked.over || !known.asked.ends.IsZero() || !known.asked.until.Before(until)) {
			return known.asked, nil
		}
	}
	payments, err := h.Payments(account)
	if err != nil {
		return asked{}, err
	}
	until = dateutil.AddMonths(dateutil.MonthStart(until), aheadOf+1).AddDate(0, 0, -1)
	out := asked{until: until, over: payments.known && payments.owed <= 0}
	if payments.known && !out.over {
		var items []domain.Recurring
		for _, item := range h.Items {
			if debt, ok := h.owing(bills.RecurringBill(item.ID)); ok && debt.ID == account.ID {
				items = append(items, item)
			}
		}
		listed := account
		if h.Lent[account.ID] {
			listed.DueDayOfMonth, listed.MinPayment = 0, money.Zero(account.Currency) // no list asks for the card itself
		}
		open, err := bills.Outstanding([]domain.Account{listed}, items, h.settledApart, today, until, h.Rates)
		if err != nil {
			return asked{}, err
		}
		late, err := h.behind([]domain.Account{listed})
		if err != nil {
			return asked{}, err
		}
		if open, err = h.withMissed(open, items); err != nil {
			return asked{}, err
		}
		if open, err = bills.Left(open, h.restApart); err != nil {
			return asked{}, err
		}
		list := bills.Sorted(late, open)
		if out, err = h.payOff(account, list); err != nil {
			return asked{}, err
		}
		out.until = until
		for _, bill := range list {
			out.whole = append(out.whole, bill.Amount)
		}
	}
	if h.cache != nil {
		interned := h.cache.monthsCache.internAccount(account)
		h.cache.mu.Lock()
		h.cache.asked[account.ID] = &cachedAsked{account: interned, asked: out}
		h.cache.mu.Unlock()
	}
	return out, nil
}

// withMissed adds to open bills the other due dates that have passed. A list has only the first of them and says how many
// more there are, but all of them are owed: the app books those that it books by itself, and the oldest are paid first.
func (h Household) withMissed(open []bills.Bill, items []domain.Recurring) ([]bills.Bill, error) {
	yesterday := dateutil.CalendarDayUTC(h.Today).AddDate(0, 0, -1)
	for _, item := range items {
		billID := bills.RecurringBill(item.ID)
		if !item.Active() || !item.Amount.IsNegative() || item.NextDue.IsZero() {
			continue
		}
		item.NextDue = dateutil.CalendarDayUTC(item.NextDue)
		for _, p := range item.OpenPayments(time.Time{}, yesterday) {
			bill := bills.Bill{AccountID: billID, Name: item.Label, Amount: absMoney(item.AmountOn(p.Scheduled)), DueDate: p.Day, Scheduled: p.Scheduled}
			if slices.ContainsFunc(open, func(other bills.Bill) bool { return other.AccountID == billID && other.Named().Equal(bill.Named()) }) {
				continue
			}
			if itself, err := h.itself(bill); err != nil {
				return nil, err
			} else if !itself && item.Autopay {
				continue // the biller collects it, so nobody has to act
			}
			if done, err := h.settledApart(billID, p.Scheduled); err != nil {
				return nil, err
			} else if !done {
				open = append(open, bill)
			}
		}
	}
	return bills.Sorted(open), nil
}

// itself reports whether the app books a due date of a bill by itself, unless it did so before and somebody took
// that back.
func (h Household) itself(bill bills.Bill) (bool, error) {
	id, repeats := bills.RecurringIDFromAccount(bill.AccountID)
	at := slices.IndexFunc(h.Items, func(item domain.Recurring) bool { return repeats && item.ID == id })
	if at < 0 || !h.Items[at].Active() || !h.Items[at].Autopost || h.Items[at].AccountID == "" {
		return false, nil
	}
	if can, err := h.canBook(h.Items[at], bill.Named()); err != nil || !can {
		return false, err
	}
	return h.untouched(id, bill.Named())
}

// untouched reports whether nobody took the booking of a due date back.
func (h Household) untouched(itemID string, due time.Time) (bool, error) {
	if h.TakenBack == nil {
		return true, nil
	}
	back, err := h.TakenBack(itemID, due)
	return !back, err
}

// canBook reports whether the app gets to a due date of a bill. It books only what is in the currency of the account that
// pays, and one that it cannot book holds up those after it, until somebody deals with it.
func (h Household) canBook(item domain.Recurring, due time.Time) (bool, error) {
	from, ok := domain.AccountByID(h.Accounts, item.AccountID)
	if !ok || from.Archived {
		return false, nil
	}
	fits := func(m money.Money) bool { return m.Currency == from.Currency }
	if fits(item.Amount) && !slices.ContainsFunc(item.PastAmounts, func(past domain.PastAmount) bool { return !fits(past.Amount) }) {
		return true, nil
	}
	for n := 0; n < maxPassed && !item.NextDue.IsZero() && !item.NextDue.After(due); n++ {
		if !fits(item.AmountOn(item.NextDue)) {
			waits, err := h.untouched(item.ID, item.NextDue)
			if err == nil && waits && h.Dealt != nil {
				waits, err = h.Dealt(bills.RecurringBill(item.ID), item.NextDue)
				waits = !waits
			}
			if err != nil || waits {
				return false, err
			}
		}
		item = item.Advance()
	}
	return true, nil
}

// stillBooking is a household in which the app goes on to book by itself what is dealt with in another one: the same household
// right before an Undo that takes the bookings back.
func (h Household) stillBooking(before Household) Household {
	out := h.Remembering()
	out.TakenBack = func(itemID string, due time.Time) (bool, error) {
		if before.Dealt != nil {
			if dealt, err := before.Dealt(bills.RecurringBill(itemID), due); err != nil || dealt {
				return false, err
			}
		}
		if h.TakenBack == nil {
			return false, nil
		}
		return h.TakenBack(itemID, due)
	}
	return out
}

// payOff pays bills one after another, each on its day, or today when that has passed and the app does not book it
// by itself, and lowers the one that
// would pay more than is owed, with the interest and the taxes that are booked with it (Book.Follow). Those
// after it ask for nothing.
func (h Household) payOff(account domain.Account, list []bills.Bill) (asked, error) {
	out := asked{bills: slices.Clone(list)}
	today := dateutil.CalendarDayUTC(h.Today)
	enough, err := h.couldPayOff(account, list)
	if err != nil || !enough {
		return out, err
	}
	rows := rowsThrough(h.Rows(account.ID), today)
	for i := range out.bills {
		bill := &out.bills[i]
		if !out.ends.IsZero() || len(out.last) > 0 && h.wentPast(*bill) {
			bill.Amount.Amount = 0
			continue
		}
		pays, known, err := h.in(bill.Amount, account.Currency)
		if err != nil {
			return asked{}, err
		}
		if !known || pays.Amount <= 0 {
			continue // nobody knows how much of the debt it pays
		}
		way, err := h.planned(*bill)
		if err != nil {
			return asked{}, err
		}
		after, amount, left, err := h.noMore(account, rows, &way, pays.Amount, i)
		if err != nil {
			return asked{}, err
		}
		if way.last {
			out.last = append(out.last, i)
		}
		if left <= 0 {
			out.ends = dateutil.CalendarDayUTC(bill.DueDate)
			all, known, err := h.settling(money.New(amount, account.Currency), bill.Amount.Currency)
			if err != nil {
				return asked{}, err
			}
			if known {
				bill.Amount.Amount = max(0, min(bill.Amount.Amount, all))
			}
			continue
		}
		rows, h = after, h.after(way)
	}
	return out, nil
}

// couldPayOff reports whether bills come to what is owed at all. Most debts are owed for years, and then there is
// nothing to work out.
func (h Household) couldPayOff(account domain.Account, list []bills.Bill) (bool, error) {
	payments, err := h.Payments(account)
	if err != nil || !payments.known {
		return false, err
	}
	sum := int64(0)
	for _, bill := range list {
		pays, known, err := h.in(bill.Amount, account.Currency)
		if err != nil {
			return false, err
		}
		if !known {
			continue
		}
		if sum, err = money.Add(sum, max(0, pays.Amount)); err != nil {
			return true, nil // more than any debt
		}
	}
	return sum >= payments.owed, nil
}

// noMore is paying for an amount that is lowered to what pays the debt off. How much interest, taxes and insurance are booked
// depends on what is paid, so what is left over or missing is taken off or added until nothing is. That can overshoot: a
// payment on a day that has passed can pay the debt off before the interest of a later month was charged. So the
// answer is looked for between the most that was not enough and the least that was. way says after it whether it is the last.
//
// Something can be left after the last one: the due dates that the app passes over then ask for nothing, so they get what
// was sent by hand, and with it come their taxes and insurance.
func (h Household) noMore(account domain.Account, rows []domain.Transaction, way *planned, amount int64, n int) (after []domain.Transaction, paid, left int64, err error) {
	way.last = way.itself
	if after, left, err = h.paying(account, rows, *way, amount, n); err == nil && left > 0 && way.last {
		more := *way
		more.last = false
		if with, still, err := h.paying(account, rows, more, amount, n); err != nil || still > 0 {
			way.last = false
			return with, amount, still, err
		}
	}
	paid = amount
	short, try, off := int64(0), amount, left
	for tries := 0; err == nil && left < 0 && paid-short > 1; tries++ {
		if try += off; tries >= byDifference || try <= short || try >= paid {
			try = short + (paid-short)/2
		}
		var with []domain.Transaction
		if with, off, err = h.paying(account, rows, *way, try, n); err != nil {
			break
		}
		if off <= 0 {
			after, paid, left = with, try, off
		} else {
			short = try
		}
	}
	return after, paid, left, err
}

// byDifference is how often noMore tries what was left over before it halves what lies between.
const byDifference = 6

// planned is how an open bill is going to be paid.
type planned struct {
	// day is today when its own has passed, unless the app books it: that is done on its own day.
	day time.Time
	// itself says that the app books it. Bills has it as paid then, so the money is for that due date and no other.
	itself bool
	bill   bills.Bill
	last   bool // it pays the debt off, as far as the app can tell before it books it
}

// planned says how a bill is going to be paid.
func (h Household) planned(bill bills.Bill) (planned, error) {
	itself, err := h.itself(bill)
	out, today := planned{day: dateutil.CalendarDayUTC(bill.DueDate), itself: itself, bill: bill}, dateutil.CalendarDayUTC(h.Today)
	if out.day.Before(today) && !itself {
		out.day = today
	}
	return out, err
}

// id is that of the entry of the payment. One that the app books names its due date with it (bookedDues).
func (w planned) id(n int) string {
	if itemID, repeats := bills.RecurringIDFromAccount(w.bill.AccountID); w.itself && repeats {
		return transfer.RowID(bills.BookingID(itemID, dateutil.CalendarDayUTC(w.bill.Named())), "in")
	}
	return "~planned-" + strconv.Itoa(n)
}

// after is the household once something was paid that way. With the last payment nothing is left for the due dates that the
// app would have booked next, and it passes them over in the same step (catchUp in the kernel).
func (h Household) after(way planned) Household {
	if !way.itself {
		return h
	}
	out := h.Remembering()
	if h.cache != nil && !way.last {
		out.cache.monthsCache = h.cache.monthsCache.copyBefore(way.bill.Named(), true)
	}
	out.tried = append(slices.Clone(h.tried), way)
	out.Dealt = func(billID string, due time.Time) (bool, error) {
		if way.is(billID, due) || h.Dealt == nil {
			return way.is(billID, due), nil
		}
		return h.Dealt(billID, due)
	}
	out.DealtOn = func(billID string, due time.Time) (time.Time, error) {
		if way.is(billID, due) {
			return way.day, nil
		}
		if h.DealtOn == nil {
			return time.Time{}, nil
		}
		return h.DealtOn(billID, due)
	}
	if way.last {
		out.Items = slices.Clone(h.Items)
		for i := range out.Items {
			out.Items[i] = out.passedOver(out.Items[i], later(way.day, dateutil.CalendarDayUTC(h.Today)))
		}
	}
	return out
}

func (w planned) is(billID string, due time.Time) bool {
	return w.itself && billID == w.bill.AccountID && dateutil.CalendarDayUTC(due).Equal(dateutil.CalendarDayUTC(w.bill.Named()))
}

// passedOver is a bill that the app books by itself, once it went on to its first due date after a day. It stays at one that
// somebody took back, and at one that somebody dealt with when nothing was booked after it.
func (h Household) passedOver(item domain.Recurring, day time.Time) domain.Recurring {
	if !item.Active() || !item.Autopost || item.AccountID == "" || item.NextDue.IsZero() {
		return item
	}
	// Preserve existing Moves while advancing NextDue during read-only payoff estimation so
	// earlier moved due dates do not retroactively shift already-booked past loan interest.
	moves := item.Moves
	out, billID, held := item, bills.RecurringBill(item.ID), false
	for range maxPassed {
		if item.DayOf(item.NextDue).After(day) || item.Ended(item.NextDue) {
			break
		}
		if h.TakenBack != nil {
			if back, err := h.TakenBack(item.ID, item.NextDue); err != nil || back {
				break
			}
		}
		if slices.ContainsFunc(h.tried, func(w planned) bool { return w.is(billID, item.NextDue) }) {
			held = false
		} else if dealt, err := h.Dealt(billID, item.NextDue); err != nil || dealt {
			held = true
		}
		if item = item.Advance(); !held {
			out = item
		}
	}
	out.Moves = moves
	return out
}

// wentPast reports whether a bill of the app went on past a due date.
func (h Household) wentPast(bill bills.Bill) bool {
	id, repeats := bills.RecurringIDFromAccount(bill.AccountID)
	return repeats && slices.ContainsFunc(h.Items, func(item domain.Recurring) bool {
		return item.ID == id && dateutil.CalendarDayUTC(bill.Named()).Before(dateutil.CalendarDayUTC(item.NextDue))
	})
}

// maxPassed is how many due dates a bill goes on at most.
const maxPassed = 400

// paying returns the entries of a debt as they are once an amount is paid, and what is owed then. That is
// below zero when it is more than what pays the debt off.
func (h Household) paying(account domain.Account, rows []domain.Transaction, way planned, amount int64, n int) (after []domain.Transaction, left int64, err error) {
	after, _, left, err = h.payingWithPlan(account, rows, way, amount, n, nil)
	return after, left, err
}

func (h Household) payingWithPlan(account domain.Account, rows []domain.Transaction, way planned, amount int64, n int, beforePlan *duePlan) (after []domain.Transaction, nextPlan *duePlan, left int64, err error) {
	convention, day, then := reconcile.ConventionFor(account), way.day, h.after(way)
	id := way.id(n)
	for strings.HasPrefix(id, "~planned-") && slices.ContainsFunc(rows, func(r domain.Transaction) bool { return r.ID == id }) {
		n++
		id = way.id(n)
	}
	payment := domain.Transaction{ID: id, AccountID: account.ID, TransferAccountID: "~planned", Date: day,
		Amount: money.New(reconcile.Stored(amount, convention), account.Currency)}
	if after, nextPlan, err = previewAddedWithPlan(account, rows, []domain.Transaction{payment}, h.now(), &h, &then, beforePlan); err != nil {
		return nil, nil, 0, err
	}
	if today := dateutil.CalendarDayUTC(h.Today); day.Before(today) {
		day = today
	}
	stored, err := ledger.BalanceThrough(account, after, day)
	if err != nil {
		return nil, nil, 0, err
	}
	stated := reconcile.Stated(stored.Amount, convention)
	if stated == math.MinInt64 {
		return nil, nil, 0, money.ErrOverflow
	}
	return after, nextPlan, -stated, nil
}

// now is the moment that it is, for telling on which day a balance was confirmed.
func (h Household) now() time.Time {
	if h.Now.IsZero() {
		return h.Today
	}
	return h.Now
}
