// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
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
	// skipped says that nobody is going to pay it. A payment close to it pays it after all, as for every bill.
	skipped bool
	// over says that somebody confirmed later what is owed on the loan (Payments.judge).
	over bool
}

// passedOver reports whether a due date was skipped and a payment of a day is not close to it.
func (a ask) passedOver(day time.Time) bool {
	apart := dateutil.DaysBetween(a.day, day)
	return a.skipped && max(apart, -apart) > billmatch.DateWindowDays
}

// month are the due dates of a debt in one calendar month, in the order in which Bills lists them. A lender asks for one
// payment a month, so together they are what Loans and Credit call the payment of that month.
type month struct {
	due  time.Time // the payment day of the debt in it, which names it
	asks []ask     // at least one
	// stand are the ids of the bills that stand for the payment.
	stand []string
	// before says that the month is from before the household had the bills that stand for the payment. added is the day on
	// which it added the last of them, or zero when that is not known.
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

// over reports whether what is owed was confirmed after the payment of the debt in a month.
func (m month) over() bool {
	return slices.ContainsFunc(m.asks, func(a ask) bool { return a.over })
}

// known reports whether something in a month was open for sure.
func (m month) known() bool { return slices.ContainsFunc(m.asks, func(a ask) bool { return a.known }) }

// settled reports whether nobody is asked for the payment of the debt in a month any more, whatever was paid for it.
func (m month) settled() bool { return m.over() || m.paidByHand() }

// paidByHand reports whether somebody dealt with the payment of the debt in a month, whatever comes on top of it.
func (m month) paidByHand() bool {
	return !slices.ContainsFunc(m.asks, func(a ask) bool { return !a.extra && !a.marked })
}

// find returns the place of a due date in a month, and -1 when it has none. The debt itself and the bill that stands
// for it are one, also when they are due on different days, and when bills that are extra come in the same month.
func (m month) find(accountID, billID string, named time.Time) int {
	if i := slices.IndexFunc(m.asks, func(a ask) bool { return a.bill == billID && a.named.Equal(named) }); i >= 0 {
		return i
	}
	if len(m.asks) == 1 && (billID == accountID || m.asks[0].bill == accountID || m.asks[0].bill == billID) {
		return 0
	}
	if billID != accountID {
		return -1
	}
	itself := -1
	for i, a := range m.asks {
		if a.extra {
			continue
		}
		if itself >= 0 {
			return -1 // several stand for it together
		}
		itself = i
	}
	return itself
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
	p.judge(&m)
	if p.months == nil {
		p.months = map[time.Time]month{}
	}
	p.months[due] = m
	return m, nil
}

// judge says of the payment of a loan in a month what follows from the day on which somebody confirmed what is owed. It
// is the one rule for the pages and for the taxes and insurance that are booked:
//
//   - Due on that day or later it is open until something pays it. That says nothing as long as no payment was ever
//     recorded: such a loan is likely paid without telling the app.
//   - Due before the last such day it is over. Nobody asks for it any more, and a payment after that day is for another
//     one (confirmedSince). The payments until then stay where they were, so that confirming moves none.
//
// A due date of a bill is open as long as the bill lists it, on whatever day that is, and also when what is owed was
// confirmed since: the household still has to deal with it. A card asks for what its statement says.
func (p *Payments) judge(m *month) {
	if len(p.confirmed) == 0 || !p.account.IsInstallment() {
		return
	}
	paid := slices.ContainsFunc(p.moves, func(m move) bool { return m.pay > 0 })
	cloned := false
	for i := range m.asks {
		a := m.asks[i]
		if a.bill != p.account.ID || a.marked {
			continue
		}
		over := a.day.Before(p.confirmed[len(p.confirmed)-1])
		known := a.known || paid && !a.day.Before(p.confirmed[0])
		if over == a.over && known == a.known {
			continue
		}
		if !cloned {
			m.asks = slices.Clone(m.asks)
			cloned = true
		}
		m.asks[i].over, m.asks[i].known = over, known
	}
}

// confirmedSince reports whether somebody said what is owed after the payment of the debt in a month was due and before a
// day. Of a payment on the day itself nobody knows which was first, and a due date that is asked for once too often is
// noticed, unlike one that is forgotten.
func (p *Payments) confirmedSince(m month, day time.Time) bool {
	return p.account.IsInstallment() && slices.ContainsFunc(m.asks, func(a ask) bool {
		return a.bill == p.account.ID && slices.ContainsFunc(p.confirmed, func(at time.Time) bool { return a.day.Before(at) && at.Before(day) })
	})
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
	if err = h.mark(&own); err != nil {
		return out, err
	}
	if !hasBill(account) || least.Amount <= 0 {
		out.asks = []ask{own}
		return out, nil
	}
	stand := h.standing(account, due, paying)
	out.stand = stand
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
		added := addedOn(paying, stand)
		listed, err := h.listedItself(account, due, added, paying, stand)
		if err != nil {
			return out, err
		}
		if !listed {
			own, out.before, out.added = beforeBills(own, paying, stand), true, added
		}
		out.asks = append(out.asks, own)
	default:
		for i := range standing {
			if own.marked && !standing[i].marked { // the debt and its bills are one
				standing[i].marked, standing[i].on, standing[i].skipped = true, own.on, own.skipped
				standing[i].kept, standing[i].itself = false, false
			}
		}
		out.asks = standing
	}
	out.asks = append(out.asks, extra...)
	slices.SortStableFunc(out.asks, func(a, b ask) int { return cmp.Or(a.day.Compare(b.day), cmp.Compare(a.bill, b.bill)) }) // as in every list of bills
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
		if err = h.mark(&a); err != nil {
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

// listedItself reports whether the payment of a debt in a month without its bills was listed on its own day, as that of a debt
// without bills. A card without a payment of its own never is. Another debt was when the household had the bills by then, and
// they begin later. When that is so for the month in which it added them, it paid by those days before as well: else the last
// payment before the bills would count for the month after it.
func (h Household) listedItself(account domain.Account, due, added time.Time, paying []domain.Recurring, stand []string) (bool, error) {
	if added.IsZero() || h.Lent[account.ID] {
		return false, nil
	}
	if !due.Before(added) {
		return true, nil
	}
	first := ofDebt(account, added)
	if first.Before(added) {
		return false, nil
	}
	for _, item := range paying {
		if !slices.Contains(stand, item.ID) {
			continue
		}
		if asks, err := h.asksOf(item, first); err != nil || len(asks) > 0 {
			return false, err
		}
	}
	return true, nil
}

// beforeBills is the payment of a debt in a month before the bills begin that stand for it later. It asks for what the
// lender does, on the last day on which the bills would have come, and got what a single one comes to.
func beforeBills(own ask, paying []domain.Recurring, stand []string) ask {
	last := time.Time{}
	for _, item := range paying {
		if !slices.Contains(stand, item.ID) {
			continue
		}
		if days := inMonthOf(item, own.named); len(days) > 0 {
			last = later(last, days[len(days)-1])
			if len(stand) == 1 {
				own.upTo = absMoney(item.AmountOn(days[0]))
			}
		}
	}
	if !last.IsZero() {
		own.day = last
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

// mark says whether somebody dealt with a due date, and on which day it was paid (DealtOn).
func (h Household) mark(a *ask) (err error) {
	if h.Dealt == nil {
		return nil
	}
	if a.marked, err = h.Dealt(a.bill, a.named); err == nil && a.marked && h.DealtOn != nil {
		a.on, err = h.DealtOn(a.bill, a.named)
		a.skipped = a.on.IsZero()
	}
	return err
}
