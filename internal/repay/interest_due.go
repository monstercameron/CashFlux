// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Every due date of a loan with a due day costs one month of interest, at the rate that counts on
// that due date, whoever pays it when. A payment carries the interest of the due dates that nothing
// has been charged for yet, up to and including the one it is for (Payments.allocate). After a
// balance was confirmed or a loan was added, the first due date after that day is the first one
// that costs interest. Already-booked entries keep their ids.

// byDue reports whether interest on this loan follows its due dates rather than calendar months.
func (b *Book) byDue() bool { return b.Account.DueDayOfMonth > 0 }

// interestAnchor is one payment that carries interest for one or more due dates, from firstDue up to due.
type interestAnchor struct {
	firstDue time.Time            // earliest due date whose first payment is payment
	due      time.Time            // latest due date whose first payment is payment
	key      string               // canonical due month MonthOf(due), e.g. "2027-01"
	payment  domain.Transaction   // earliest payment assigned to due
	from     []domain.Transaction // all payments assigned to due
	entry    string               // ID of existing interest entry claimed by this anchor, or ""
}

// interestPayments builds the Payments of the loan using the exact same Payments.allocate as every page,
// so there is one answer to which due date each payment is for.
func (b *Book) interestPayments(pays []domain.Transaction) *Payments {
	p := &Payments{account: b.Account, confirmed: b.confirmations}
	for _, row := range pays {
		p.moves = append(p.moves, move{id: row.ID, day: dateutil.CalendarDayUTC(row.Date), in: b.Stated(row), pay: b.Stated(row)})
	}
	p.first = p.moves[0].day
	for _, row := range b.Rows {
		if at := dateutil.CalendarDayUTC(row.Date); at.Before(p.first) {
			p.first = at
		}
	}
	if b.home != nil {
		b.home.asks(p, b.Account, b.Rows)
	}
	return p
}

// interestAnchors maps the loan's payments to the due dates that carry interest, in order of
// payment day (and then due date), and claims any existing interest entries without rewriting them.
func (b *Book) interestAnchors() ([]interestAnchor, error) {
	var pays []domain.Transaction
	for _, row := range b.Rows {
		if b.IsPayment(&row) {
			pays = append(pays, row)
		}
	}
	if len(pays) == 0 {
		return nil, nil
	}
	slices.SortFunc(pays, ComparePayments)
	p := b.interestPayments(pays)
	alloc, err := p.allocate()
	if err != nil {
		return nil, err
	}
	out := b.anchorsFromAlloc(alloc, p.passed)
	b.claimInterest(out)
	return out, nil
}

func (b *Book) anchorsFromAlloc(alloc map[time.Time]monthShare, passed map[string]time.Time) []interestAnchor {
	byDue := map[time.Time][]piece{}
	for due, share := range alloc {
		for _, x := range share.pieces {
			target := due
			if passed[x.id].Equal(due) {
				target = previous(b.Account.DueDayOfMonth, due)
			}
			byDue[target] = append(byDue[target], x)
		}
	}
	var out []interestAnchor
	byPay := map[string]int{}
	for _, due := range slices.SortedFunc(maps.Keys(byDue), time.Time.Compare) {
		from := b.uniqueRows(byDue[due])
		if len(from) == 0 {
			continue
		}
		slices.SortFunc(from, ComparePayments)
		first := from[0]
		if idx, ok := byPay[first.ID]; ok {
			out[idx].due, out[idx].key = due, MonthOf(due)
			out[idx].from = appendUniqueRows(out[idx].from, from)
			continue
		}
		byPay[first.ID] = len(out)
		out = append(out, interestAnchor{firstDue: due, due: due, key: MonthOf(due), payment: first, from: from})
	}
	slices.SortFunc(out, func(x, y interestAnchor) int {
		return cmp.Or(
			dateutil.CalendarDayUTC(x.payment.Date).Compare(dateutil.CalendarDayUTC(y.payment.Date)),
			x.due.Compare(y.due),
			strings.Compare(x.payment.ID, y.payment.ID),
		)
	})
	return out
}

func (b *Book) uniqueRows(pieces []piece) []domain.Transaction {
	var out []domain.Transaction
	seen := map[string]bool{}
	for _, x := range pieces {
		if !seen[x.id] {
			if idx := b.Find(x.id); idx >= 0 {
				seen[x.id] = true
				out = append(out, b.Rows[idx])
			}
		}
	}
	return out
}

func appendUniqueRows(dst, src []domain.Transaction) []domain.Transaction {
	for _, row := range src {
		if !slices.ContainsFunc(dst, func(other domain.Transaction) bool { return other.ID == row.ID }) {
			dst = append(dst, row)
		}
	}
	return dst
}

// claimInterest matches existing interest entries to anchors without renaming legacy ids.
func (b *Book) claimInterest(anchors []interestAnchor) {
	prefix := InterestPrefix + b.Account.ID + "-"
	var entries []string
	for _, row := range b.Rows {
		if strings.HasPrefix(row.ID, prefix) {
			entries = append(entries, row.ID)
		}
	}
	slices.Sort(entries)
	taken := map[string]bool{}
	for _, fits := range []func(interestAnchor, domain.Transaction, string) bool{
		func(a interestAnchor, e domain.Transaction, key string) bool {
			return key == a.key && sameDay(e, a.payment)
		},
		func(a interestAnchor, _ domain.Transaction, key string) bool { return key == a.key },
		func(a interestAnchor, e domain.Transaction, key string) bool {
			return key == MonthOf(a.payment.Date) && sameDay(e, a.payment)
		},
		func(a interestAnchor, e domain.Transaction, key string) bool {
			return slices.ContainsFunc(a.from, func(row domain.Transaction) bool { return key == MonthOf(row.Date) && sameDay(e, row) })
		},
		func(a interestAnchor, _ domain.Transaction, key string) bool { return key == MonthOf(a.payment.Date) },
	} {
		for i := range anchors {
			if anchors[i].entry != "" {
				continue
			}
			for _, id := range entries {
				if taken[id] {
					continue
				}
				entry := b.Rows[b.Find(id)]
				key, _ := strings.CutPrefix(id, prefix)
				if fits(anchors[i], entry, key) {
					anchors[i].entry, taken[id] = id, true
					break
				}
			}
		}
	}
}

// firstDueAfter returns the first due date strictly after confirmed (and on or after OriginationDate).
func (b *Book) firstDueAfter(confirmed time.Time) time.Time {
	from := confirmed.AddDate(0, 0, 1)
	if !b.Account.OriginationDate.IsZero() {
		if orig := dateutil.CalendarDayUTC(b.Account.OriginationDate); orig.After(from) {
			from = orig
		}
	}
	return bills.NextDue(b.Account.DueDayOfMonth, from)
}

// confirmedBy returns the latest confirmation day on or before day, or zero when there is none.
func (b *Book) confirmedBy(day time.Time) time.Time {
	var best time.Time
	for _, c := range b.confirmations {
		if !c.After(day) && c.After(best) {
			best = c
		}
	}
	return best
}

// legacySameMonthSkipped reports whether anchors[idx] has no booked interest entry because the
// earlier calendar-month rule could not book a second entry in that payment's calendar month (an
// earlier anchor in the same calendar month already carries an entry).
func (b *Book) legacySameMonthSkipped(anchors []interestAnchor, idx int) bool {
	if anchors[idx].entry != "" {
		return false
	}
	payMonth := MonthOf(anchors[idx].payment.Date)
	for k := range idx {
		if anchors[k].entry != "" && MonthOf(anchors[k].payment.Date) == payMonth {
			return true
		}
	}
	return false
}

// dueDatesFor walks anchors up to targetIdx and returns the missed due dates before anchors[targetIdx].due
// and whether anchors[targetIdx].due itself is still uncharged and eligible to cost interest.
func (b *Book) dueDatesFor(anchors []interestAnchor, targetIdx int) (missed []time.Time, own bool) {
	dueDay := b.Account.DueDayOfMonth
	var firstOrig time.Time
	if !b.Account.OriginationDate.IsZero() {
		firstOrig = bills.NextDue(dueDay, dateutil.CalendarDayUTC(b.Account.OriginationDate))
	}
	targetDay := dateutil.CalendarDayUTC(anchors[targetIdx].payment.Date)
	targetConf := b.confirmedBy(targetDay)
	var targetFirstAfter time.Time
	if !targetConf.IsZero() {
		targetFirstAfter = b.firstDueAfter(targetConf)
	}
	charged := map[time.Time]bool{}
	var earliestDue time.Time
	for i := 0; i <= targetIdx; i++ {
		day := dateutil.CalendarDayUTC(anchors[i].payment.Date)
		target := anchors[i].due
		conf := b.confirmedBy(day)
		var firstCost time.Time
		if !conf.IsZero() {
			firstCost = b.firstDueAfter(conf)
		}
		if !firstOrig.IsZero() && (firstCost.IsZero() || firstCost.Before(firstOrig)) {
			firstCost = firstOrig
		}
		// A due date ON the confirmation day itself still costs interest when a payment is assigned
		// to it (matching Payments.judge and Book.confirmedAfter), while missed earlier due dates
		// before a later payment only start strictly after confirmation.
		if charged[target] || (!conf.IsZero() && target.Before(conf)) || (!firstOrig.IsZero() && target.Before(firstOrig)) {
			if i == targetIdx {
				return nil, false
			}
			continue
		}
		start := target
		if !anchors[i].firstDue.IsZero() && anchors[i].firstDue.Before(start) {
			start = anchors[i].firstDue
		}
		if !conf.IsZero() {
			start = firstCost
		} else {
			if !earliestDue.IsZero() && earliestDue.Before(start) {
				start = earliestDue
			}
			if !firstOrig.IsZero() && start.Before(firstOrig) {
				start = firstOrig
			}
		}
		var m []time.Time
		for d := start; d.Before(target); d = bills.NextDue(dueDay, d.AddDate(0, 0, 1)) {
			if !charged[d] && !d.After(day) {
				m = append(m, d)
			}
		}
		if i == targetIdx {
			return m, true
		}
		for _, d := range m {
			charged[d] = true
		}
		// An earlier anchor without a booked entry did not charge its due date when the legacy
		// calendar-month rule skipped a second entry in that month, or when a later confirmation
		// suppressed booking an early payment for a post-confirmation due date.
		suppressedByConf := anchors[i].entry == "" && !targetFirstAfter.IsZero() &&
			day.Before(targetConf) && !target.Before(targetFirstAfter)
		if !b.legacySameMonthSkipped(anchors, i) && !suppressedByConf {
			charged[target] = true
		}
		if earliestDue.IsZero() || start.Before(earliestDue) {
			earliestDue = start
		}
	}
	return nil, false
}

// owedBeforeAnchor returns what is owed right before anchors[idx] is charged. When an earlier anchor
// shares the exact same payment day, its payments and booked shares on that day apply first.
func (b *Book) owedBeforeAnchor(anchors []interestAnchor, idx int) (int64, error) {
	day := dateutil.CalendarDayUTC(anchors[idx].payment.Date)
	before, err := ledger.BalanceThrough(b.Account, b.Rows, day.AddDate(0, 0, -1))
	if err != nil {
		return 0, err
	}
	stated := reconcile.Stated(before.Amount, b.convention)
	sameDayPrior := 0
	for j := range idx {
		if sameDay(anchors[j].payment, anchors[idx].payment) {
			sameDayPrior++
		}
	}
	if sameDayPrior == 0 {
		return money.Neg(stated)
	}
	return b.owedAfterSameDay(stated, anchors, idx)
}

func (b *Book) owedAfterSameDay(stated int64, anchors []interestAnchor, idx int) (int64, error) {
	counted := map[string]bool{}
	completed := 0
	for j := range idx {
		if !sameDay(anchors[j].payment, anchors[idx].payment) {
			continue
		}
		paid := int64(0)
		for _, row := range anchors[j].from {
			if sameDay(row, anchors[idx].payment) && !counted[row.ID] {
				counted[row.ID] = true
				var err error
				if stated, err = money.Add(stated, b.Stated(row)); err != nil {
					return 0, err
				}
			}
			paid += b.Stated(row)
		}
		if paid >= leastOn(b.Account, anchors[j].due) {
			completed++
		}
		if id := anchors[j].entry; id != "" && !counted[id] {
			if at := b.Find(id); at >= 0 && sameDay(b.Rows[at], anchors[idx].payment) {
				counted[id] = true
				var err error
				if stated, err = money.Add(stated, b.Stated(b.Rows[at])); err != nil {
					return 0, err
				}
			}
		}
	}
	if completed > 0 && hasIncluded(b.Account) {
		var taxes []domain.Transaction
		for _, row := range b.Rows {
			if _, ok := b.includedEntry(row); ok && sameDay(row, anchors[idx].payment) {
				taxes = append(taxes, row)
			}
		}
		slices.SortFunc(taxes, func(x, y domain.Transaction) int { return strings.Compare(x.ID, y.ID) })
		for _, row := range taxes[:min(completed, len(taxes))] {
			var err error
			if stated, err = money.Add(stated, b.Stated(row)); err != nil {
				return 0, err
			}
		}
	}
	return money.Neg(stated)
}

// chargeAnchor returns the interest charge for anchors[idx], checking missed due dates and lender charges.
func (b *Book) chargeAnchor(anchors []interestAnchor, idx int) (charge, error) {
	missed, own := b.dueDatesFor(anchors, idx)
	if !own {
		return charge{}, nil
	}
	owed, err := b.owedBeforeAnchor(anchors, idx)
	if err != nil {
		return charge{}, err
	}
	var rates []float64 // float: as the account stores them
	for _, due := range missed {
		apr := b.Account.RateAPROnOrZero(due)
		month, err := Interest(owed, apr, 1)
		if err != nil {
			return charge{}, err
		}
		if !b.Charged(due, -month) {
			rates = append(rates, apr)
		}
	}
	target := anchors[idx].due
	day := dateutil.CalendarDayUTC(anchors[idx].payment.Date)
	apr := b.Account.RateAPROnOrZero(target)
	month, err := Interest(owed, apr, 1)
	if err != nil {
		return charge{}, err
	}
	all, err := InterestAt(owed, append(slices.Clone(rates), apr))
	if err != nil {
		return charge{}, err
	}
	lenderOwn, lenderEvery := b.lenderForDue(target, day, anchors[:idx], -month, -all)
	switch {
	case lenderEvery:
		return charge{}, nil
	case lenderOwn:
		rest, err := InterestAt(owed, rates)
		return charge{rest, rates}, err
	}
	return charge{all, append(rates, apr)}, nil
}

// lenderForDue checks whether the lender's own charge covers target (in target's calendar month, or in
// the payment's calendar month when no earlier anchor already sits in that month).
func (b *Book) lenderForDue(target, day time.Time, prior []interestAnchor, month, all int64) (own, every bool) {
	own, every = b.lender(target, month, all)
	if every || MonthOf(day) == MonthOf(target) {
		return own, every
	}
	payMonth := MonthOf(day)
	for _, a := range prior {
		if a.key == payMonth || MonthOf(a.payment.Date) == payMonth {
			return own, false
		}
	}
	pOwn, pEvery := b.lender(day, month, all)
	return own || pOwn, pEvery
}

// ratesFor returns the yearly rate of each due date of interest that a payment on day for due will carry.
// For a loan without a due day it falls back to ratesOn(day).
func (b *Book) ratesFor(day, due time.Time) ([]float64, error) { // float: as the account stores them
	day = dateutil.CalendarDayUTC(day)
	if !b.byDue() {
		return b.ratesOn(day)
	}
	if day.Before(b.Confirmed) {
		return nil, nil
	}
	due = ofDebt(b.Account, dateutil.CalendarDayUTC(due))
	anchors, err := b.interestAnchors()
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(anchors, func(a interestAnchor) bool { return a.due.Equal(due) }) {
		return nil, nil
	}
	if b.Find(ShareID(InterestPrefix, b.Account.ID, due)) >= 0 {
		return nil, nil
	}
	hypo := interestAnchor{due: due, key: MonthOf(due), payment: domain.Transaction{Date: day}}
	with := append(slices.Clone(anchors), hypo)
	c, err := b.chargeAnchor(with, len(with)-1)
	return c.rates, err
}
