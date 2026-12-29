// SPDX-License-Identifier: MIT

package repay

import (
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

// A payment lowers a loan by its whole amount, so the part of it that is interest, and the part that
// is taxes and insurance, are entries of their own on the loan (#561). Their ids start with these, and
// the loan and the month follow.
const (
	InterestPrefix = "loan-interest-"
	IncludedPrefix = "loan-included-"
)

// ShareID is the id of such an entry, so that the same month is never booked twice.
func ShareID(prefix, accountID string, day time.Time) string {
	return prefix + accountID + "-" + MonthOf(day)
}

// IsShare reports whether an id is that of booked interest, or of taxes and insurance, of a loan.
func IsShare(accountID, id string) bool {
	_, okInt := ShareMonthOf(InterestPrefix, accountID, id)
	_, okInc := ShareMonthOf(IncludedPrefix, accountID, id)
	return okInt || okInc
}

// ShareMonthOf returns the calendar month of a loan share id (stripping any collision suffix such
// as "-next" or "-next-2"), and false when id is not a share of prefix for accountID.
func ShareMonthOf(prefix, accountID, id string) (string, bool) {
	key, ok := strings.CutPrefix(id, prefix+accountID+"-")
	if !ok {
		return "", false
	}
	return monthOfKey(key), true
}

// IsShareFor reports whether id is a share of prefix for accountID in month (canonical or suffixed).
func IsShareFor(prefix, accountID, month, id string) bool {
	m, ok := ShareMonthOf(prefix, accountID, id)
	return ok && m == monthOfKey(month)
}

// MonthOf is the calendar month of a day, as in "2026-05".
func MonthOf(day time.Time) string { return dateutil.CalendarDayUTC(day).Format("2006-01") }

// yearMonth is a zero-allocation integer key for a day's UTC calendar month.
func yearMonth(day time.Time) int {
	y, m, _ := dateutil.CalendarDayUTC(day).Date()
	return y*12 + int(m)
}

// rowsThrough returns the entries on or before today, returning rows without copying when none is
// dated after today.
func rowsThrough(rows []domain.Transaction, today time.Time) []domain.Transaction {
	for i := range rows {
		if dateutil.CalendarDayUTC(rows[i].Date).After(today) {
			out := make([]domain.Transaction, 0, len(rows))
			for j := range rows {
				if !dateutil.CalendarDayUTC(rows[j].Date).After(today) {
					out = append(out, rows[j])
				}
			}
			return out
		}
	}
	return rows
}

// Book is one loan with its entries, for working out which part of a payment is no repayment.
type Book struct {
	Account domain.Account
	// Rows are the entries of this loan.
	Rows []domain.Transaction
	// Confirmed is the day somebody last said what is owed, or zero.
	Confirmed time.Time
	// confirmations are all days on which somebody did, in order.
	confirmations []time.Time
	convention    reconcile.Convention
	// home is the household whose bills pay the loan, or nil. See AskedBy.
	home *Household
	// lowered are the payments that a change made smaller.
	lowered map[string]bool
	// left is what is not booked, because it was left out. See LeavesOut.
	left leftOut
	// otherIDs are share ids of this loan that already exist on another account (damaged or moved).
	otherIDs map[string]bool
}

// NewBook returns the book of a loan. rows may hold entries of other accounts as well. now is the
// kernel's clock.
func NewBook(account domain.Account, rows []domain.Transaction, now time.Time) *Book {
	b := &Book{Account: account, confirmations: confirmedOn(account, now), convention: reconcile.ConventionFor(account)}
	if n := len(b.confirmations); n > 0 {
		b.Confirmed = b.confirmations[n-1]
	}
	own := 0
	for i := range rows {
		if rows[i].AccountID == account.ID {
			own++
		}
	}
	b.Rows = make([]domain.Transaction, 0, own) // a transaction is large, and a list that grows copies it again and again
	for i := range rows {
		if rows[i].AccountID == account.ID {
			b.Rows = append(b.Rows, rows[i])
		} else if IsShare(account.ID, rows[i].ID) {
			if b.otherIDs == nil {
				b.otherIDs = map[string]bool{}
			}
			b.otherIDs[rows[i].ID] = true
		}
	}
	return b
}

// newReadBook returns a read-only Book without copying rows when all entries already belong to account.
func newReadBook(account domain.Account, rows []domain.Transaction, now time.Time) *Book {
	for i := range rows {
		if rows[i].AccountID != account.ID {
			return NewBook(account, rows, now)
		}
	}
	b := &Book{Account: account, Rows: rows, confirmations: confirmedOn(account, now), convention: reconcile.ConventionFor(account)}
	if n := len(b.confirmations); n > 0 {
		b.Confirmed = b.confirmations[n-1]
	}
	return b
}

// confirmedOn are the days on which somebody said what is owed on a debt, in order.
func confirmedOn(account domain.Account, now time.Time) []time.Time {
	var confirmed []time.Time
	add := func(day time.Time) {
		if !day.IsZero() && !dateutil.Mistyped(day) {
			confirmed = append(confirmed, day)
		}
	}
	for _, day := range account.PastConfirmed {
		add(day)
	}
	if !account.BalanceAsOf.IsZero() {
		add(dateutil.RecordedDay(account.BalanceAsOf, now))
	}
	for _, match := range account.Reconciliations {
		add(dateutil.CalendarDayUTC(match.Through()))
	}
	slices.SortFunc(confirmed, time.Time.Compare)
	return confirmed
}

// AskedBy tells the book which bills ask for the payments of the loan, so that taxes and insurance are booked for the due
// date that a payment is for on every page (Payments.allocate). Without it the loan is taken to have no bill.
func (b *Book) AskedBy(h *Household) *Book {
	b.home = h
	return b
}

// Stated is what an entry does to the balance as a person reads it: a payment is positive.
func (b *Book) Stated(row domain.Transaction) int64 {
	return reconcile.Stated(row.Amount.Amount, b.convention)
}

// Stored is the amount of an entry on this loan that does that to the balance.
func (b *Book) Stored(stated int64) money.Money {
	return money.New(reconcile.Stored(stated, b.convention), b.Account.Currency)
}

// Find returns the place of an entry in Rows, or -1.
func (b *Book) Find(id string) int {
	return slices.IndexFunc(b.Rows, func(row domain.Transaction) bool { return row.ID == id })
}

// idUsed reports whether id is already taken on this loan or by a moved share on another account.
func (b *Book) idUsed(id string) bool {
	return b.Find(id) >= 0 || b.otherIDs[id]
}

// FreeShareID returns the canonical share id for month, or a suffixed id when that id is already
// taken on this loan or by a moved share on another account.
func (b *Book) FreeShareID(prefix, month string) string {
	id := prefix + b.Account.ID + "-" + month
	for n := 1; b.idUsed(id); n++ {
		id = prefix + b.Account.ID + "-" + includedKey(month, n)
	}
	return id
}

// ShareCategory returns the category of the latest expense share entry with prefix. An entry that
// was turned into money coming in (Stated >= 0) says nothing about what is charged.
func (b *Book) ShareCategory(prefix string) string {
	var latest domain.Transaction
	for _, row := range b.Rows {
		if strings.HasPrefix(row.ID, prefix) && row.CategoryID != "" && b.Stated(row) < 0 && !row.Date.Before(latest.Date) {
			latest = row
		}
	}
	return latest.CategoryID
}

// FindShare returns the place of a share entry for a calendar month (exact key first, then a
// suffixed key created when the canonical id lives on another account), or -1.
func (b *Book) FindShare(prefix, month string) int {
	if i := b.Find(prefix + b.Account.ID + "-" + month); i >= 0 {
		return i
	}
	return slices.IndexFunc(b.Rows, func(row domain.Transaction) bool {
		return IsShareFor(prefix, b.Account.ID, month, row.ID)
	})
}

// dropExtraShares removes any unprotected share entries of part for month other than keepID.
func (b *Book) dropExtraShares(part Part, month, keepID string) []Booked {
	var done []Booked
	var kept []domain.Transaction
	for i, row := range b.Rows {
		if row.ID != keepID && !Protected(row) && IsShareFor(part.Prefix, b.Account.ID, month, row.ID) {
			if kept == nil {
				kept = append(make([]domain.Transaction, 0, len(b.Rows)-1), b.Rows[:i]...)
			}
			entry := row
			done = append(done, Booked{Change: Change{Before: &entry}})
			continue
		}
		if kept != nil {
			kept = append(kept, row)
		}
	}
	if kept != nil {
		b.Rows = kept
	}
	return done
}

// IsPayment reports whether an entry is money that was transferred to the loan.
func (b *Book) IsPayment(row *domain.Transaction) bool {
	return row != nil && !row.Date.IsZero() && !dateutil.Mistyped(row.Date) && row.AccountID == b.Account.ID && row.IsTransfer() && b.Stated(*row) > 0
}

// IsCharge reports whether an entry is something the lender charged, as opposed to what is booked here.
func (b *Book) IsCharge(row domain.Transaction) bool {
	return row.AccountID == b.Account.ID && !row.IsTransfer() && b.Stated(row) < 0 && !row.IsBalanceCheckpoint() &&
		!strings.HasPrefix(row.ID, reconcile.AdjustmentPrefix) &&
		!strings.HasPrefix(row.ID, InterestPrefix) && !strings.HasPrefix(row.ID, IncludedPrefix)
}

// Charged reports whether the month of a day has a charge of about that size: half of it to double.
// stated is below zero.
func (b *Book) Charged(day time.Time, stated int64) bool {
	return slices.ContainsFunc(b.Rows, func(row domain.Transaction) bool {
		return MonthOf(row.Date) == MonthOf(day) && b.IsCharge(row) && fits(b.Stated(row), stated)
	})
}

// fits reports whether a charge is of about a size: half of it to double. Both are below zero.
func fits(is, stated int64) bool { return is <= stated-is && is-stated >= stated }

// lender reports what the lender's own charge in the month of a payment stands for: the interest of that month, or that
// of all months that the payment is charged for, when it is nearer to it. Both are below zero.
func (b *Book) lender(day time.Time, month, all int64) (own, every bool) {
	for _, row := range b.Rows {
		if MonthOf(row.Date) != MonthOf(day) || !b.IsCharge(row) {
			continue
		}
		is := b.Stated(row)
		one := fits(is, month)
		if fits(is, all) && (!one || all < month && is-all < month-is) {
			return true, true
		}
		own = own || one
	}
	return own, false
}

// Interest is what was owed before a payment for the whole months since the one before it, or since
// the debt was confirmed, and for one month at least, without the months that the lender charged. An unknown rate gives none.
func (b *Book) Interest(payment domain.Transaction) (int64, error) {
	if b.byDue() {
		return b.interestForPayment(payment)
	}
	return b.interestOn(payment.Date)
}

// interestOn is what the interest of a payment on a day comes to, which is zero when all of its rates are.
func (b *Book) interestOn(day time.Time) (int64, error) {
	c, err := b.charge(dateutil.CalendarDayUTC(day))
	return c.amount, err
}

// FreeWith reports whether a payment on a day costs no interest with the terms of another state of the loan.
func (b *Book) FreeWith(terms domain.Account, day time.Time) (bool, error) {
	then := *b
	then.Account = terms
	amount, err := then.Interest(domain.Transaction{Date: day})
	return amount <= 0, err
}

// charge is what a payment has to be charged.
type charge struct {
	amount int64
	// rates are the yearly rates of the months that it is charged for, with its own as the last. The lender's own charge
	// takes the place of a month, so there are none when it stands for all of them.
	rates []float64 // float: as the account stores them
}

// priceCharge turns missed-month rates and the target month's rate into a charge, leaving out what
// the lender already charged (checkLender).
func priceCharge(owed int64, missedRates []float64, targetAPR float64, checkLender func(month, all int64) (own, every bool)) (charge, error) { // float: rates as the account stores them
	month, err := Interest(owed, targetAPR, 1)
	if err != nil {
		return charge{}, err
	}
	withTarget := append(slices.Clone(missedRates), targetAPR)
	all, err := InterestAt(owed, withTarget)
	if err != nil {
		return charge{}, err
	}
	own, every := checkLender(-month, -all)
	switch {
	case every:
		return charge{}, nil
	case own:
		rest, err := InterestAt(owed, missedRates)
		return charge{rest, missedRates}, err
	}
	return charge{all, withTarget}, nil
}

// charge returns what a payment on a day is charged on what was owed. A month in which nothing was paid has the rate of
// the loan's due date, whatever bill pays it, so that a changed bill changes no interest.
func (b *Book) charge(day time.Time) (charge, error) {
	before, err := ledger.BalanceThrough(b.Account, b.Rows, day.AddDate(0, 0, -1))
	if err != nil {
		return charge{}, err
	}
	owed, err := money.Neg(reconcile.Stated(before.Amount, b.convention))
	if err != nil {
		return charge{}, err
	}
	rates, err := b.missedRates(owed, day)
	if err != nil {
		return charge{}, err
	}
	return priceCharge(owed, rates, b.Account.RateAPROnOrZero(day), func(month, all int64) (bool, bool) {
		return b.lender(day, month, all)
	})
}

// missedRates returns the yearly rate of each month before that of a payment in which nothing was paid, and that the
// lender did not charge.
func (b *Book) missedRates(owed int64, day time.Time) (rates []float64, err error) { // float: the rates as the account stores them
	missed := 0
	if since := b.since(day); !since.IsZero() {
		missed = max(0, Months(since, day)-1)
	}
	for back := missed; back > 0; back-- {
		due := b.dueIn(dateutil.AddMonths(dateutil.MonthStart(day), -back), day)
		apr := b.Account.RateAPROnOrZero(due)
		month, err := Interest(owed, apr, 1)
		if err != nil {
			return nil, err
		}
		if !b.Charged(due, -month) { // the lender's own charge is owed already
			rates = append(rates, apr)
		}
	}
	return rates, nil
}

// dueIn is the due date of the loan itself in a month, or the day of the month of a payment when nobody said which it is.
func (b *Book) dueIn(month, payment time.Time) time.Time {
	day := dayOf(b.Account)
	if day == 0 {
		day = payment.Day()
	}
	return bills.NextDue(day, month)
}

// since is the day of the last payment before a day, or the one on which the debt was confirmed when that
// was later. It is zero without either.
func (b *Book) since(day time.Time) time.Time {
	since := b.Confirmed
	for _, row := range b.Rows {
		if at := dateutil.CalendarDayUTC(row.Date); b.IsPayment(&row) && at.Before(day) && at.After(since) {
			since = at
		}
	}
	return since
}

// isLast reports whether a payment pays off the loan and what is included on top. others is how many due dates other
// payments of its day completed: the entries of those are owed as well.
func (b *Book) isLast(payment domain.Transaction, included int64, others int) bool {
	paid := b.Stated(payment)
	if included <= 0 || paid <= included {
		return false
	}
	rest, owed, err := b.owedBefore(payment, others)
	if err != nil || owed <= 0 || owed > paid-included {
		return false
	}
	interest, ok := b.pendingInterest(payment, rest)
	if !ok {
		return false
	}
	return interest <= paid-included-owed
}

// pendingInterest returns the interest not yet booked that payment would carry given the rows in rest.
func (b *Book) pendingInterest(payment domain.Transaction, rest []domain.Transaction) (int64, bool) {
	if b.byDue() {
		if b.confirmedAfter(payment) {
			return 0, true
		}
		without := &Book{Account: b.Account, Rows: append(slices.Clone(rest), payment), Confirmed: b.Confirmed, confirmations: b.confirmations, convention: b.convention, home: b.home, otherIDs: b.otherIDs}
		plan, err := without.newDuePlan()
		if err != nil {
			return 0, true
		}
		if idx := slices.IndexFunc(plan.anchors, func(a interestAnchor) bool { return a.payment.ID == payment.ID }); idx >= 0 && plan.anchors[idx].entry == "" {
			if c, err := plan.chargeAt(idx, ""); err == nil {
				return c.amount, true
			}
		}
		return 0, true
	}
	day := dateutil.CalendarDayUTC(payment.Date)
	if b.FindShare(InterestPrefix, MonthOf(day)) >= 0 {
		return 0, true
	}
	without := &Book{Account: b.Account, Rows: rest, Confirmed: b.Confirmed, confirmations: b.confirmations, convention: b.convention, otherIDs: b.otherIDs}
	entry, err := without.bookFor(InterestPart, payment, nil, nil)
	if err != nil {
		return 0, false
	}
	if entry != nil {
		return -b.Stated(*entry), true
	}
	return 0, true
}

// owedBefore returns what is owed when a payment comes, and the entries without it and without its taxes. others is how
// many of the taxes of that day are not its own.
func (b *Book) owedBefore(payment domain.Transaction, others int) (rest []domain.Transaction, owed int64, err error) {
	rest = slices.DeleteFunc(slices.Clone(b.Rows), func(row domain.Transaction) bool {
		_, its := b.includedEntry(row)
		if its && sameDay(row, payment) {
			others--
			return others < 0
		}
		return row.ID == payment.ID || its && !b.paysOn(row.Date) // that of a payment that moved
	})
	left, err := ledger.BalanceThrough(b.Account, rest, dateutil.CalendarDayUTC(payment.Date))
	if err != nil {
		return nil, 0, err
	}
	return rest, -reconcile.Stated(left.Amount, b.convention), nil
}

// paysOn reports whether there is a payment on a day.
func (b *Book) paysOn(day time.Time) bool {
	return slices.ContainsFunc(b.Rows, func(row domain.Transaction) bool {
		return b.IsPayment(&row) && sameDay(row, domain.Transaction{Date: day})
	})
}

// Missing is the interest of the payments since the debt was confirmed that was never booked, up to
// today. Payments that were saved before their interest was an entry of its own lack it, and what is
// owed is that much higher than the balance says. A month that already had a payment on or before the
// confirmed day is already covered by that confirmation, matching loans/booking.go's once-per-month rule.
func (b *Book) Missing(today time.Time) (int64, error) {
	today = dateutil.CalendarDayUTC(today)
	if b.byDue() {
		return b.missingByDue(today)
	}
	confirmedMonth := map[string]bool{}
	var payments []domain.Transaction
	for _, row := range b.Rows {
		if !b.IsPayment(&row) {
			continue
		}
		at := dateutil.CalendarDayUTC(row.Date)
		if !at.After(b.Confirmed) {
			confirmedMonth[MonthOf(at)] = true
			continue
		}
		if !at.After(today) {
			payments = append(payments, row)
		}
	}
	slices.SortStableFunc(payments, func(x, y domain.Transaction) int { return x.Date.Compare(y.Date) })
	// What is found is owed from then on, so it bears interest as well.
	full := *b
	full.Rows = slices.Clone(b.Rows)
	total := int64(0)
	for i, payment := range payments {
		month := MonthOf(payment.Date)
		if confirmedMonth[month] || i > 0 && MonthOf(payments[i-1].Date) == month || b.FindShare(InterestPrefix, month) >= 0 {
			continue
		}
		amount, err := full.Interest(payment)
		if err != nil {
			return 0, err
		}
		if amount <= 0 {
			continue
		}
		if total, err = money.Add(total, amount); err != nil {
			return 0, err
		}
		full.Rows = append(full.Rows, domain.Transaction{AccountID: b.Account.ID, Date: payment.Date, Amount: b.Stored(-amount)})
	}
	return total, nil
}
