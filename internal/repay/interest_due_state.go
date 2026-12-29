// SPDX-License-Identifier: MIT

package repay

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// dueLedger tracks which due dates prior anchors have charged as we advance sequentially through
// anchors, keeping dueDatesAt linear across multi-year loan histories.
type dueLedger struct {
	book           *Book
	anchors        []interestAnchor
	dueDay         int
	firstOrig      time.Time
	cursor         int
	chargedHard    map[time.Time]bool      // missed due dates and booked anchors (never undone by later confirmation)
	chargedSoft    map[time.Time]time.Time // unbooked non-skipped anchors: due -> payment day
	bookedPayMonth map[string]bool         // payment months with a booked entry among anchors[:cursor]
	priorMonths    map[string]bool         // anchor due/payment months among anchors[:cursor]
	earliestDue    time.Time
	scannedFrom    time.Time // every due date in [scannedFrom, scannedTo] is in chargedHard
	scannedTo      time.Time
}

func (d *dueLedger) init(b *Book, anchors []interestAnchor) {
	d.book, d.anchors, d.dueDay = b, anchors, b.Account.DueDayOfMonth
	d.firstOrig = time.Time{}
	if !b.Account.OriginationDate.IsZero() {
		d.firstOrig = bills.NextDue(d.dueDay, dateutil.CalendarDayUTC(b.Account.OriginationDate))
	}
	d.reset()
}

func (d *dueLedger) reset() {
	d.cursor = 0
	d.chargedHard = map[time.Time]bool{}
	d.chargedSoft = map[time.Time]time.Time{}
	d.bookedPayMonth = map[string]bool{}
	d.priorMonths = map[string]bool{}
	d.earliestDue, d.scannedFrom, d.scannedTo = time.Time{}, time.Time{}, time.Time{}
}

func (d *dueLedger) isCharged(due, targetConf, targetFirstAfter time.Time) bool {
	if d.chargedHard[due] {
		return true
	}
	softDay, ok := d.chargedSoft[due]
	if !ok {
		return false
	}
	// An earlier unbooked early payment for a post-confirmation due date does not suppress that due date
	// once the confirmation has arrived.
	return targetFirstAfter.IsZero() || !softDay.Before(targetConf) || due.Before(targetFirstAfter)
}

func (d *dueLedger) advanceTo(targetIdx int) {
	if targetIdx < d.cursor {
		d.reset()
	}
	for d.cursor < targetIdx {
		d.record(d.cursor)
		d.cursor++
	}
}

// evaluate returns the missed due dates before anchors[idx].due, its scan start, and whether
// anchors[idx].due itself is eligible to cost interest. Caller ensures d.cursor == idx.
func (d *dueLedger) evaluate(idx int, targetConf, targetFirstAfter time.Time) (missed []time.Time, start time.Time, own bool) {
	a := d.anchors[idx]
	day := dateutil.CalendarDayUTC(a.payment.Date)
	target := a.due
	conf := d.book.confirmedBy(day)
	var firstCost time.Time
	if !conf.IsZero() {
		firstCost = d.book.firstDueAfter(conf)
	}
	if !d.firstOrig.IsZero() && (firstCost.IsZero() || firstCost.Before(d.firstOrig)) {
		firstCost = d.firstOrig
	}
	// A due date ON the confirmation day itself still costs interest when a payment is assigned to
	// it (matching Payments.judge and Book.confirmedAfter), while missed earlier due dates before a
	// later payment only start strictly after confirmation.
	if d.isCharged(target, targetConf, targetFirstAfter) || (!conf.IsZero() && target.Before(conf)) || (!d.firstOrig.IsZero() && target.Before(d.firstOrig)) {
		return nil, time.Time{}, false
	}
	start = target
	if !a.firstDue.IsZero() && a.firstDue.Before(start) {
		start = a.firstDue
	}
	if !conf.IsZero() {
		start = firstCost
	} else {
		if !d.earliestDue.IsZero() && d.earliestDue.Before(start) {
			start = d.earliestDue
		}
		if !d.firstOrig.IsZero() && start.Before(d.firstOrig) {
			start = d.firstOrig
		}
	}
	for u := start; u.Before(target); u = bills.NextDue(d.dueDay, u.AddDate(0, 0, 1)) {
		if !d.scannedFrom.IsZero() && !u.Before(d.scannedFrom) && !u.After(d.scannedTo) {
			u = d.scannedTo
			continue
		}
		if !d.isCharged(u, targetConf, targetFirstAfter) && !u.After(day) {
			missed = append(missed, u)
		}
	}
	return missed, start, true
}

func (d *dueLedger) record(idx int) {
	a := d.anchors[idx]
	payMonth := MonthOf(a.payment.Date)
	d.priorMonths[a.key] = true
	d.priorMonths[payMonth] = true
	day := dateutil.CalendarDayUTC(a.payment.Date)
	conf := d.book.confirmedBy(day)
	var firstAfter time.Time
	if !conf.IsZero() {
		firstAfter = d.book.firstDueAfter(conf)
	}
	missed, start, own := d.evaluate(idx, conf, firstAfter)
	if !own {
		if a.entry != "" {
			d.bookedPayMonth[payMonth] = true
		}
		return
	}
	for _, m := range missed {
		d.chargedHard[m] = true
	}
	if a.entry != "" {
		d.chargedHard[a.due] = true
		d.bookedPayMonth[payMonth] = true
	} else if !d.bookedPayMonth[payMonth] {
		d.chargedSoft[a.due] = day
	}
	if d.earliestDue.IsZero() || start.Before(d.earliestDue) {
		d.earliestDue = start
	}
	d.extendFrontier(start, a.due, day)
}

func (d *dueLedger) extendFrontier(start, target, day time.Time) {
	upper := previous(d.dueDay, target)
	if d.chargedHard[target] {
		upper = target
	}
	if day.Before(upper) {
		upper = previous(d.dueDay, day.AddDate(0, 0, 1))
	}
	if upper.Before(start) {
		return
	}
	if d.scannedFrom.IsZero() {
		d.scannedFrom, d.scannedTo = start, upper
		return
	}
	nextAfterScan := bills.NextDue(d.dueDay, d.scannedTo.AddDate(0, 0, 1))
	if !start.After(nextAfterScan) && !upper.Before(d.scannedFrom) {
		if start.Before(d.scannedFrom) {
			d.scannedFrom = start
		}
		if upper.After(d.scannedTo) {
			d.scannedTo = upper
		}
	}
}

// balRow is one countable row's day and stored amount.
type balRow struct {
	day    time.Time
	amount int64
	id     string
}

// dayBalance computes ledger.BalanceThrough(account, rows, day-1) in amortized O(1) per anchor as
// payment days advance, falling back to ledger.BalanceThrough on out-of-order lookups or overflow.
type dayBalance struct {
	book    *Book
	orig    []balRow
	pos     int
	curDay  time.Time
	running int64
	removed map[string]bool
	parked  map[string]bool
	pending []balRow
	live    map[string]balRow
	failed  bool
}

func newDayBalance(b *Book) *dayBalance {
	open, err := ledger.BalanceThrough(b.Account, nil, time.Time{})
	db := &dayBalance{
		book: b, running: open.Amount, failed: err != nil,
		removed: map[string]bool{}, live: map[string]balRow{},
	}
	if db.failed {
		return db
	}
	db.orig = make([]balRow, 0, len(b.Rows))
	for i := range b.Rows {
		r := &b.Rows[i]
		if r.AccountID != b.Account.ID || !ledger.Countable(b.Account, r.Amount) {
			continue
		}
		br := balRow{day: dateutil.CalendarDayUTC(r.Date), amount: r.Amount.Amount, id: r.ID}
		db.orig = append(db.orig, br)
		db.live[r.ID] = br
	}
	slices.SortFunc(db.orig, func(a, b balRow) int { return a.day.Compare(b.day) })
	return db
}

func (db *dayBalance) set(id string, day time.Time, amount money.Money, present bool) {
	if db.parked != nil {
		delete(db.parked, id)
	}
	if db.failed {
		return
	}
	if old, had := db.live[id]; had {
		if !db.curDay.IsZero() && old.day.Before(db.curDay) {
			var err error
			if db.running, err = money.Sub(db.running, old.amount); err != nil {
				db.failed = true
				return
			}
		} else {
			db.removed[id] = true
			db.pending = slices.DeleteFunc(db.pending, func(r balRow) bool { return r.id == id })
		}
		delete(db.live, id)
	}
	if !present || !ledger.Countable(db.book.Account, amount) {
		return
	}
	br := balRow{day: day, amount: amount.Amount, id: id}
	db.live[id] = br
	if !db.curDay.IsZero() && day.Before(db.curDay) {
		var err error
		if db.running, err = money.Add(db.running, br.amount); err != nil {
			db.failed = true
		}
		return
	}
	db.pending = append(db.pending, br)
}

func (db *dayBalance) before(day time.Time, skipID string) (int64, error) {
	if db.failed || (!db.curDay.IsZero() && day.Before(db.curDay)) {
		return db.fallback(day, skipID)
	}
	for db.pos < len(db.orig) && db.orig[db.pos].day.Before(day) {
		row := db.orig[db.pos]
		db.pos++
		if db.removed[row.id] {
			continue
		}
		var err error
		if db.running, err = money.Add(db.running, row.amount); err != nil {
			db.failed = true
			return db.fallback(day, skipID)
		}
	}
	kept := db.pending[:0]
	for _, row := range db.pending {
		if row.day.Before(day) {
			var err error
			if db.running, err = money.Add(db.running, row.amount); err != nil {
				db.failed = true
				return db.fallback(day, skipID)
			}
			continue
		}
		kept = append(kept, row)
	}
	db.pending = kept
	db.curDay = day

	bal := db.running
	if skipID != "" {
		if skipped, ok := db.live[skipID]; ok && skipped.day.Before(day) {
			var err error
			if bal, err = money.Sub(bal, skipped.amount); err != nil {
				return db.fallback(day, skipID)
			}
		}
	}
	return bal, nil
}

func (db *dayBalance) fallback(day time.Time, skipID string) (int64, error) {
	rows := db.book.Rows
	if skipID != "" || len(db.parked) > 0 {
		filtered := make([]domain.Transaction, 0, len(rows))
		for _, r := range rows {
			if r.ID == skipID || db.parked[r.ID] {
				continue
			}
			filtered = append(filtered, r)
		}
		rows = filtered
	}
	before, err := ledger.BalanceThrough(db.book.Account, rows, day.AddDate(0, 0, -1))
	return before.Amount, err
}

// cloneForRead returns an independent duePlan sharing immutable lookup maps and allocation snapshot
// from p, ready to evaluate against b without mutating p.
func (p *duePlan) cloneForRead(b *Book) *duePlan {
	out := &duePlan{
		book:          b,
		anchors:       slices.Clone(p.anchors),
		rowByID:       p.rowByID,
		interestIDs:   p.interestIDs,
		lenderByMonth: p.lenderByMonth,
		allocSnap:     p.allocSnap,
	}
	out.ledger.init(b, out.anchors)
	return out
}

// matchesBook reports whether p was built from a Book with the same debt terms, confirmation
// history, and row count as b.
func (p *duePlan) matchesBook(b *Book) bool {
	return p != nil && p.book != nil && b != nil &&
		len(p.book.Rows) == len(b.Rows) &&
		sameDebtTerms(&p.book.Account, &b.Account) &&
		slices.EqualFunc(p.book.confirmations, b.confirmations, time.Time.Equal)
}

// baseDuePlan returns a cached read-only duePlan for account and rows when h.cache is active,
// avoiding repeated full Payments.allocate runs across Charges, Begin, Opening, and OnTheirDays.
// throughToday distinguishes rowsThrough(h.Rows, Today) from full h.Rows so the two never collide.
func (h Household) baseDuePlan(account domain.Account, rows []domain.Transaction, throughToday bool) (*duePlan, error) {
	book := newReadBook(account, rows, h.now()).AskedBy(&h)
	if !book.byDue() {
		return nil, nil
	}
	if h.cache == nil {
		return book.newDuePlan()
	}
	key := duePlanKey{accountID: account.ID, throughToday: throughToday}
	h.cache.mu.Lock()
	cached := h.cache.duePlans[key]
	h.cache.mu.Unlock()
	if cached.matchesBook(book) {
		return cached.cloneForRead(book), nil
	}
	built, err := book.newDuePlan()
	if err != nil {
		return nil, err
	}
	h.cache.mu.Lock()
	if existing := h.cache.duePlans[key]; existing != nil && existing.matchesBook(book) {
		built = existing
	} else {
		h.cache.duePlans[key] = built
	}
	h.cache.mu.Unlock()
	return built.cloneForRead(book), nil
}

// extendDuePlan incrementally extends beforePlan with a single newly added payment dated strictly
// after beforePlan's latest payment, avoiding a full replay of Payments.allocate.
func (b *Book) extendDuePlan(beforePlan *duePlan, added domain.Transaction) (*duePlan, bool, error) {
	named, ok := b.canExtendDuePlan(beforePlan, added)
	if !ok {
		return nil, false, nil
	}
	snap := beforePlan.allocSnap
	names := snap.p.names
	if named != nil {
		names = maps.Clone(names)
		if names == nil {
			names = map[string]bookedFor{}
		}
		names[added.ID] = *named
	}
	pDay := dateutil.CalendarDayUTC(added.Date)
	stated := b.Stated(added)
	addedMove := move{id: added.ID, day: pDay, in: stated, pay: stated}
	moves := make([]move, len(snap.p.moves)+1)
	copy(moves, snap.p.moves)
	moves[len(snap.p.moves)] = addedMove
	extP := &Payments{
		account:    b.Account,
		confirmed:  b.confirmations,
		first:      snap.p.first,
		listedFrom: snap.p.listedFrom,
		names:      names,
		moves:      moves,
	}
	if b.home != nil {
		h := *b.home
		if h.cache == nil {
			h = h.Remembering()
		}
		mc := h.cache.monthsCache
		paying := mc.payingOf(h, b.Account)
		extP.read = func(due time.Time) (month, error) { return mc.monthOf(h, b.Account, due, paying) }
		extP.worthOf = h.worthOf(b.Account, b.Rows)
	}
	ext := snap.cloneActive(extP)
	x := piece{move: addedMove, own: stated}
	var touched []time.Time
	var err error
	if named != nil {
		due := ofDebt(b.Account, named.named)
		if err = ext.toNamed(x); err != nil {
			return nil, false, err
		}
		if pDay.After(ext.lastDay) {
			ext.lastDay = pDay
		}
		touched = []time.Time{due}
	} else if touched, err = ext.extend(x); err != nil {
		return nil, false, err
	}
	rowByID := maps.Clone(beforePlan.rowByID)
	addedIdx := len(b.Rows) - 1
	if addedIdx < 0 || b.Rows[addedIdx].ID != added.ID {
		addedIdx = b.Find(added.ID)
	}
	rowByID[added.ID] = addedIdx
	anchors := b.extendAnchors(beforePlan.anchors, ext, touched, added)
	interestIDs := slices.Clone(beforePlan.interestIDs)
	b.claimInterestIndexed(anchors, interestIDs, rowByID)
	b.promotePostConfirmAnchors(anchors, rowByID)
	out := &duePlan{
		book:          b,
		anchors:       anchors,
		rowByID:       rowByID,
		interestIDs:   interestIDs,
		lenderByMonth: beforePlan.lenderByMonth,
		allocSnap:     ext,
	}
	out.ledger.init(b, out.anchors)
	return out, true, nil
}

func (b *Book) canExtendDuePlan(beforePlan *duePlan, added domain.Transaction) (*bookedFor, bool) {
	if beforePlan == nil || beforePlan.allocSnap == nil || len(beforePlan.anchors) == 0 {
		return nil, false
	}
	before := beforePlan.book
	if len(b.Rows) != len(before.Rows)+1 ||
		strings.HasPrefix(added.ID, InterestPrefix+b.Account.ID+"-") ||
		!sameDebtTerms(&b.Account, &before.Account) ||
		!slices.EqualFunc(b.confirmations, before.confirmations, time.Time.Equal) {
		return nil, false
	}
	pDay := dateutil.CalendarDayUTC(added.Date)
	snap := beforePlan.allocSnap
	if pDay.Before(snap.p.first) || !pDay.After(snap.lastDay) {
		return nil, false
	}
	// If any earlier due date was marked paid on pDay (without a payment on pDay yet), adding a
	// payment on pDay flips paidOnDay from false to true and can retroactively reassign earlier payments.
	for i := range snap.known {
		for _, ask := range snap.known[i].month.asks {
			if ask.marked && ask.on.Equal(pDay) {
				return nil, false
			}
		}
	}
	sameHome := (b.home == nil && before.home == nil) ||
		(b.home != nil && before.home != nil && b.home.cache != nil && before.home.cache != nil && b.home.cache.monthsCache == before.home.cache.monthsCache)
	if sameHome {
		if _, isNamed := snap.p.names[added.ID]; isNamed {
			return nil, false
		}
		return nil, true
	}
	// Future recurring bill payment in OnTheirDays: h.after(way) only changed Dealt for way's due
	// date, and bookedDues names added for that due date. Safe to extend with toNamed when that due
	// date is strictly after every month already visited by prior payments.
	if b.home == nil || before.home == nil || len(b.home.tried) != len(before.home.tried)+1 {
		return nil, false
	}
	way := b.home.tried[len(b.home.tried)-1]
	if !way.itself || way.last {
		return nil, false
	}
	if _, repeats := bills.RecurringIDFromAccount(way.bill.AccountID); !repeats {
		return nil, false
	}
	if added.ID != way.id(0) {
		return nil, false
	}
	namedDay := dateutil.CalendarDayUTC(way.bill.Named())
	due := ofDebt(b.Account, namedDay)
	if len(snap.months) == 0 || !due.After(snap.months[snap.at]) {
		return nil, false
	}
	if g := snap.got[due]; g != nil && g.own > 0 {
		return nil, false
	}
	return &bookedFor{bill: way.bill.AccountID, named: namedDay}, true
}

func (b *Book) extendAnchors(prev []interestAnchor, ext *assigning, touched []time.Time, added domain.Transaction) []interestAnchor {
	anchors := make([]interestAnchor, len(prev))
	for i, a := range prev {
		a.entry = ""
		if len(a.from) > 0 {
			a.payment = a.from[0]
		}
		anchors[i] = a
	}
	slices.SortFunc(touched, time.Time.Compare)
	addedAnchorIdx := -1
	for _, due := range touched {
		target := due
		if ext.passed[added.ID].Equal(due) {
			target = previous(b.Account.DueDayOfMonth, due)
		}
		firstID := b.earliestPieceForTarget(ext, target, added.ID)
		if firstID != added.ID {
			if idx := slices.IndexFunc(anchors, func(a interestAnchor) bool {
				return len(a.from) > 0 && a.from[0].ID == firstID
			}); idx >= 0 {
				if !slices.ContainsFunc(anchors[idx].from, func(r domain.Transaction) bool { return r.ID == added.ID }) {
					anchors[idx].from = append(slices.Clone(anchors[idx].from), added)
				}
				continue
			}
		}
		if addedAnchorIdx >= 0 {
			anchors[addedAnchorIdx].due, anchors[addedAnchorIdx].key = target, MonthOf(target)
			continue
		}
		addedAnchorIdx = len(anchors)
		anchors = append(anchors, interestAnchor{
			firstDue: target, due: target, key: MonthOf(target),
			payment: added, from: []domain.Transaction{added},
		})
	}
	slices.SortFunc(anchors, compareAnchors)
	return anchors
}

// earliestPieceForTarget finds the earliest payment ID mapped to target in ext (either directly in
// ext.got[target] or passed from target's window into next(target)).
func (b *Book) earliestPieceForTarget(ext *assigning, target time.Time, fallbackID string) string {
	var best piece
	found := false
	consider := func(x piece) {
		if !found || x.day.Before(best.day) || (x.day.Equal(best.day) && (x.pay > best.pay || x.pay == best.pay && x.id < best.id)) {
			best, found = x, true
		}
	}
	if g := ext.got[target]; g != nil {
		for _, x := range g.pieces {
			if !ext.passed[x.id].Equal(target) {
				consider(x)
			}
		}
	}
	nextDue := bills.NextDue(b.Account.DueDayOfMonth, target.AddDate(0, 0, 1))
	if g := ext.got[nextDue]; g != nil {
		for _, x := range g.pieces {
			if ext.passed[x.id].Equal(nextDue) {
				consider(x)
			}
		}
	}
	if !found {
		return fallbackID
	}
	return best.id
}
