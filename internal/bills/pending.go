// SPDX-License-Identifier: MIT

package bills

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PendingMonthSummary is the rest of this month's scheduled bills, their total in
// the household base currency, and any currencies left out for lack of a rate (#555).
type PendingMonthSummary struct {
	Bills   []Bill
	Total   money.Money
	Missing []string
}

// PendingMonth returns the bills still due from today through the end of the
// current calendar month, reduced by partial payments already made this month,
// and summed in rates.Base without silently dropping other currencies (#555).
func PendingMonth(accounts []domain.Account, recurring []domain.Recurring, txns []domain.Transaction, resolvePayee func(string) string, now time.Time, rates currency.Rates) PendingMonthSummary {
	base := rates.Base
	if base == "" {
		base = "USD"
	}
	rates.Base = base
	out := PendingMonthSummary{Total: money.Zero(base)}
	all := UpcomingAll(accounts, recurring, now, rates)
	if len(all) == 0 {
		return out
	}
	today := dateutil.CalendarDayUTC(now)
	monthStart := dateutil.MonthStart(today)
	monthEnd := dateutil.AddMonths(monthStart, 1)

	paid := map[string]map[string]int64{}
	addPaid := func(acctID, cur string, amt int64) {
		if acctID == "" || amt <= 0 {
			return
		}
		if cur == "" {
			cur = base
		}
		if paid[acctID] == nil {
			paid[acctID] = map[string]int64{}
		}
		if sum, err := money.Add(paid[acctID][cur], amt); err == nil {
			paid[acctID][cur] = sum
		}
	}

	var posted []billmatch.Txn
	for _, t := range txns {
		d := dateutil.CalendarDayUTC(t.Date)
		if d.Before(monthStart) || d.After(today) {
			continue
		}
		if t.BillAccountID != "" {
			addPaid(t.BillAccountID, t.Amount.Currency, absMoney(t.Amount).Amount)
		}
		if t.IsTransfer() {
			if t.Amount.Amount > 0 {
				addPaid(t.AccountID, t.Amount.Currency, t.Amount.Amount)
			}
			continue
		}
		name := strings.TrimSpace(t.Payee)
		if name == "" {
			name = strings.TrimSpace(t.Desc)
		}
		if resolvePayee != nil {
			name = strings.TrimSpace(resolvePayee(name))
		}
		posted = append(posted, billmatch.Txn{
			ID:          t.ID,
			Date:        t.Date,
			Payee:       name,
			CategoryID:  t.CategoryID,
			AmountMinor: t.Amount.Amount,
			Currency:    t.Amount.Currency,
		})
	}

	for _, b := range all {
		if b.DueDate.Before(today) || !b.DueDate.Before(monthEnd) {
			continue
		}
		cur := b.Amount.Currency
		if cur == "" {
			cur = base
		}
		if b.AccountID != "" && paid[b.AccountID][cur] > 0 {
			got := paid[b.AccountID][cur]
			if got >= b.Amount.Amount {
				paid[b.AccountID][cur] = got - b.Amount.Amount
				continue
			}
			b.Amount.Amount -= got
			paid[b.AccountID][cur] = 0
		} else {
			occ := billmatch.Occurrence{
				DueDate:     b.DueDate,
				Payee:       b.Name,
				AmountMinor: -b.Amount.Amount,
				Currency:    b.Amount.Currency,
			}
			if len(billmatch.Candidates(occ, posted, nil)) > 0 {
				continue
			}
		}
		out.Bills = append(out.Bills, b)
	}

	for _, b := range out.Bills {
		conv, err := rates.Convert(b.Amount, base)
		if err != nil {
			out.Missing = append(out.Missing, b.Amount.Currency)
			continue
		}
		if sum, err := out.Total.Add(conv); err == nil {
			out.Total = sum
		}
	}
	slices.Sort(out.Missing)
	out.Missing = slices.Compact(out.Missing)
	return out
}

// PendingInWindow returns the bills due in [now, end) that do NOT already have
// a matching posted transaction — the local-first "pending" set: charges the
// schedule says are coming that the ledger hasn't posted yet. A bill is
// suppressed when the billmatch engine finds any candidate transaction for it
// (same tolerance/date-window/identity rules that settle recurring items), so
// a payment made early never shows twice — once posted, once "upcoming" (the
// commercial pending-vs-posted matching seam, without inventing a bank feed).
//
// all is typically UpcomingAll(...) output; txns are the ledger's transactions
// projected into billmatch.Txn (resolved payee, signed minor amount).
// settledAccounts holds the account IDs that already received an EXPLICIT bill
// payment in the window (a transaction's BillAccountID, or a transfer into the
// liability) — an exact link beats the fuzzy matcher, so "Priya's Car Loan"
// never shows as upcoming beside its posted "Car payment (Priya)" whose name
// the fuzzy identity check can't bridge.
func PendingInWindow(all []Bill, txns []billmatch.Txn, settledAccounts map[string]bool, now, end time.Time) []Bill {
	var out []Bill
	today := dateutil.CalendarDayUTC(now)
	for _, b := range all {
		if b.DueDate.Before(today) || !b.DueDate.Before(end) {
			continue
		}
		if b.AccountID != "" && settledAccounts[b.AccountID] {
			continue // an explicitly linked payment already covers this bill
		}
		occ := billmatch.Occurrence{
			DueDate:     b.DueDate,
			Payee:       b.Name,
			AmountMinor: -b.Amount.Amount, // bills carry positive magnitudes; expenses post negative
			Currency:    b.Amount.Currency,
		}
		if len(billmatch.Candidates(occ, txns, nil)) > 0 {
			continue // already posted (or a near-certain match exists)
		}
		out = append(out, b)
	}
	return out
}
