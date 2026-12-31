// SPDX-License-Identifier: MIT

package debtsign

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// day is how a mark writes a day, so that days sort as text.
const day = "2006-01-02"

// booking is how an entry was booked.
type booking int

const (
	unknown booking = iota
	// asStored entries follow the account: a charge is positive.
	asStored
	// asFlow entries are money in or out: a charge is negative.
	asFlow
)

// entry says what to do with a row. An empty read leaves it as it is.
type entry struct {
	read   domain.DebtRead
	checks domain.DebtChecks
	// stated is the first day whose statement can have the row, or "" when it is not cleared.
	stated string
	// open is set when the row does not show how it was booked and no checked balance settles it.
	open bool
	// alone is set when the row is a purchase only as long as no other device has a sign of a payment.
	alone bool
	// chosen is set when a person decided about the row.
	chosen bool
}

// Mark returns a row for an account as it has to be saved: one that is new on a converted debt, or a
// copy of another row, says that it is in the one convention. saved is the row as it is stored now, or
// nil. A row that came in without a mark keeps its old sign until it is converted, whatever else
// about it is edited. A row from another account starts anew: what a correction there made up for
// has no meaning here.
func Mark(row domain.Transaction, saved *domain.Transaction, account domain.Account) domain.Transaction {
	marked, moved := row.DebtMark.Of(row.ID), saved != nil && saved.AccountID != row.AccountID
	switch {
	case marked && moved:
	case marked, account.DebtRepair == nil:
		return row
	case saved != nil && !moved && saved.Amount == row.Amount && !saved.DebtMark.Of(saved.ID):
		return row
	}
	row.DebtMark = &domain.DebtMark{ID: row.ID, Read: domain.DebtNew}
	return row
}

// Unsettled reports whether a row cannot leave its account yet: the account waits for its conversion,
// and until then nobody can say whether the amount means a charge or a payment.
func Unsettled(row domain.Transaction, account domain.Account) bool {
	return Waiting(account) && !row.DebtMark.Of(row.ID)
}

// MarkSnapshot is Mark for a recorded starting balance.
func MarkSnapshot(snapshot domain.BalanceSnapshot, account domain.Account) domain.BalanceSnapshot {
	if account.DebtRepair != nil && !snapshot.DebtMark.Of(snapshot.ID) {
		snapshot.DebtMark = &domain.DebtMark{ID: snapshot.ID, Read: domain.DebtNew}
	}
	return snapshot
}

// bookingOf reads off a row how it was booked, and whether it is a correction. maybePayment says that
// something speaks for the row being a payment. flowScanned says that scanned rows on this account
// were already booked as money in or out (negative charges, positive payments).
func bookingOf(row domain.Transaction, maybePayment, flowScanned bool) (booking, domain.DebtChecks) {
	switch {
	case row.IsBalanceCheckpoint():
		return asStored, domain.DebtChecksBalance
	case strings.HasPrefix(row.ID, reconcile.AdjustmentPrefix):
		return asStored, domain.DebtChecksStatement
	case row.TransferGroupID != "", strings.HasPrefix(row.ID, "transfer-") && !strings.HasSuffix(row.ID, "-transaction"):
		if flowScanned && row.Amount.IsPositive() {
			return asFlow, ""
		}
		return asStored, "" // the id of a bill that booked itself has the same form, but ends in -transaction
	case strings.HasPrefix(row.ID, repay.InterestPrefix), strings.HasPrefix(row.ID, repay.IncludedPrefix):
		return asStored, ""
	case row.IsTransfer():
		return unknown, "" // somebody marked it as a transfer later, and it kept the sign it had
	case row.Source == domain.TxnSourceManual && row.Amount.IsPositive():
		// Money in on a debt is a refund, or a charge somebody typed that way because it made the
		// balance right.
		return unknown, ""
	case row.Source == domain.TxnSourceManual, row.Source == domain.TxnSourceRecurring:
		if maybePayment {
			return unknown, ""
		}
		return asFlow, ""
	case row.Source == domain.TxnSourceScanned && len(row.Splits) == 0 && len(row.Attachments) == 0:
		if flowScanned {
			if row.Amount.IsNegative() && maybePayment {
				return unknown, ""
			}
			return asFlow, ""
		}
		return asStored, ""
	default:
		// A receipt, a file or the assistant may have used either way, and older entries do not say
		// where they came from.
		return unknown, ""
	}
}

// read decides about every row without a mark.
func read(in Records, reading Reading) []entry {
	matches := matchesOf(in.Account)
	var balances, statements []string
	for _, row := range in.Rows {
		_, checks := bookingOf(row, false, in.FlowScanned)
		if row.DebtMark.Of(row.ID) {
			checks = row.DebtMark.Checks
		}
		switch checks {
		case domain.DebtChecksBalance:
			balances = append(balances, dayOf(row))
		case domain.DebtChecksStatement:
			statements = append(statements, dayOf(row))
		}
	}
	slices.Sort(balances)
	slices.Sort(statements)
	entries := make([]entry, len(in.Rows))
	for i, row := range in.Rows {
		if row.DebtMark.Of(row.ID) {
			if in.reopens(row, matches) {
				entries[i] = choose(reading, domain.DebtTurned, domain.DebtKept)
				entries[i].stated = row.DebtMark.Stated
			}
			continue
		}
		entries[i] = decide(row, in, matches, balances, statements, reading)
		entries[i].stated = statedFrom(row, matches)
	}
	return entries
}

func decide(row domain.Transaction, in Records, matches []match, balances, statements []string, reading Reading) entry {
	booked, checks := bookingOf(row, in.Payments[row.ID], in.FlowScanned)
	if booked == asStored {
		return entry{read: domain.DebtTurned, checks: checks}
	}
	if stated := statedFrom(row, matches); stated != "" {
		matched := slices.IndexFunc(matches, func(m match) bool { return m.day >= stated })
		adjusted := slices.IndexFunc(statements, func(on string) bool { return on >= stated })
		switch {
		case adjusted >= 0 && (matched < 0 || statements[adjusted] <= matches[matched].day):
			return entry{read: domain.DebtKept}
		case matched >= 0:
			return entry{read: domain.DebtTurned}
		}
	}
	return unchecked(booked, dayOf(row), balances, reading, in.Unsynced)
}

// unchecked decides about a row that is on no statement.
func unchecked(booked booking, on string, balances []string, reading Reading, unsynced bool) entry {
	switch {
	case len(balances) > 0 && balances[len(balances)-1] > on:
		return entry{read: domain.DebtKept}
	case len(balances) > 0 && balances[len(balances)-1] == on:
		// Made on the day somebody set the balance, and it does not say whether before or after.
		return choose(reading, domain.DebtKept, domain.DebtKeptAfter)
	case booked == asFlow && !unsynced:
		return entry{read: domain.DebtKept}
	case booked == asFlow && reading == Undecided:
		return entry{alone: true}
	case booked == asFlow:
		return entry{read: domain.DebtKept, alone: true, chosen: true}
	default:
		return choose(reading, domain.DebtTurned, domain.DebtKept)
	}
}

// doubtful reports whether a converted row was read as a purchase only because nothing spoke for a
// payment, and still is as it was then.
func doubtful(row domain.Transaction) bool {
	mark := row.DebtMark
	return mark.Of(row.ID) && mark.Read == domain.DebtKept && !mark.Chosen && mark.CoveredBy == "" &&
		row.Amount.Amount == mark.Was && row.Amount.IsNegative()
}

// reopens reports whether something speaks for a payment by now, for example because the other side
// came in from another device. A statement that agreed with the row settles it.
func (in Records) reopens(row domain.Transaction, matches []match) bool {
	if !in.Payments[row.ID] || !doubtful(row) {
		return false
	}
	stated := statedFrom(row, matches)
	return stated == "" || !slices.ContainsFunc(matches, func(m match) bool { return m.day >= stated })
}

func choose(reading Reading, shown, typed domain.DebtRead) entry {
	switch reading {
	case AsShown:
		return entry{read: shown, open: true, chosen: true}
	case AsTyped:
		return entry{read: typed, open: true, chosen: true}
	default:
		return entry{open: true}
	}
}

// turnAll keeps every balance on every day: all entries were booked the way the account stores them.
func turnAll(in Records) []entry {
	entries := make([]entry, len(in.Rows))
	for i, row := range in.Rows {
		if !row.DebtMark.Of(row.ID) {
			booked, checks := bookingOf(row, false, in.FlowScanned)
			entries[i] = entry{read: domain.DebtTurned, checks: checks, chosen: booked != asStored}
		}
	}
	return entries
}

// match is a balance that agreed with a statement: the day of the statement, and when it was compared.
type match struct {
	day string
	at  time.Time
}

// matchesOf are the statements the account agreed with, in order.
func matchesOf(account domain.Account) []match {
	var out []match
	for _, r := range account.Reconciliations {
		if !r.Forced && r.DifferenceMinor == 0 {
			out = append(out, match{dateutil.CalendarDayUTC(r.Through()).Format(day), r.At})
		}
	}
	slices.SortStableFunc(out, func(a, b match) int { return cmp.Compare(a.day, b.day) })
	return out
}

// statedFrom is the first day whose statement can have a row, or "" when it is not cleared. A row
// that was ticked after a match is on a later statement, even when it is dated before it.
func statedFrom(row domain.Transaction, matches []match) string {
	if !row.Cleared {
		return ""
	}
	from := dayOf(row)
	for _, m := range matches {
		if m.day >= from && !m.at.IsZero() && row.ClearedAt.After(m.at) {
			from = m.day + "+" // sorts after that day and before the next
		}
	}
	return from
}

// corrections are the converted corrections, in the order they count.
func corrections(rows []domain.Transaction) []*domain.Transaction {
	var out []*domain.Transaction
	for i := range rows {
		if rows[i].DebtMark.Of(rows[i].ID) && rows[i].DebtMark.Checks != "" {
			out = append(out, &rows[i])
		}
	}
	slices.SortFunc(out, func(a, b *domain.Transaction) int {
		return cmp.Or(cmp.Compare(a.DebtMark.Day, b.DebtMark.Day), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// makeUp lets every correction absorb what the kept entries before it had wrong, which is twice their
// amount, and reports whether it changed anything. It only looks at what the marks say, so that what
// a person edits or deletes afterwards stays the way they left it.
func makeUp(rows []domain.Transaction) (changed, ok bool) {
	checks := corrections(rows)
	present := make(map[string]*domain.Transaction, len(checks))
	for _, c := range checks {
		present[c.ID] = c
	}
	kept := map[string]*domain.DebtMark{}
	covers := map[string]map[string]int64{}
	for i := range rows {
		mark := rows[i].DebtMark
		if !mark.Of(rows[i].ID) || mark.Read != domain.DebtKept && mark.Read != domain.DebtKeptAfter {
			continue
		}
		if mark.CoveredBy == "" || present[mark.CoveredBy] != nil {
			if by := coveredBy(mark, checks); by != mark.CoveredBy {
				renewed := *mark
				renewed.CoveredBy = by
				mark, rows[i].DebtMark, changed = &renewed, &renewed, true
			}
		}
		kept[mark.ID] = mark
		if covers[mark.CoveredBy] == nil {
			covers[mark.CoveredBy] = map[string]int64{}
		}
		covers[mark.CoveredBy][mark.ID] = mark.Was
	}
	ok = true
	for _, c := range checks {
		wanted, had := covers[c.ID], c.DebtMark.Covers
		if wanted == nil {
			wanted = map[string]int64{}
		}
		for id, was := range had {
			if kept[id] == nil {
				wanted[id] = was // deleted since, which does not undo the correction
			}
		}
		delta, fits := int64(0), true
		same := len(wanted) == len(had)
		for _, id := range sortedKeys(wanted) {
			if was, before := had[id]; !before || was != wanted[id] {
				same = false
			}
			delta, fits = add(delta, wanted[id], fits)
		}
		if same {
			continue
		}
		for _, id := range sortedKeys(had) {
			back, fine := negate(had[id], fits)
			delta, fits = add(delta, back, fine)
		}
		delta, fits = add(delta, delta, fits)
		delta, fits = negate(delta, fits)
		c.Amount.Amount, fits = add(c.Amount.Amount, delta, fits)
		renewed := *c.DebtMark
		renewed.Covers, c.DebtMark = wanted, &renewed
		changed, ok = true, ok && fits
	}
	return changed, ok
}

// madeUp reports whether makeUp has nothing to do, without copying a row. Records of two devices that
// have both converted can come together with a correction that lacks an entry.
func madeUp(rows []domain.Transaction) bool {
	checks := corrections(rows)
	present := make(map[string]*domain.DebtMark, len(checks))
	for _, c := range checks {
		present[c.ID] = c.DebtMark
	}
	for i := range rows {
		mark := rows[i].DebtMark
		if !mark.Of(rows[i].ID) || mark.Read != domain.DebtKept && mark.Read != domain.DebtKeptAfter {
			continue
		}
		by := present[mark.CoveredBy]
		if by == nil && mark.CoveredBy != "" {
			continue // its correction was deleted
		}
		if coveredBy(mark, checks) != mark.CoveredBy {
			return false
		}
		if by != nil {
			if was, listed := by.Covers[mark.ID]; !listed || was != mark.Was {
				return false
			}
		}
	}
	// An entry that is covered by one correction must not be on the list of another.
	for i := range rows {
		mark := rows[i].DebtMark
		if !mark.Of(rows[i].ID) || mark.Read != domain.DebtKept && mark.Read != domain.DebtKeptAfter {
			continue
		}
		for _, c := range checks {
			if _, listed := c.DebtMark.Covers[mark.ID]; listed && c.ID != mark.CoveredBy {
				return false
			}
		}
	}
	return true
}

// coveredBy is the first correction that made the balance right with this entry in it.
func coveredBy(mark *domain.DebtMark, checks []*domain.Transaction) string {
	reaches := func(c *domain.Transaction) bool {
		if c.DebtMark.Checks == domain.DebtChecksStatement {
			return mark.Stated != "" && c.DebtMark.Day >= mark.Stated
		}
		return c.DebtMark.Day > mark.Day || c.DebtMark.Day == mark.Day && mark.Read != domain.DebtKeptAfter
	}
	for _, kind := range []domain.DebtChecks{domain.DebtChecksStatement, domain.DebtChecksBalance} {
		for _, c := range checks {
			if c.DebtMark.Checks == kind && reaches(c) {
				return c.ID
			}
		}
	}
	return ""
}

func sortedKeys(m map[string]int64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
