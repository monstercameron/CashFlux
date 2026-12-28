// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ask is one due date on which a household is asked for money for a debt: of a bill that pays it, or of the payment
// of the debt itself.
type ask struct {
	// bill is the id that lists have for it, and named the day in its rhythm. Together they name it.
	bill  string
	named time.Time
	// day is the one on which it is due, which is another one when somebody moved it.
	day    time.Time
	amount money.Money
	// upTo is what late money fills it up to. It differs from amount only for a due date from before the bill of the
	// household begins: that one asked for the payment of the debt, and was paid with what the bill comes to.
	upTo money.Money
	// kept says that a bill lists it until somebody deals with it, however late that is. The payment of a debt itself
	// is only asked for until the next one is due. known says that it was open for sure, also when the entries of the
	// debt begin later.
	kept, known bool
	// extra says that it is of a bill for something on top of the payment of the debt.
	extra bool
	// itself says that the app is going to book it. No other payment is for it.
	itself bool
	// marked says that somebody dealt with it, on a day, or on a zero one when it was skipped.
	marked bool
	on     time.Time
}

// month are the due dates of a debt in one calendar month, by day, the payment of the debt first. A lender asks for one
// payment a month, so together they are what Loans and Credit call the payment of that month.
type month struct {
	due  time.Time // the payment day of the debt in it, which names it
	asks []ask     // at least one
	// before says that the bills that stand for the payment begin later. added is the day on which the household added
	// the last of them, or zero when that is not known.
	before bool
	added  time.Time
}

// settledLater reports whether money of a day is for a due date that somebody marked as paid when the month after it was
// due already. Without this it would count for the month in whose days it came, and one payment would settle two. A due
// date of a bill got all money until then, because it was the oldest one that was open. The payment of a debt itself was
// not asked for any more, so only the money of that day settled it.
func (a ask) settledLater(day time.Time, accountID string, after month) bool {
	if !a.marked || a.on.IsZero() || a.on.Before(after.first()) {
		return false
	}
	return a.on.Equal(day) || a.bill != accountID && day.Before(a.on)
}

func (m month) first() time.Time {
	return slices.MinFunc(m.asks, func(a, b ask) int { return a.day.Compare(b.day) }).day
}
func (m month) last() time.Time {
	return slices.MaxFunc(m.asks, func(a, b ask) int { return a.day.Compare(b.day) }).day
}

// marked reports whether somebody dealt with all of a month.
func (m month) marked() bool {
	return !slices.ContainsFunc(m.asks, func(a ask) bool { return !a.marked })
}

// paidByHand reports whether somebody dealt with the payment of the debt in a month, whatever comes on top of it.
func (m month) paidByHand() bool {
	return !slices.ContainsFunc(m.asks, func(a ask) bool { return !a.extra && !a.marked })
}

// find returns the place of a due date in a month, and -1 when it has none. The debt itself and the bill that stands
// for it are one, also when they are due on different days.
func (m month) find(accountID, billID string, named time.Time) int {
	if i := slices.IndexFunc(m.asks, func(a ask) bool { return a.bill == billID && a.named.Equal(named) }); i >= 0 {
		return i
	}
	if len(m.asks) == 1 && (billID == accountID || m.asks[0].bill == accountID || m.asks[0].bill == billID) {
		return 0
	}
	return -1
}

// month returns the due dates of the month that a payment day of the debt names.
func (p *Payments) month(due time.Time) (month, error) {
	p.monthMu.Lock()
	defer p.monthMu.Unlock()
	if m, ok := p.months[due]; ok {
		return m, nil
	}
	read := p.read
	if read == nil {
		read = p.alone
	}
	m, err := read(due)
	if err != nil {
		return month{}, err
	}
	if p.months == nil {
		p.months = map[time.Time]month{}
	}
	p.months[due] = m
	return m, nil
}

// alone is the month of a debt of which no bill is known.
func (p *Payments) alone(due time.Time) (month, error) {
	least := money.New(p.least(due), p.account.Currency)
	own := ask{bill: p.account.ID, named: due, day: due, amount: least, upTo: least, known: !p.knownFrom.IsZero() && !due.Before(p.knownFrom)}
	if p.settled != nil {
		var err error
		if own.marked, err = p.settled(due); err != nil {
			return month{}, err
		}
	}
	return month{due: due, asks: []ask{own}}, nil
}

// payingBills are the bills of a household that pay a debt, whatever they come to.
func (h Household) payingBills(account domain.Account) []domain.Recurring {
	payers := h.payers()
	standIn, stands := h.Item(account)
	var out []domain.Recurring
	for _, item := range h.Items {
		debt, pays := payers.Debt(item.ID)
		if item.Active() && item.Amount.IsNegative() && item.Label != "" && !item.NextDue.IsZero() && (pays && debt.ID == account.ID || stands && standIn.ID == item.ID) {
			item.NextDue = dateutil.CalendarDayUTC(item.NextDue)
			out = append(out, item)
		}
	}
	return out
}

// monthOf returns the due dates of a debt in the month of one of its payment days: those of the bills that stand for its
// payment, or else that payment, and those of bills that are extra. paying are the bills that pay it.
func (h Household) monthOf(account domain.Account, due time.Time, paying []domain.Recurring) (month, error) {
	least := money.New(leastOn(account, due), account.Currency)
	out := month{due: due}
	own := ask{bill: account.ID, named: due, day: due, amount: least, upTo: least}
	var err error
	if own.marked, own.on, err = h.markedOn(account.ID, due); err != nil {
		return out, err
	}
	if !hasBill(account) {
		out.asks = []ask{own}
		return out, nil
	}
	stand := h.standing(account, due, paying)
	var standing, extra []ask
	for _, item := range paying {
		stands := slices.Contains(stand, item.ID)
		asks, err := h.asksOf(item, due)
		if err != nil {
			return out, err
		}
		if stands {
			standing = append(standing, asks...)
		} else {
			for _, a := range asks {
				a.extra = true
				extra = append(extra, a)
			}
		}
	}
	switch {
	case len(stand) == 0:
		out.asks = append(out.asks, own)
	case len(standing) == 0:
		own = h.beforeBills(own, due, paying, stand)
		out.before, out.added, out.asks = true, addedOn(paying, stand), append(out.asks, own)
	default:
		for i := range standing {
			if own.marked && !standing[i].marked { // the debt and its bills are one
				standing[i].marked, standing[i].on = true, own.on
				standing[i].kept, standing[i].itself = false, false
			}
		}
		out.asks = standing
	}
	out.asks = append(out.asks, extra...)
	rank := func(a ask) int {
		if a.bill == account.ID {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out.asks, func(a, b ask) int {
		return cmp.Or(a.day.Compare(b.day), rank(a)-rank(b), cmp.Compare(b.amount.Amount, a.amount.Amount), cmp.Compare(a.bill, b.bill))
	})
	return out, nil
}

// standing are the ids of the bills that stand for the payment of a debt in the month of a payment day.
func (h Household) standing(account domain.Account, due time.Time, paying []domain.Recurring) []string {
	if item, ok := h.ItemIn(account, due); ok {
		return []string{item.ID}
	}
	var out []string
	for _, item := range h.payers().In(due).Covering(account.ID) {
		if slices.ContainsFunc(paying, func(other domain.Recurring) bool { return other.ID == item.ID }) {
			out = append(out, item.ID)
		}
	}
	return out
}

// asksOf returns the due dates of a bill in the month of a day that it lists, or that somebody dealt with.
func (h Household) asksOf(item domain.Recurring, due time.Time) ([]ask, error) {
	billID := bills.RecurringBill(item.ID)
	var out []ask
	for _, named := range inMonthOf(item, due) {
		amount, err := item.AmountOn(named).AbsChecked()
		if err != nil {
			return nil, err
		}
		a := ask{bill: billID, named: named, day: dateutil.CalendarDayUTC(item.DayOf(named)), amount: amount, upTo: amount}
		if a.marked, a.on, err = h.markedOn(billID, named); err != nil {
			return nil, err
		}
		if a.kept = !named.Before(item.NextDue); !a.kept && !a.marked {
			continue // from before the bill, so nobody was asked for it
		}
		a.known = a.kept
		if a.kept = a.kept && !a.marked; a.kept {
			if a.itself, err = h.itself(bills.Bill{AccountID: billID, DueDate: named}); err != nil {
				return nil, err
			}
		}
		out = append(out, a)
	}
	return out, nil
}

// inMonthOf returns the days in the rhythm of a bill in the calendar month of a day.
func inMonthOf(item domain.Recurring, day time.Time) []time.Time {
	from := dateutil.MonthStart(dateutil.CalendarDayUTC(day))
	out := item.DueDates(from, dateutil.AddMonths(from, 1).AddDate(0, 0, -1))
	for i := range out {
		out[i] = dateutil.CalendarDayUTC(out[i])
	}
	return out
}

// beforeBills is the payment of a debt in a month before the bills begin that stand for it later. It asks for what the
// lender does, on the day on which the bills would have come, and got what they come to.
func (h Household) beforeBills(own ask, due time.Time, paying []domain.Recurring, stand []string) ask {
	if len(stand) != 1 {
		return own
	}
	i := slices.IndexFunc(paying, func(item domain.Recurring) bool { return item.ID == stand[0] })
	if days := inMonthOf(paying[i], due); len(days) > 0 {
		own.day = days[len(days)-1]
		own.upTo = paying[i].AmountOn(days[0]).Abs()
	}
	return own
}

func addedOn(paying []domain.Recurring, stand []string) time.Time {
	added := time.Time{}
	for _, item := range paying {
		if slices.Contains(stand, item.ID) && !item.CreatedAt.IsZero() {
			added = later(added, dateutil.CalendarDayUTC(item.CreatedAt))
		}
	}
	return added
}

// markedOn reports whether somebody dealt with a due date of a bill, and on which day it was paid (DealtOn).
func (h Household) markedOn(billID string, named time.Time) (marked bool, on time.Time, err error) {
	if h.Dealt == nil {
		return false, on, nil
	}
	if marked, err = h.Dealt(billID, named); err == nil && marked && h.DealtOn != nil {
		on, err = h.DealtOn(billID, named)
	}
	return marked, on, err
}
