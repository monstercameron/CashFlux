// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Which due dates an interest entry stands for:
//
// An entry has the day of the payment that it came with, in every version. Its name says less. Today it is the month of
// the due date. Older versions took the month of the payment, booked once for each calendar month with a payment, and
// charged the calendar months since the payment before it. So the day comes first here and the name last, for an entry
// that has no payment on its day any more.
//
// The version that went by calendar months can have charged more months than there are due dates up to its payment: for a
// payment of March 3 that was due on February 15 it charged February and March. The amount says so. Such an entry stands
// for the next due dates as well, and so does one that came with a payment that is only a part of a due date that has
// its interest. Nothing is charged for those again, and nothing of it is changed until something before it is.
//
// An Undo leaves the entries as they were, also when it hands a due date back that the app was going to book. A payment that
// was for the next due date is then for this one. Its entry stands for what it was charged for, up to the due date in its name.

// claim is an interest entry that looks for its anchor.
type claim struct {
	at        int // its place in Book.Rows
	key       string
	day       time.Time
	protected bool
	taken     bool
}

// named reports whether the name of an entry can be the one that older versions gave it: the month of its day.
func (c claim) named() bool { return c.key == MonthOf(c.day) }

// claims are the interest entries in the order in which they look for an anchor.
func (b *Book) claims(interestIDs []string, rowByID map[string]int) []claim {
	prefix := InterestPrefix + b.Account.ID + "-"
	claims := make([]claim, 0, len(interestIDs))
	for _, id := range interestIDs {
		row := b.Rows[rowByID[id]]
		claims = append(claims, claim{at: rowByID[id], key: id[len(prefix):], day: dateutil.CalendarDayUTC(row.Date), protected: Protected(row)})
	}
	// One that never moves goes first, so that a second one for the same is the one that is dropped. Then the plain name
	// comes before those with something added to it.
	slices.SortStableFunc(claims, func(x, y claim) int {
		if x.protected != y.protected {
			if x.protected {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(shareRank(x.key), shareRank(y.key)), cmp.Compare(x.key, y.key))
	})
	return claims
}

// claimInterestIndexed matches the interest entries with the anchors, and returns those that an older version booked
// with another payment for a due date that has its interest, by day.
func (b *Book) claimInterestIndexed(anchors []interestAnchor, interestIDs []string, rowByID map[string]int) (extra []string) {
	if len(interestIDs) == 0 {
		return nil
	}
	claims := b.claims(interestIDs, rowByID)
	byDay, byMonth := map[time.Time][]*claim{}, map[string][]*claim{}
	for i := range claims {
		c := &claims[i]
		byDay[c.day] = append(byDay[c.day], c)
		byMonth[monthOfKey(c.key)] = append(byMonth[monthOfKey(c.key)], c)
	}
	take := func(a *interestAnchor, from []*claim, fits func(*claim) bool) {
		if a.entry != "" {
			return
		}
		if i := slices.IndexFunc(from, func(c *claim) bool { return !c.taken && fits(c) }); i >= 0 {
			from[i].taken, a.entry = true, b.Rows[from[i].at].ID
		}
	}
	whatever := func(*claim) bool { return true }
	// Two payments of a day can be the first ones for two due dates. With an entry for each, the names tell which is
	// which. An older version booked one for both, and it stands for the first of them.
	onDay := map[time.Time]int{}
	for i := range anchors {
		onDay[dateutil.CalendarDayUTC(anchors[i].payment.Date)]++
	}
	for _, older := range []bool{false, true} {
		for i := range anchors {
			a, on := &anchors[i], dateutil.CalendarDayUTC(anchors[i].payment.Date)
			take(a, byDay[on], func(c *claim) bool {
				return monthOfKey(c.key) == a.key && c.named() == older && (!older || len(byDay[on]) >= onDay[on])
			})
		}
	}
	// What is left on a day in the end has a payment that is only a part of a due date with its interest.
	part := map[time.Time]bool{}
	for _, at := range rowByID {
		if row := &b.Rows[at]; b.IsPayment(row) {
			part[dateutil.CalendarDayUTC(row.Date)] = true
		}
	}
	for i := range anchors {
		on := dateutil.CalendarDayUTC(anchors[i].payment.Date)
		take(&anchors[i], byDay[on], whatever)
		delete(part, on)
	}
	for i := range anchors {
		for _, row := range anchors[i].from {
			take(&anchors[i], byDay[dateutil.CalendarDayUTC(row.Date)], whatever)
		}
	}
	older := func(c *claim) bool { return !c.taken && part[c.day] && (c.named() || !c.protected) }
	for i := range anchors {
		take(&anchors[i], byMonth[anchors[i].key], func(c *claim) bool { return !older(c) })
	}
	for i := range anchors {
		take(&anchors[i], byMonth[MonthOf(anchors[i].payment.Date)], func(c *claim) bool { return !older(c) && c.named() })
	}
	slices.SortStableFunc(claims, func(x, y claim) int { return x.day.Compare(y.day) })
	for i := range claims {
		if older(&claims[i]) {
			extra = append(extra, b.Rows[claims[i].at].ID)
		}
	}
	return extra
}

// monthsMore returns for how many months an entry was charged on top of some due dates, those that its payment is the
// first one for. Its amount tells, when it is that of more months to within a quarter of one. It can be so in three ways:
//
//   - An older version charged the calendar months since the payment before it.
//   - The entry never changes, because it was matched with a statement, and a due date that it was charged for has the
//     interest of an earlier payment by now.
//   - Its name is that of a later due date, which its payment was for until an Undo handed an earlier one back.
//
// Any other amount leaves two readings, and then the entry stands for its own due dates and nothing else.
func (p *duePlan) monthsMore(entry domain.Transaction, dues ...time.Time) int {
	b, day := p.book, dateutil.CalendarDayUTC(entry.Date)
	matched := Protected(entry) && entry.ShareSource != domain.ShareByPerson
	older := entry.ID == ShareID(InterestPrefix, b.Account.ID, day) && p.paidOn(day)
	most := 0
	if older {
		most = p.calendarMonths(day)
	}
	if matched {
		most = max(most, len(dues)+1)
	}
	if len(dues) > 0 {
		most = max(most, len(dues)+b.monthsAhead(entry, dues[len(dues)-1]))
	}
	if most <= len(dues) {
		return 0
	}
	before, err := balanceBeforeDay(b, day, "")
	if err != nil {
		return 0
	}
	owed, is := -reconcile.Stated(before, b.convention), -b.Stated(entry)
	apr := b.Account.RateAPROnOrZero(day) // the older versions knew one rate
	one, err := Interest(owed, apr, 1)
	if err != nil || one <= 0 || is/one > int64(most) {
		return 0
	}
	months := int((is + one/2) / one)
	if months <= len(dues) || months > most {
		return 0
	}
	rates := make([]float64, len(dues)) // float: as the account stores them
	for i, due := range dues {
		rates[i] = b.Account.RateAPROnOrZero(due)
	}
	few, err := InterestAt(owed, rates)
	if err != nil {
		return 0
	}
	many, err := Interest(owed, apr, months)
	if off := max(is-many, many-is); err != nil || off > one/4 || off >= max(is-few, few-is) {
		return 0
	}
	return months - len(dues)
}

// monthsAhead returns how many due dates after another one the name of an entry is.
func (b *Book) monthsAhead(entry domain.Transaction, due time.Time) int {
	key, ok := ShareMonthOf(InterestPrefix, b.Account.ID, entry.ID)
	if !ok {
		return 0
	}
	named, err := time.Parse("2006-01", monthOfKey(key))
	if err != nil {
		return 0
	}
	return max(0, Months(due, named))
}

// calendarMonths returns how many months an older version charged a payment on a day for: the calendar months since the
// payment before it, or since what is owed was confirmed, and one at least.
func (p *duePlan) calendarMonths(day time.Time) int {
	since := p.book.confirmedBy(day)
	if i, _ := slices.BinarySearchFunc(p.paidDays(), day, time.Time.Compare); i > 0 {
		since = later(since, p.payDays[i-1])
	}
	if since.IsZero() {
		return 1
	}
	return max(1, Months(since, day))
}

// paidDays are the days with a payment, in order.
func (p *duePlan) paidDays() []time.Time {
	if p.payDays == nil {
		for i := range p.book.Rows {
			if row := &p.book.Rows[i]; p.book.IsPayment(row) {
				p.payDays = append(p.payDays, dateutil.CalendarDayUTC(row.Date))
			}
		}
		slices.SortFunc(p.payDays, time.Time.Compare)
	}
	return p.payDays
}

func (p *duePlan) paidOn(day time.Time) bool {
	_, found := slices.BinarySearchFunc(p.paidDays(), day, time.Time.Compare)
	return found
}

// recordExtra counts the entries without an anchor that came before the day of one, or all of them after the last one.
func (d *dueLedger) recordExtra(idx int) {
	for ; d.extraAt < len(d.extra); d.extraAt++ {
		entry := d.extra[d.extraAt]
		if idx < len(d.anchors) && !dateutil.CalendarDayUTC(entry.Date).Before(dateutil.CalendarDayUTC(d.anchors[idx].payment.Date)) {
			return
		}
		d.bookedPayMonth[MonthOf(entry.Date)] = true
		d.chargeAhead(entry, interestAnchor{}, 1+d.monthsMore(entry, entry.Date))
	}
}

// chargeAhead notes that an entry stands for more due dates than those of its anchor: for the next ones after it that
// nothing was charged for.
func (d *dueLedger) chargeAhead(entry domain.Transaction, a interestAnchor, months int) {
	day := dateutil.CalendarDayUTC(entry.Date)
	conf := d.book.confirmedBy(day)
	var firstAfter time.Time
	if !conf.IsZero() {
		firstAfter = d.book.firstDueAfter(conf)
	}
	due := later(later(d.earliestDue, d.firstOrig), firstAfter)
	if !a.due.IsZero() {
		due = later(due, bills.NextDue(d.dueDay, a.due.AddDate(0, 0, 1)))
	}
	for ; months > 0; due = bills.NextDue(d.dueDay, due.AddDate(0, 0, 1)) {
		if !d.isCharged(due, conf, firstAfter) {
			d.chargedSoft[due], d.by[due] = day, entry.ID
			months--
		}
	}
}

// entriesByDue returns the entry that stands for each due date.
func (p *duePlan) entriesByDue() map[time.Time]string {
	p.ledger.advanceTo(len(p.anchors))
	return p.ledger.by
}

// changedFrom returns the first day that changes touch. It is zero when all of the interest is worked out anew, and also
// when the lender charged something, because that can be for a due date after its payment.
func (b *Book) changedFrom(changes []Change, scope Scope) time.Time {
	if scope.All {
		return time.Time{}
	}
	from := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	if scope.From != "" {
		at, err := time.Parse("2006-01", monthOfKey(scope.From))
		if err != nil {
			return time.Time{}
		}
		from = at
	}
	for _, c := range changes {
		if !AffectsShares(c) {
			continue
		}
		for _, row := range []*domain.Transaction{c.Before, c.After} {
			if row == nil || row.AccountID != b.Account.ID {
				continue
			}
			if b.IsCharge(*row) {
				return time.Time{}
			}
			if day := dateutil.CalendarDayUTC(row.Date); day.Before(from) {
				from = day
			}
		}
	}
	return from
}

// touchDueFrom notes that the terms of the due dates from a month on are others. They can have been paid before it.
func (d *interestDelta) touchDueFrom(month string, anchors []interestAnchor) {
	for _, a := range anchors {
		if month != "" && a.key >= monthOfKey(month) {
			d.touchDay(a.payment)
		}
	}
}

// touchDay notes that a payment is for other due dates than before.
func (d *interestDelta) touchDay(payment domain.Transaction) {
	if day := dateutil.CalendarDayUTC(payment.Date); day.Before(d.from) {
		d.from = day
	}
}

// leaves reports whether nothing was changed on a day or before it. Whatever was booked then stays, by whichever version.
func (d *interestDelta) leaves(day time.Time) bool {
	return dateutil.CalendarDayUTC(day).Before(d.from)
}

// claimed reports whether an entry has a payment, whatever month is in its name.
func (p *duePlan) claimed(id string) bool {
	return slices.Contains(p.extra, id) || slices.ContainsFunc(p.anchors, func(a interestAnchor) bool { return a.entry == id })
}

// passOn gives an entry whose payment became a second one to the first payment of the due date in its name, with what
// somebody noted on it. That is for a change that reaches it: after an Undo it stays with its own payment.
func (p *duePlan) passOn(d interestDelta) {
	p.extra = slices.DeleteFunc(p.extra, func(id string) bool {
		entry := p.book.Rows[p.findRow(id)]
		month, _ := ShareMonthOf(InterestPrefix, p.book.Account.ID, id)
		if d.leaves(entry.Date) || month == MonthOf(entry.Date) {
			return false
		}
		i := slices.IndexFunc(p.anchors, func(a interestAnchor) bool { return a.key == month && a.entry == "" && !d.skipped[a.due] })
		if i < 0 {
			return false
		}
		p.anchors[i].entry = id
		return true
	})
}

// protects reports whether an entry of the plan never moves.
func (p *duePlan) protects(id string) bool {
	i := p.findRow(id)
	return i >= 0 && Protected(p.book.Rows[i])
}

// skippedDues returns the due dates that no entry stands for because an earlier payment of the same month has one. The
// next payment that is charged pays for them.
func (p *duePlan) skippedDues() map[time.Time]bool {
	out := map[time.Time]bool{}
	for i, a := range p.anchors {
		if a.entry != "" || !p.legacySameMonthSkipped(i) {
			continue
		}
		if c, err := p.chargeAt(i, ""); err == nil && c.amount > 0 { // else it was free, or an entry stands for it
			out[a.due] = true
		}
	}
	return out
}
