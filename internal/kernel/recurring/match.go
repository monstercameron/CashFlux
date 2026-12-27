// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

// A payment arrives near its due date, so only due dates from matchBefore days ago until
// matchAhead days from now are looked at.
const (
	matchBefore = 45
	matchAhead  = 10
)

// refusedKey is where the pairs that somebody took apart are stored: a JSON list of occurrence and
// transaction, joined by "|".
const refusedKey = "cashflux:billmatch:refused"

func (s service) Match(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "recurring.match", Needs: kernel.Automatic, Plan: match})
}

// matchChanged matches when a payment that did not come from this area is new or has changed.
func matchChanged(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(deltas, func(d kernel.Delta[domain.Transaction]) bool {
		return d.After != nil && canPay(*d.After)
	}) {
		return nil
	}
	return match(tx)
}

// canPay reports whether a transaction could be the payment of a bill. What the app booked itself
// already belongs to a due date.
func canPay(t domain.Transaction) bool {
	return t.Amount.IsNegative() && !t.IsTransfer() && !t.IsBalanceCheckpoint() && t.Source != domain.TxnSourceRecurring
}

// match links every payment that can only belong to one due date to it.
func match(tx *kernel.Tx) error {
	items, err := kernelread.Recurring(tx)
	if err != nil || len(items) == 0 {
		return err
	}
	known, err := readDates(tx)
	if err != nil {
		return err
	}
	aliases, err := kernel.List(tx, kernel.PayeeAliases)
	if err != nil {
		return err
	}
	names := payeealias.NewResolver(aliases)
	open, err := openDates(tx, known, names, items)
	if err != nil || len(open) == 0 {
		return err
	}
	transactions, err := kernel.List(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	from, to := reach(open)
	var payments []billmatch.Txn
	for _, t := range transactions {
		if canPay(t) && !t.Date.Before(from) && !t.Date.After(to) {
			payments = append(payments, billmatch.Txn{ID: t.ID, Date: t.Date, Payee: names.Resolve(cmp.Or(t.Payee, t.Desc)),
				CategoryID: t.CategoryID, AmountMinor: t.Amount.Amount, Currency: t.Amount.Currency})
		}
	}
	for _, m := range billmatch.AutoMatches(open, payments, known.Matched) {
		if err := kernel.Put(tx, kernel.TxnLinks, matched(m.RecurringID, m.DueDate, m.TxnID, tx.Now())); err != nil {
			return err
		}
	}
	return nil
}

// reach returns the earliest and latest instants on which a payment can fall within
// billmatch.DateWindowDays of any open occurrence, with margin for time-of-day and timezones.
func reach(open []billmatch.Occurrence) (from, to time.Time) {
	for _, o := range open {
		for _, day := range []time.Time{o.DueDate, o.Day} {
			if day.IsZero() {
				continue
			}
			if early := day.AddDate(0, 0, -billmatch.DateWindowDays-1); from.IsZero() || early.Before(from) {
				from = early
			}
			if late := day.AddDate(0, 0, billmatch.DateWindowDays+2); late.After(to) {
				to = late
			}
		}
	}
	return from, to
}

// matched is the record that a transaction pays a due date. Its id follows from the due date, so
// two devices that find the same payment make the same record.
func matched(itemID string, due time.Time, transactionID string, now time.Time) domain.TxnLink {
	return domain.TxnLink{ID: "billmatch-" + billmatch.Key(itemID, due), Kind: domain.TxnLinkBillMatch,
		TxnIDs: []string{transactionID}, RecurringID: itemID, OccurrenceDate: due, CreatedAt: now}
}

// madeFrom links a new bill to the payment that it was made from. It leaves out a payment that is gone
// by now, that cannot pay a bill or that already pays another one: the bill is right without it.
func madeFrom(tx *kernel.Tx, item domain.Recurring, transactionID string) error {
	payment, exists, err := kernel.Get(tx, kernel.Transactions, transactionID)
	if err != nil || !exists || !canPay(payment) || !item.Amount.IsNegative() {
		return err
	}
	known, err := readDates(tx)
	if err != nil {
		return err
	}
	for _, taken := range known.Matched {
		if taken == transactionID {
			return nil
		}
	}
	return kernel.Put(tx, kernel.TxnLinks, matched(item.ID, paidDate(item, payment.Date), transactionID, tx.Now()))
}

// paidDate returns the due date that a payment on a day was for: the one of the item's rhythm within
// reach of matching, or else the day itself.
func paidDate(item domain.Recurring, paid time.Time) time.Time {
	paid = dateutil.CalendarDayUTC(paid)
	reach := paid.AddDate(0, 0, billmatch.DateWindowDays)
	due := item.NextDue
	for due.After(reach) {
		due = item.Cadence.Prev(due)
	}
	if due.Before(paid.AddDate(0, 0, -billmatch.DateWindowDays)) {
		return paid
	}
	return due
}

// openDates returns the due dates of bills around today that the app has not booked.
func openDates(tx *kernel.Tx, known dates, names *payeealias.Resolver, items []domain.Recurring) ([]billmatch.Occurrence, error) {
	refused, err := refusedPairs(tx)
	if err != nil {
		return nil, err
	}
	today := tx.Today()
	var out []billmatch.Occurrence
	for _, item := range items {
		size, err := item.Amount.AbsChecked()
		if err != nil || !item.Amount.IsNegative() {
			continue
		}
		for _, p := range kernelread.ByDay(item).Payments(today.AddDate(0, 0, -matchBefore), today.AddDate(0, 0, matchAhead)) {
			due := p.Scheduled
			booked, err := known.Booked(item.ID, due)
			if err != nil {
				return nil, err
			}
			if booked {
				continue
			}
			occurrence := billmatch.Occurrence{RecurringID: item.ID, DueDate: due, Day: p.Day, Payee: names.Resolve(item.Label),
				CategoryID: item.CategoryID, AmountMinor: size.Amount, Currency: size.Currency}
			for _, pair := range refused {
				if transactionID, ok := strings.CutPrefix(pair, billmatch.Key(item.ID, due)+"|"); ok {
					occurrence.NotTxnIDs = append(occurrence.NotTxnIDs, transactionID)
				}
			}
			out = append(out, occurrence)
		}
	}
	return out, nil
}

func refusedPairs(r kernel.Reader) ([]string, error) {
	raw, ok, err := kernel.Value(r, kernel.Values, refusedKey)
	if err != nil || !ok {
		return nil, err
	}
	var pairs []string
	if err := json.Unmarshal([]byte(raw), &pairs); err != nil {
		return nil, fmt.Errorf("recurring: read the matches that were taken apart: %w", err)
	}
	return pairs, nil
}

func (s service) Unmatch(ctx context.Context, transactionID string) (kernel.Receipt, error) {
	return s.do(ctx, "unmatch", func(tx *kernel.Tx) error {
		links, err := kernel.List(tx, kernel.TxnLinks)
		if err != nil {
			return err
		}
		refused, err := refusedPairs(tx)
		if err != nil {
			return err
		}
		found := false
		for _, link := range links {
			item, due, ok := link.OccurrenceRef()
			if !ok || !link.HasTxn(transactionID) {
				continue
			}
			found = true
			if _, err := kernel.Delete(tx, kernel.TxnLinks, link.ID); err != nil {
				return err
			}
			refused = append(refused, billmatch.Key(item, due)+"|"+transactionID)
		}
		if !found {
			return problem("transaction", ProblemMatched)
		}
		raw, err := json.Marshal(refused)
		if err != nil {
			return fmt.Errorf("recurring: remember the match that was taken apart: %w", err)
		}
		return kernel.SetValue(tx, kernel.Values, refusedKey, string(raw))
	})
}

// reopen follows deleted transactions and matches: a payment that is gone no longer pays anything,
// and a due date without its payment is open again.
func reopen(tx *kernel.Tx) error {
	if err := dropMatches(tx); err != nil {
		return err
	}
	deltas, err := kernel.Deltas(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	var gone []domain.TxnLink
	for _, d := range deltas {
		if d.After == nil && d.Before != nil {
			if _, _, ok := d.Before.OccurrenceRef(); ok {
				gone = append(gone, *d.Before)
			}
		}
	}
	if len(gone) == 0 {
		return nil
	}
	// The latest first, so that the next due date can go back over several of them.
	slices.SortFunc(gone, func(a, b domain.TxnLink) int { return b.OccurrenceDate.Compare(a.OccurrenceDate) })
	known, err := readDates(tx)
	if err != nil {
		return err
	}
	for _, link := range gone {
		if err := goBack(tx, known, link); err != nil {
			return err
		}
	}
	return nil
}

// goBack returns the next due date of an item to one whose match is gone, when it had already moved
// on. It only does so within reach of matching and when everything after it is dealt with, so that
// nothing long past is booked anew. It also goes back to one that is marked, because the mark can still be
// taken back.
func goBack(tx *kernel.Tx, known dates, link domain.TxnLink) error {
	item, exists, err := kernel.Get(tx, kernel.Recurring, link.RecurringID)
	if err != nil || !exists {
		return err
	}
	item = kernelread.ByDay(item)
	due := dateutil.CalendarDayUTC(link.OccurrenceDate)
	earliest := tx.Today().AddDate(0, 0, -matchBefore)
	if !due.Before(item.NextDue) || due.Before(earliest) || len(item.DueDates(due, due)) == 0 {
		return nil
	}
	if _, again := known.Matched[billmatch.Key(item.ID, due)]; again {
		return nil
	}
	if booked, err := known.Booked(item.ID, due); err != nil || booked {
		return err
	}
	back := item.DueOn(due)
	next, err := known.Next(back.Advance())
	if err != nil || next.NextDue.Before(item.NextDue) {
		return err
	}
	return kernel.Put(tx, kernel.Recurring, back)
}

// dropMatches deletes the matches of deleted transactions.
func dropMatches(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	gone := map[string]bool{}
	for _, d := range deltas {
		if d.After == nil {
			gone[d.ID] = true
		}
	}
	if len(gone) == 0 {
		return nil
	}
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	for _, link := range links {
		if link.Kind == domain.TxnLinkBillMatch && gone[link.Primary()] {
			if _, err := kernel.Delete(tx, kernel.TxnLinks, link.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// oneMatch makes sure that a new match is the only one of its due date and of its transaction.
func oneMatch(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	for _, d := range deltas {
		if d.After == nil {
			continue
		}
		item, due, ok := d.After.OccurrenceRef()
		if !ok {
			continue
		}
		for _, other := range links {
			otherItem, otherDue, ok := other.OccurrenceRef()
			if !ok || other.ID == d.ID {
				continue
			}
			if other.HasTxn(d.After.Primary()) || billmatch.Key(otherItem, otherDue) == billmatch.Key(item, due) {
				return fmt.Errorf("%w: match %q competes with %q", kernel.ErrConflict, d.ID, other.ID)
			}
		}
	}
	return nil
}
