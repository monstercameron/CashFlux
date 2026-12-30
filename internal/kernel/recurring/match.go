// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/billmatches"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Due dates from matchBefore days ago until matchAhead days from now are looked at, and older ones that are open,
// up to longestOpen days ago.
const (
	matchBefore = 45
	matchAhead  = 31
	longestOpen = 366
)

func (s service) Match(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "recurring.match", Needs: kernel.Automatic, Plan: match})
}

// matchChanged matches when a payment that did not come from this area is new, has changed or is gone, and when a
// bill is new or has changed. Another payment can be the one for a due date now: of two that somebody entered for
// it, the second one pays it once the first is deleted. What a person takes apart is left as it is for the moment.
func matchChanged(tx *kernel.Tx) error {
	payments, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	pays := func(t *domain.Transaction) bool { return t != nil && (canPay(*t) || canPayFromTransfer(*t)) }
	bills, err := kernel.Deltas(tx, kernel.Recurring)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(payments, func(d kernel.Delta[domain.Transaction]) bool { return pays(d.Before) || pays(d.After) }) ||
		slices.ContainsFunc(bills, func(d kernel.Delta[domain.Recurring]) bool { return d.After != nil }) {
		return match(tx)
	}
	return nil
}

// canPay reports whether a transaction could be the payment of a bill. What the app booked itself
// already belongs to a due date. Transactions left out of reports never pay a bill.
func canPay(t domain.Transaction) bool {
	return t.Amount.IsNegative() && !t.IsTransfer() && !t.OnlyCorrects() && t.CountsInReports() && t.Source != domain.TxnSourceRecurring
}

// canPayFromTransfer is canPay for money that went to another account of the household.
func canPayFromTransfer(t domain.Transaction) bool {
	return t.IsTransfer() && t.Amount.IsNegative() && t.Source != domain.TxnSourceRecurring
}

// match links every payment that can only belong to one due date to it, by billmatch.Assign.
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
	if err != nil {
		return err
	}
	if len(open) > 0 {
		payments, err := paymentsFor(tx, open, names, items)
		if err != nil {
			return err
		}
		payments = slices.DeleteFunc(payments, func(t billmatch.Txn) bool { return known.Taken[t.ID] })
		for _, m := range billmatch.Assign(open, payments, known.Matched, tx.Today()) {
			if err := kernel.Put(tx, kernel.TxnLinks, matched(m.RecurringID, m.DueDate, m.TxnID, tx.Now())); err != nil {
				return err
			}
		}
	}
	return matchMarkedSpread(tx, items)
}

// paymentsFor returns the transactions of the days around the due dates that can be a payment of one.
func paymentsFor(tx *kernel.Tx, open []billmatch.Occurrence, names *payeealias.Resolver, items []domain.Recurring) ([]billmatch.Txn, error) {
	from, to := reach(open)
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]domain.Account, len(accounts))
	for _, account := range accounts {
		byID[account.ID] = account
	}
	categories, err := kernel.List(tx, kernel.Categories)
	if err != nil {
		return nil, err
	}
	nameOf := make(map[string]string, len(categories))
	for _, category := range categories {
		nameOf[category.ID] = category.Name
	}
	items = slices.DeleteFunc(slices.Clone(items), func(item domain.Recurring) bool {
		return !item.Amount.IsNegative() || paysFollowedDebt(item, accounts)
	})
	type needLeg struct {
		idx  int
		code string
		out  domain.Transaction
	}
	var out []billmatch.Txn
	var needLegs []needLeg
	if err := kernel.EachRef(tx, kernel.Transactions, func(t *domain.Transaction) error {
		if t.Date.Before(from) || t.Date.After(to) {
			return nil
		}
		payment := billmatch.Txn{ID: t.ID, AccountID: t.AccountID, Date: t.Date, CategoryID: t.CategoryID, AmountMinor: t.Amount.Amount, Currency: t.Amount.Currency}
		switch {
		case canPay(*t):
			payment.Payee = names.Resolve(cmp.Or(t.Payee, t.Desc))
			payment.Charge = lookback.PaidWithDebt(byID[t.AccountID], *t, nameOf[t.CategoryID])
		case canPayFromTransfer(*t):
			payment.Transfer = true
			code := ""
			for _, item := range items {
				if pays, _ := txnclassify.TransferPays(item, *t, byID); pays {
					payment.Pays, code = append(payment.Pays, item.ID), item.Amount.Currency
				}
			}
			if len(payment.Pays) == 0 {
				return nil
			}
			if code != t.Amount.Currency {
				needLegs = append(needLegs, needLeg{idx: len(out), code: code, out: *t})
			}
		default:
			return nil
		}
		out = append(out, payment)
		return nil
	}); err != nil {
		return nil, err
	}
	if len(needLegs) > 0 {
		all, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return nil, err
		}
		for _, nl := range needLegs {
			if leg, ok := budgeting.ArrivingLeg(nl.out, all); ok && nl.code == leg.Amount.Currency {
				out[nl.idx].AmountMinor, out[nl.idx].Currency = -leg.Amount.Amount, nl.code
			}
		}
	}
	return out, nil
}

// paysFollowedDebt reports whether a bill pays a debt that asks for a payment itself. Which due date money that
// goes there is for is up to the debt: see repay.Household.
func paysFollowedDebt(item domain.Recurring, accounts []domain.Account) bool {
	debt, ok := txnclassify.DebtPaidBy(item, accounts)
	return ok && debt.DueDayOfMonth > 0 && !debt.MinPayment.IsZero()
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
	if known.Taken[transactionID] {
		return nil
	}
	return kernel.Put(tx, kernel.TxnLinks, matched(item.ID, nearestDue(item, dateutil.CalendarDayUTC(payment.Date)), transactionID, tx.Now()))
}

// openDates returns the due dates of bills around today and those that are open since longer, each with what is
// known about it.
func openDates(tx *kernel.Tx, known dates, names *payeealias.Resolver, items []domain.Recurring) ([]billmatch.Occurrence, error) {
	refused, err := refusedPairs(tx)
	if err != nil {
		return nil, err
	}
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	today := tx.Today()
	var out []billmatch.Occurrence
	for _, item := range items {
		if !item.Amount.IsNegative() {
			continue
		}
		debt, _ := txnclassify.DebtPaidBy(item, accounts)
		item = kernelread.ByDay(item)
		from := today.AddDate(0, 0, -matchBefore)
		if item.NextDue.Before(from) {
			from = latest(item.NextDue, today.AddDate(0, 0, -longestOpen))
		}
		for _, p := range item.Payments(from, today.AddDate(0, 0, matchAhead)) {
			due := p.Scheduled
			size, err := item.AmountOn(due).AbsChecked()
			if err != nil {
				continue
			}
			state, err := known.stateOf(item, due)
			if err != nil {
				return nil, err
			}
			occurrence := billmatch.Occurrence{RecurringID: item.ID, DueDate: due, Day: p.Day, Payee: names.Resolve(item.Label),
				CategoryID: item.CategoryID, AmountMinor: size.Amount, Currency: size.Currency, State: state, Apart: paysFollowedDebt(item, accounts), DebtID: debt.ID}
			for _, pair := range refused {
				if transactionID, ok := billmatch.RefusedTxn(pair, item.ID); ok {
					occurrence.NotTxnIDs = append(occurrence.NotTxnIDs, transactionID)
				}
			}
			out = append(out, occurrence)
		}
	}
	return out, nil
}

// stateOf returns what is known about a due date besides its match.
func (d dates) stateOf(item domain.Recurring, due time.Time) (billmatch.State, error) {
	if at, marked := d.Marked[domain.OccurrenceKey(bills.RecurringBill(item.ID), due)]; marked && bills.Skipped(at) {
		return billmatch.Skipped, nil
	} else if booked, err := d.Booked(item.ID, due); err != nil || booked {
		return billmatch.Booked, err
	} else if marked || due.Before(item.NextDue) {
		return billmatch.Dealt, nil
	}
	return billmatch.Open, nil
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func refusedPairs(r kernel.Reader) ([]string, error) {
	pairs, _, err := kernel.Saved[[]string](r, kernel.Values, billmatch.RefusedKey)
	return pairs, err
}

func (s service) Unmatch(ctx context.Context, match Match) (kernel.Receipt, error) {
	return s.do(ctx, "unmatch", func(tx *kernel.Tx) error { return billmatches.TakeApart(tx, match) })
}

// reopen follows deleted transactions, transactions left out of reports, and matches: a payment
// that is gone or excluded no longer pays anything, and a due date without its payment is open again.
// Only deletions call reopenBooked so toggling ExcludeFromReports never erases a booked occurrence.
func reopen(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	gone := map[string]bool{}
	unusable := map[string]bool{}
	hasRecurring := false
	for _, d := range deltas {
		if d.After == nil {
			gone[d.ID] = true
			unusable[d.ID] = true
			if d.Before != nil && d.Before.Source == domain.TxnSourceRecurring {
				hasRecurring = true
			}
		} else if !d.After.CountsInReports() && (d.Before == nil || d.Before.CountsInReports()) {
			unusable[d.ID] = true
		}
	}
	if hasRecurring {
		if err := reopenBooked(tx, gone); err != nil {
			return err
		}
	}
	return ForgetPayments(tx, unusable)
}

// ForgetPayments deletes the matches of payments that are gone, and opens the due dates again that have
// lost their match in tx.
func ForgetPayments(tx *kernel.Tx, payments map[string]bool) error {
	if err := dropMatches(tx, payments); err != nil {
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
	cancelled, err := kernel.List(tx, kernel.Cancellations)
	if err != nil {
		return err
	}
	for _, link := range gone {
		if err := goBack(tx, known, cancelled, link); err != nil {
			return err
		}
	}
	return nil
}

// goBack returns the next due date of an item to one whose match is gone, when it had already moved
// on. It only does so within reach of matching and when everything after it is dealt with, so that
// nothing long past is booked anew. It also goes back to one that is marked, because the mark can still be
// taken back. When the spread bill is already stopped, it lets go of the due date in history so set-aside
// funds do not stay stuck.
func goBack(tx *kernel.Tx, known dates, cancelled []domain.SubscriptionCancellation, link domain.TxnLink) error {
	item, exists, err := kernel.Get(tx, kernel.Recurring, link.RecurringID)
	if err != nil || !exists {
		return err
	}
	item = kernelread.ByDay(item)
	due := dateutil.CalendarDayUTC(link.OccurrenceDate)
	if _, again := known.Matched[billmatch.Key(item.ID, due)]; again {
		return nil
	}
	if booked, err := known.Booked(item.ID, due); err != nil || booked {
		return err
	}
	marked := cancelwatch.Mark([]domain.Recurring{item}, cancelled)[0]
	letGo := letGoStopped(&item, marked, due, tx.Today())
	rewound := false
	earliest := tx.Today().AddDate(0, 0, -matchBefore)
	if item.RemovedOn.IsZero() && due.Before(item.NextDue) && !due.Before(earliest) && len(item.DueDates(due, due)) > 0 {
		back := item.DueOn(due)
		next, err := known.Next(back.Advance())
		if err != nil {
			return err
		}
		if !next.NextDue.Before(item.NextDue) {
			item.NextDue = due
			rewound = true
		}
	}
	if !letGo && !rewound {
		return nil
	}
	return kernel.Put(tx, kernel.Recurring, item)
}

// dropMatches deletes the matches of deleted transactions.
func dropMatches(tx *kernel.Tx, gone map[string]bool) error {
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

// What would be wrong with two matches. The first has the name of the bill and the due date, the second the name
// and the day of the payment.
const (
	RuleMatch   = "recurring.rule.match"
	RulePaysTwo = "recurring.rule.paysTwo"
)

// rivals finds due dates with two payments, and payments for two due dates.
var rivals = kernel.Rivals(kernel.TxnLinks, domain.TxnLink.Claims, domain.TxnLink.Rivals, func(a, b domain.TxnLink) kernel.Problem {
	if domain.OccurrenceKey(a.RecurringID, a.OccurrenceDate) != domain.OccurrenceKey(b.RecurringID, b.OccurrenceDate) {
		return kernel.Problem{Field: "transaction", Code: RulePaysTwo}
	}
	return kernel.Problem{Field: "transaction", Code: RuleMatch}
})

// oneMatch makes sure that a match is the only one of its due date and of its transaction, and says which bill or
// which payment it is about.
func oneMatch(r kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
	found, err := rivals(r, touched)
	if err != nil {
		return nil, err
	}
	for i := range found {
		link, _, err := kernel.Get(r, kernel.TxnLinks, found[i].Records[0].ID)
		if err != nil {
			return nil, err
		}
		if found[i].Problem.Code == RuleMatch {
			item, _, err := kernel.Get(r, kernel.Recurring, link.RecurringID)
			if err != nil {
				return nil, err
			}
			found[i].Problem.Args = []any{item.Label, item.DayOf(dateutil.CalendarDayUTC(link.OccurrenceDate))}
			continue
		}
		payment, _, err := kernel.Get(r, kernel.Transactions, link.Primary())
		if err != nil {
			return nil, err
		}
		found[i].Problem.Args = []any{cmp.Or(payment.Payee, payment.Desc), dateutil.CalendarDayUTC(payment.Date)}
	}
	return found, nil
}
