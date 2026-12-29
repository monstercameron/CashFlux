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

// Due-date loan interest (DueDayOfMonth > 0):
//
// Every due date of a loan costs one month of interest at the rate that counts on that due date,
// regardless of whether it is paid early, on time, or late. Payments.allocate assigns each payment
// to due date(s), and the earliest payment for a due date becomes its interestAnchor. That payment
// carries the interest for every uncharged due date up to and including its own. After a balance is
// confirmed or a loan begins, the first due date strictly after confirmation is the first missed due
// date that can accrue, while a payment assigned to the confirmation day's own due date still costs
// interest. Existing interest entries keep their ids (including legacy payment-month ids).
//
// duePlan indexes a Book's anchors, rows, lender charges, running balance, and charged due dates
// (interest_due_state.go) so multi-year recalculation and Missing run in O(N log N) time.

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

// duePlan holds the due-date interest anchors of a Book along with indexes for linear-time pricing.
type duePlan struct {
	book          *Book
	anchors       []interestAnchor
	rowByID       map[string]int
	interestIDs   []string
	lenderByMonth map[int][]int64
	allocSnap     *assigning
	ledger        dueLedger
	bal           *dayBalance
	balCalls      int
}

// newDuePlan builds the anchors and lookup indexes for a due-date loan.
func (b *Book) newDuePlan() (*duePlan, error) {
	rowByID := map[string]int{}
	var interestIDs []string
	var lenderByMonth map[int][]int64
	var pays []domain.Transaction
	intPrefix := InterestPrefix + b.Account.ID + "-"
	for i := range b.Rows {
		row := &b.Rows[i]
		switch {
		case b.IsPayment(row):
			if _, seen := rowByID[row.ID]; !seen {
				rowByID[row.ID] = i
			}
			pays = append(pays, *row)
		case strings.HasPrefix(row.ID, intPrefix):
			if _, seen := rowByID[row.ID]; !seen {
				rowByID[row.ID] = i
				interestIDs = append(interestIDs, row.ID)
			}
		case b.IsCharge(*row):
			if lenderByMonth == nil {
				lenderByMonth = map[int][]int64{}
			}
			ym := yearMonth(row.Date)
			lenderByMonth[ym] = append(lenderByMonth[ym], b.Stated(*row))
		}
	}
	p := &duePlan{book: b, rowByID: rowByID, interestIDs: interestIDs, lenderByMonth: lenderByMonth}
	if len(pays) > 0 {
		slices.SortFunc(pays, ComparePayments)
		alloc, passed, snap, err := b.allocateForInterest(pays)
		if err != nil {
			return nil, err
		}
		p.allocSnap = snap
		p.anchors = b.anchorsFromAlloc(alloc, passed, rowByID)
		b.claimInterestIndexed(p.anchors, interestIDs, rowByID)
		b.promotePostConfirmAnchors(p.anchors, rowByID)
	}
	p.ledger.init(b, p.anchors)
	return p, nil
}

// allocateForInterest runs Payments.allocate so interest uses the exact same payment-to-due-date
// assignment as every page.
func (b *Book) allocateForInterest(pays []domain.Transaction) (map[time.Time]monthShare, map[string]time.Time, *assigning, error) {
	p := &Payments{account: b.Account, confirmed: b.confirmations}
	for _, row := range pays {
		day := dateutil.CalendarDayUTC(row.Date)
		stated := b.Stated(row)
		p.moves = append(p.moves, move{id: row.ID, day: day, in: stated, pay: stated})
	}
	p.first = p.moves[0].day
	for i := range b.Rows {
		if b.Rows[i].Date.IsZero() || dateutil.Mistyped(b.Rows[i].Date) {
			continue
		}
		// Unprotected app-booked shares follow payments and may be about to be removed when the
		// earliest payment is deleted; letting them hold p.first open creates phantom due months.
		if IsShare(b.Account.ID, b.Rows[i].ID) && !Protected(b.Rows[i]) {
			continue
		}
		if at := dateutil.CalendarDayUTC(b.Rows[i].Date); at.Before(p.first) {
			p.first = at
		}
	}
	if b.home != nil {
		b.home.asks(p, b.Account, b.Rows)
	}
	snap, err := p.allocateSnap()
	return p.alloc, p.passed, snap, err
}

func (b *Book) anchorsFromAlloc(alloc map[time.Time]monthShare, passed map[string]time.Time, rowByID map[string]int) []interestAnchor {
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
	// Match assign.go's within-day order (largest payment first) so the anchor for a due date
	// never depends on random UUID ordering or "~planned-" vs real transfer IDs.
	compareDuePayments := func(x, y domain.Transaction) int {
		return cmp.Or(
			dateutil.CalendarDayUTC(x.Date).Compare(dateutil.CalendarDayUTC(y.Date)),
			cmp.Compare(b.Stated(y), b.Stated(x)),
			strings.Compare(x.ID, y.ID),
		)
	}
	var out []interestAnchor
	byPay := map[string]int{}
	for _, due := range slices.SortedFunc(maps.Keys(byDue), time.Time.Compare) {
		from := b.uniqueRows(byDue[due], rowByID)
		if len(from) == 0 {
			continue
		}
		slices.SortFunc(from, compareDuePayments)
		first := from[0]
		if idx, ok := byPay[first.ID]; ok {
			out[idx].due, out[idx].key = due, MonthOf(due)
			out[idx].from = appendUniqueRows(out[idx].from, from)
			continue
		}
		byPay[first.ID] = len(out)
		out = append(out, interestAnchor{firstDue: due, due: due, key: MonthOf(due), payment: first, from: from})
	}
	slices.SortFunc(out, compareAnchors)
	return out
}

func compareAnchors(x, y interestAnchor) int {
	return cmp.Or(
		dateutil.CalendarDayUTC(x.payment.Date).Compare(dateutil.CalendarDayUTC(y.payment.Date)),
		x.due.Compare(y.due),
		strings.Compare(x.payment.ID, y.payment.ID),
	)
}

// promotePostConfirmAnchors shifts an anchor's payment from a pre-confirmation partial payment to
// the earliest post-confirmation payment assigned to the same post-confirmation due date, unless
// interest was already booked before confirmation.
func (b *Book) promotePostConfirmAnchors(anchors []interestAnchor, rowByID map[string]int) {
	if len(b.confirmations) == 0 {
		return
	}
	moved := false
	for i := range anchors {
		a := &anchors[i]
		if len(a.from) < 2 {
			continue
		}
		lastDay := dateutil.CalendarDayUTC(a.from[len(a.from)-1].Date)
		conf := b.confirmedBy(lastDay)
		if conf.IsZero() || !dateutil.CalendarDayUTC(a.payment.Date).Before(conf) || a.due.Before(b.firstDueAfter(conf)) {
			continue
		}
		if a.entry != "" {
			if idx, ok := rowByID[a.entry]; ok && dateutil.CalendarDayUTC(b.Rows[idx].Date).Before(conf) {
				continue
			}
		}
		for _, row := range a.from {
			if !dateutil.CalendarDayUTC(row.Date).Before(conf) {
				a.payment = row
				moved = true
				break
			}
		}
	}
	if moved {
		slices.SortFunc(anchors, compareAnchors)
	}
}

func (b *Book) uniqueRows(pieces []piece, rowByID map[string]int) []domain.Transaction {
	var out []domain.Transaction
	seen := map[string]bool{}
	for _, x := range pieces {
		if seen[x.id] {
			continue
		}
		if idx, ok := rowByID[x.id]; ok {
			seen[x.id] = true
			out = append(out, b.Rows[idx])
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

// claimInterestIndexed matches existing interest entries (pre-indexed in interestIDs/rowByID) to
// anchors without renaming legacy ids. Canonical due-month ids match first, then legacy
// payment-month ids (exact payment day before another payment of the same due date, and finally same
// calendar month so moving a payment within its month keeps its legacy entry).
func (b *Book) claimInterestIndexed(anchors []interestAnchor, interestIDs []string, rowByID map[string]int) {
	if len(interestIDs) == 0 {
		return
	}
	prefix := InterestPrefix + b.Account.ID + "-"
	byKey := make(map[string]int, len(interestIDs))
	for _, id := range interestIDs {
		if key, ok := strings.CutPrefix(id, prefix); ok {
			byKey[key] = rowByID[id]
		}
	}
	claim := func(a *interestAnchor, key string, on *domain.Transaction) bool {
		idx, ok := byKey[key]
		if !ok || on != nil && !sameDay(b.Rows[idx], *on) {
			return false
		}
		a.entry = b.Rows[idx].ID
		delete(byKey, key)
		return true
	}
	// An entry of an older version, or one from before an Undo, can be named by the month of another due date than the one
	// whose payment it came with. A protected one never moves, so it belongs to the payment on its day.
	paidBy := make(map[time.Time]string, len(anchors))
	for _, a := range anchors {
		if at := dateutil.CalendarDayUTC(a.payment.Date); paidBy[at] == "" {
			paidBy[at] = a.key
		}
	}
	others := func(a interestAnchor, entry domain.Transaction) bool {
		key := paidBy[dateutil.CalendarDayUTC(entry.Date)]
		return Protected(entry) && key != "" && key != a.key && !sameDay(entry, a.payment)
	}
	// Claim shares matching each anchor's due month: prefer a Protected share first (so moving an
	// unprotected duplicate back onto the loan lets dropUnclaimed drop the duplicate instead of
	// double-charging), then lowest suffix rank (canonical before -next before -next-2).
	for i := range anchors {
		bestKey := ""
		bestProt, bestRank := false, 1<<30
		for key, idx := range byKey {
			if monthOfKey(key) != anchors[i].key || others(anchors[i], b.Rows[idx]) {
				continue
			}
			prot, rank := Protected(b.Rows[idx]), shareRank(key)
			if bestKey == "" || (prot && !bestProt) || (prot == bestProt && (rank < bestRank || rank == bestRank && key < bestKey)) {
				bestKey, bestProt, bestRank = key, prot, rank
			}
		}
		if bestKey != "" {
			claim(&anchors[i], bestKey, nil)
		}
	}
	for i := range anchors {
		if anchors[i].entry == "" {
			claim(&anchors[i], MonthOf(anchors[i].payment.Date), &anchors[i].payment)
		}
	}
	for i := range anchors {
		if anchors[i].entry != "" {
			continue
		}
		for j := range anchors[i].from {
			if claim(&anchors[i], MonthOf(anchors[i].from[j].Date), &anchors[i].from[j]) {
				break
			}
		}
	}
	for i := range anchors {
		if anchors[i].entry == "" {
			claim(&anchors[i], MonthOf(anchors[i].payment.Date), nil)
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

func (p *duePlan) dueDatesAt(idx int) ([]time.Time, bool) {
	p.ledger.advanceTo(idx)
	day := dateutil.CalendarDayUTC(p.anchors[idx].payment.Date)
	conf := p.book.confirmedBy(day)
	var firstAfter time.Time
	if !conf.IsZero() {
		firstAfter = p.book.firstDueAfter(conf)
	}
	missed, _, own := p.ledger.evaluate(idx, conf, firstAfter)
	return missed, own
}

// legacySameMonthSkipped reports whether anchors[idx] has no booked entry because an earlier
// anchor in the same payment calendar month already carries one.
func (p *duePlan) legacySameMonthSkipped(idx int) bool {
	if p.anchors[idx].entry != "" {
		return false
	}
	p.ledger.advanceTo(idx)
	return p.ledger.bookedPayMonth[MonthOf(p.anchors[idx].payment.Date)]
}

func (p *duePlan) findRow(id string) int {
	if idx, ok := p.rowByID[id]; ok && idx < len(p.book.Rows) && p.book.Rows[idx].ID == id {
		return idx
	}
	return p.book.Find(id)
}

func (p *duePlan) noteAdded(row domain.Transaction) {
	p.rowByID[row.ID] = len(p.book.Rows) - 1
	if strings.HasPrefix(row.ID, InterestPrefix+p.book.Account.ID+"-") {
		p.interestIDs = append(p.interestIDs, row.ID)
	}
	if p.bal != nil {
		p.bal.set(row.ID, dateutil.CalendarDayUTC(row.Date), row.Amount, true)
	}
}

func (p *duePlan) noteUpdated(_, after domain.Transaction) {
	if p.bal != nil {
		p.bal.set(after.ID, dateutil.CalendarDayUTC(after.Date), after.Amount, true)
	}
}

func (p *duePlan) noteDeleted(before domain.Transaction) {
	p.rebuildRowIndex()
	if p.bal != nil {
		p.bal.set(before.ID, time.Time{}, money.Money{}, false)
	}
}

func (p *duePlan) rebuildRowIndex() {
	clear(p.rowByID)
	p.interestIDs = p.interestIDs[:0]
	intPrefix := InterestPrefix + p.book.Account.ID + "-"
	for i := range p.book.Rows {
		row := &p.book.Rows[i]
		switch {
		case p.book.IsPayment(row):
			if _, seen := p.rowByID[row.ID]; !seen {
				p.rowByID[row.ID] = i
			}
		case strings.HasPrefix(row.ID, intPrefix):
			if _, seen := p.rowByID[row.ID]; !seen {
				p.rowByID[row.ID] = i
				p.interestIDs = append(p.interestIDs, row.ID)
			}
		}
	}
}

// owedBefore returns what is owed right before anchors[idx] is charged, excluding skipID (used when
// restating an entry in place without cloning Rows). Earlier anchors on the exact same payment day
// apply their payments and booked shares first.
func (p *duePlan) owedBefore(idx int, skipID string) (int64, error) {
	day := dateutil.CalendarDayUTC(p.anchors[idx].payment.Date)
	p.balCalls++
	var stored int64
	var err error
	if p.bal == nil && p.balCalls == 1 {
		// Single-anchor queries (Charges, Begin, single-payment PreviewAdded) avoid allocating and
		// sorting the full dayBalance index. Multi-anchor sweeps initialize it on the second lookup.
		stored, err = balanceBeforeDay(p.book, day, skipID)
	} else {
		if p.bal == nil {
			p.bal = newDayBalance(p.book)
		}
		stored, err = p.bal.before(day, skipID)
	}
	if err != nil {
		return 0, err
	}
	stated := reconcile.Stated(stored, p.book.convention)
	sameDayPrior := idx > 0 && sameDay(p.anchors[idx-1].payment, p.anchors[idx].payment)
	if !sameDayPrior {
		return money.Neg(stated)
	}
	return p.owedAfterSameDay(stated, idx)
}

func balanceBeforeDay(b *Book, day time.Time, skipID string) (int64, error) {
	if skipID == "" {
		before, err := ledger.BalanceThrough(b.Account, b.Rows, day.AddDate(0, 0, -1))
		return before.Amount, err
	}
	before, err := ledger.BalanceThrough(b.Account, b.Rows, day.AddDate(0, 0, -1))
	if err != nil {
		return 0, err
	}
	if i := b.Find(skipID); i >= 0 && dateutil.CalendarDayUTC(b.Rows[i].Date).Before(day) && ledger.Countable(b.Account, b.Rows[i].Amount) {
		if sub, subErr := money.Sub(before.Amount, b.Rows[i].Amount.Amount); subErr == nil {
			return sub, nil
		}
		rows := slices.Delete(slices.Clone(b.Rows), i, i+1)
		before, err = ledger.BalanceThrough(b.Account, rows, day.AddDate(0, 0, -1))
		return before.Amount, err
	}
	return before.Amount, nil
}

func (p *duePlan) anchorShare(j int, day time.Time) (total, onDay int64) {
	b := p.book
	a := p.anchors[j]
	if p.allocSnap == nil {
		for _, row := range a.from {
			amt := b.Stated(row)
			total += amt
			if dateutil.CalendarDayUTC(row.Date).Equal(day) {
				onDay += amt
			}
		}
		return total, onDay
	}
	dueDay := b.Account.DueDayOfMonth
	first := a.firstDue
	if first.IsZero() {
		first = a.due
	}
	for target := first; !target.After(a.due); target = bills.NextDue(dueDay, target.AddDate(0, 0, 1)) {
		if g := p.allocSnap.got[target]; g != nil {
			for _, x := range g.pieces {
				if p.allocSnap.passed[x.id].Equal(target) {
					continue
				}
				total += x.own
				if x.day.Equal(day) {
					onDay += x.own
				}
			}
		}
		nextDue := bills.NextDue(dueDay, target.AddDate(0, 0, 1))
		if g := p.allocSnap.got[nextDue]; g != nil {
			for _, x := range g.pieces {
				if !p.allocSnap.passed[x.id].Equal(nextDue) {
					continue
				}
				total += x.own
				if x.day.Equal(day) {
					onDay += x.own
				}
			}
		}
	}
	return total, onDay
}

func (p *duePlan) owedAfterSameDay(stated int64, idx int) (int64, error) {
	b := p.book
	day := dateutil.CalendarDayUTC(p.anchors[idx].payment.Date)
	counted := map[string]bool{}
	completed := 0
	for j := range idx {
		if !sameDay(p.anchors[j].payment, p.anchors[idx].payment) {
			continue
		}
		paid, sameDayPaid := p.anchorShare(j, day)
		var err error
		if stated, err = money.Add(stated, sameDayPaid); err != nil {
			return 0, err
		}
		if paid >= leastOn(b.Account, p.anchors[j].due) {
			completed++
		}
		if id := p.anchors[j].entry; id != "" && !counted[id] {
			if at := p.findRow(id); at >= 0 && sameDay(b.Rows[at], p.anchors[idx].payment) {
				counted[id] = true
				if stated, err = money.Add(stated, b.Stated(b.Rows[at])); err != nil {
					return 0, err
				}
			}
		}
	}
	if completed > 0 && hasIncluded(b.Account) {
		var taxes []domain.Transaction
		for _, row := range b.Rows {
			if _, ok := b.includedEntry(row); ok && sameDay(row, p.anchors[idx].payment) {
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

// chargeAt returns the interest charge for anchors[idx], checking missed due dates and lender charges.
func (p *duePlan) chargeAt(idx int, skipID string) (charge, error) {
	missed, own := p.dueDatesAt(idx)
	if !own {
		return charge{}, nil
	}
	owed, err := p.owedBefore(idx, skipID)
	if err != nil {
		return charge{}, err
	}
	rates, err := p.missedRates(missed, owed, time.Time{})
	if err != nil {
		return charge{}, err
	}
	target := p.anchors[idx].due
	day := dateutil.CalendarDayUTC(p.anchors[idx].payment.Date)
	return priceCharge(owed, rates, p.book.Account.RateAPROnOrZero(target), func(month, all int64) (bool, bool) {
		return p.lenderForDue(target, day, month, all)
	})
}

// missedRates returns the APRs of missed due dates (up to throughMonth when non-zero) that the
// lender has not already charged.
func (p *duePlan) missedRates(missed []time.Time, owed int64, throughMonth time.Time) ([]float64, error) {
	var rates []float64 // float: as the account stores them
	for _, due := range missed {
		if !throughMonth.IsZero() && dateutil.MonthStart(due).After(throughMonth) {
			continue
		}
		apr := p.book.Account.RateAPROnOrZero(due)
		month, err := Interest(owed, apr, 1)
		if err != nil {
			return nil, err
		}
		if !p.chargedInMonth(yearMonth(due), -month) {
			rates = append(rates, apr)
		}
	}
	return rates, nil
}

func (p *duePlan) chargedInMonth(ym int, stated int64) bool {
	for _, is := range p.lenderByMonth[ym] {
		if fits(is, stated) {
			return true
		}
	}
	return false
}

func (p *duePlan) lenderInMonth(ym int, oneMonth, all int64) (own, every bool) {
	for _, is := range p.lenderByMonth[ym] {
		one := fits(is, oneMonth)
		if fits(is, all) && (!one || all < oneMonth && is-all < oneMonth-is) {
			return true, true
		}
		own = own || one
	}
	return own, false
}

// lenderForDue checks whether the lender's own charge covers target (in target's calendar month, or in
// the payment's calendar month when no earlier anchor already sits in that month).
func (p *duePlan) lenderForDue(target, day time.Time, oneMonth, all int64) (own, every bool) {
	targetYM, payYM := yearMonth(target), yearMonth(day)
	own, every = p.lenderInMonth(targetYM, oneMonth, all)
	if every || payYM == targetYM || p.ledger.priorMonths[MonthOf(day)] {
		return own, every
	}
	pOwn, pEvery := p.lenderInMonth(payYM, oneMonth, all)
	return own || pOwn, pEvery
}

// ratesFor returns the yearly rate of each due date of interest that a payment on day for due will carry.
// For a loan without a due day it falls back to ratesOn(day).
func (b *Book) ratesFor(day, due time.Time) ([]float64, error) { // float: as the account stores them
	return b.ratesForPlan(day, due, nil)
}

func (b *Book) ratesForPlan(day, due time.Time, cached *duePlan) ([]float64, error) { // float: as the account stores them
	day = dateutil.CalendarDayUTC(day)
	if !b.byDue() {
		return b.ratesOn(day)
	}
	if day.Before(b.Confirmed) {
		return nil, nil
	}
	due = ofDebt(b.Account, dateutil.CalendarDayUTC(due))
	var plan *duePlan
	if cached.matchesBook(b) {
		plan = cached.cloneForRead(b)
	} else {
		var err error
		if plan, err = b.newDuePlan(); err != nil {
			return nil, err
		}
	}
	conf := b.confirmedBy(day)
	var firstAfter time.Time
	if !conf.IsZero() {
		firstAfter = b.firstDueAfter(conf)
	}
	if slices.ContainsFunc(plan.anchors, func(a interestAnchor) bool {
		if !a.due.Equal(due) {
			return false
		}
		// An unbooked pre-confirmation early payment for a post-confirmation due date did not
		// charge that due date; a post-confirmation payment completing it still carries its interest.
		if a.entry == "" && !firstAfter.IsZero() && dateutil.CalendarDayUTC(a.payment.Date).Before(conf) && !due.Before(firstAfter) {
			return false
		}
		return true
	}) {
		return nil, nil
	}
	dueMonth := MonthOf(due)
	if slices.ContainsFunc(plan.interestIDs, func(id string) bool {
		return IsShareFor(InterestPrefix, b.Account.ID, dueMonth, id)
	}) {
		return nil, nil
	}
	plan.anchors = append(plan.anchors, interestAnchor{due: due, key: MonthOf(due), payment: domain.Transaction{Date: day}})
	plan.ledger.anchors = plan.anchors
	c, err := plan.chargeAt(len(plan.anchors)-1, "")
	return c.rates, err
}
