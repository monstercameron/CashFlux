// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

type markedDue struct {
	item     domain.Recurring
	due      time.Time
	day      time.Time
	expected money.Money
	debtID   string
}

// matchMarkedSpread links a marked-as-paid due date of a spread bill to an unmatched manual
// spending transaction of the same category and amount within ±matchBefore days (F4). This
// runs after billmatch.Assign so open due dates and exact payee matches always win first.
func matchMarkedSpread(tx *kernel.Tx, items []domain.Recurring) error {
	spread := make(map[string]domain.Recurring)
	for _, item := range items {
		if item.EverSpread() && item.Amount.IsNegative() {
			spread[item.ID] = item
		}
	}
	if len(spread) == 0 {
		return nil
	}
	known, err := readDates(tx)
	if err != nil {
		return err
	}
	dues, from, to, err := unmatchedMarkedSpread(known, spread)
	if err != nil || len(dues) == 0 {
		return err
	}
	refused, err := refusedPairs(tx)
	if err != nil {
		return err
	}
	txns, err := candidatesInRange(tx, known.Taken, from, to)
	if err != nil || len(txns) == 0 {
		return err
	}
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	byID := make(map[string]domain.Account, len(accounts))
	for _, a := range accounts {
		byID[a.ID] = a
	}
	categories, err := kernel.List(tx, kernel.Categories)
	if err != nil {
		return err
	}
	nameOf := make(map[string]string, len(categories))
	for _, c := range categories {
		nameOf[c.ID] = c.Name
	}
	for i := range dues {
		if debt, ok := txnclassify.DebtPaidBy(dues[i].item, accounts); ok {
			dues[i].debtID = debt.ID
		}
	}
	var allTxns []domain.Transaction
	if needsArrivingLegs(txns, dues) {
		allTxns, err = kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
	}
	taken := make(map[string]bool)
	for _, md := range dues {
		best, ok := pickMarkedCandidate(md, txns, allTxns, byID, nameOf, taken, refused)
		if !ok {
			continue
		}
		taken[best.ID] = true
		if err := kernel.Put(tx, kernel.TxnLinks, matched(md.item.ID, md.due, best.ID, tx.Now())); err != nil {
			return err
		}
	}
	return nil
}

func needsArrivingLegs(txns []domain.Transaction, dues []markedDue) bool {
	for _, t := range txns {
		if !t.IsTransfer() {
			continue
		}
		for _, md := range dues {
			if t.Amount.Currency != md.expected.Currency {
				return true
			}
		}
	}
	return false
}

func unmatchedMarkedSpread(known dates, spread map[string]domain.Recurring) (out []markedDue, from, to time.Time, err error) {
	for key, at := range known.Marked {
		if bills.Skipped(at) {
			continue
		}
		billID, dueText, ok := strings.Cut(key, "|")
		if !ok {
			continue
		}
		itemID, repeats := bills.RecurringIDFromAccount(billID)
		if !repeats {
			continue
		}
		item, isSpread := spread[itemID]
		if !isSpread {
			continue
		}
		due, parseErr := time.Parse(dateutil.Layout, dueText)
		if parseErr != nil {
			continue
		}
		if _, linked := known.Matched[billmatch.Key(itemID, due)]; linked {
			continue
		}
		if booked, bErr := known.Booked(itemID, due); bErr != nil {
			return nil, time.Time{}, time.Time{}, bErr
		} else if booked {
			continue
		}
		expected, aErr := item.AmountOn(due).AbsChecked()
		if aErr != nil || expected.IsZero() {
			continue
		}
		target := item.DayOf(due)
		out = append(out, markedDue{item: item, due: due, day: target, expected: expected})
		early, late := target.AddDate(0, 0, -matchBefore), target.AddDate(0, 0, matchBefore)
		if from.IsZero() || early.Before(from) {
			from = early
		}
		if to.IsZero() || late.After(to) {
			to = late
		}
	}
	slices.SortFunc(out, func(a, b markedDue) int {
		return cmp.Or(a.due.Compare(b.due), cmp.Compare(a.item.ID, b.item.ID))
	})
	return out, from, to, nil
}

func candidatesInRange(tx *kernel.Tx, alreadyTaken map[string]bool, from, to time.Time) ([]domain.Transaction, error) {
	var out []domain.Transaction
	err := kernel.EachRef(tx, kernel.Transactions, func(t *domain.Transaction) error {
		if alreadyTaken[t.ID] || (!canPay(*t) && !canPayFromTransfer(*t)) || t.IsMoneyBack() || !t.CountsInReports() {
			return nil
		}
		day := dateutil.CalendarDayUTC(t.Date)
		if day.Before(from) || day.After(to) {
			return nil
		}
		out = append(out, *t)
		return nil
	})
	return out, err
}

func pickMarkedCandidate(md markedDue, txns, allTxns []domain.Transaction, byID map[string]domain.Account, nameOf map[string]string, taken map[string]bool, refused []string) (domain.Transaction, bool) {
	var best domain.Transaction
	bestDist := int64(matchBefore) + 1
	found := false
	var fallback domain.Transaction
	fallbackCount := 0
	for _, t := range txns {
		if taken[t.ID] || isRefusedFor(refused, md.item.ID, t.ID) {
			continue
		}
		day := dateutil.CalendarDayUTC(t.Date)
		dist := dayDist(day, md.day)
		if dist > matchBefore {
			continue
		}
		hist := md.item.ForHistoryOn(day)
		var paid money.Money
		var ok bool
		if t.IsTransfer() {
			paid, ok = markedTransferPaid(md, t, byID, allTxns)
		} else {
			paid, ok = markedExpensePaid(md, t, hist, byID, nameOf)
		}
		if !ok {
			continue
		}
		if billmatch.CloseAmount(md.expected.Amount, paid.Amount) {
			if !found || dist < bestDist || (dist == bestDist && (day.Before(dateutil.CalendarDayUTC(best.Date)) || (day.Equal(dateutil.CalendarDayUTC(best.Date)) && t.ID < best.ID))) {
				best, bestDist, found = t, dist, true
			}
			continue
		}
		// Keep a non-close fallback only when it is the sole plausible payment on the bill's account.
		if !found && (hist.AccountID == "" || t.AccountID == hist.AccountID) && plausibleAmount(md.expected.Amount, paid.Amount) {
			fallback = t
			fallbackCount++
		}
	}
	if found {
		return best, true
	}
	if fallbackCount == 1 {
		return fallback, true
	}
	return domain.Transaction{}, false
}

func markedTransferPaid(md markedDue, t domain.Transaction, byID map[string]domain.Account, allTxns []domain.Transaction) (money.Money, bool) {
	if md.debtID != "" && t.AccountID == md.debtID {
		return money.Money{}, false
	}
	if pays, _ := txnclassify.TransferPays(md.item, t, byID); !pays {
		return money.Money{}, false
	}
	src := t.Amount
	if src.Currency != md.expected.Currency {
		leg, ok := budgeting.ArrivingLeg(t, allTxns)
		if !ok || leg.Amount.Currency != md.expected.Currency {
			return money.Money{}, false
		}
		src = leg.Amount
	}
	paid, err := src.AbsChecked()
	return paid, err == nil && paid.IsPositive()
}

func markedExpensePaid(md markedDue, t domain.Transaction, hist domain.Recurring, byID map[string]domain.Account, nameOf map[string]string) (money.Money, bool) {
	if t.Amount.Currency != md.expected.Currency || hist.CategoryID == "" {
		return money.Money{}, false
	}
	paid, ok := markedPaidAmount(t, hist.CategoryID, md.expected.Currency)
	if !ok {
		return money.Money{}, false
	}
	catName := nameOf[t.CategoryID]
	if t.HasSplits() {
		catName = nameOf[hist.CategoryID]
	}
	if md.debtID != "" && (t.AccountID == md.debtID || lookback.PaidWithDebt(byID[t.AccountID], t, catName)) {
		return money.Money{}, false
	}
	return paid, true
}

func markedPaidAmount(t domain.Transaction, wantCat, cur string) (money.Money, bool) {
	if !t.HasSplits() {
		if t.CategoryID != wantCat {
			return money.Money{}, false
		}
		paid, err := t.Amount.AbsChecked()
		return paid, err == nil && paid.IsPositive()
	}
	var sum money.Money
	matchedAny := false
	for _, s := range t.Splits {
		if s.CategoryID != wantCat || s.Amount.Currency != cur {
			continue
		}
		if !matchedAny {
			sum, matchedAny = s.Amount, true
			continue
		}
		var err error
		if sum, err = sum.Add(s.Amount); err != nil {
			return money.Money{}, false
		}
	}
	if !matchedAny || !sum.IsNegative() {
		return money.Money{}, false
	}
	paid, err := sum.AbsChecked()
	return paid, err == nil && paid.IsPositive()
}

// plausibleAmount reports whether paidMinor lies within [0.5x, 2x] of expectedMinor without overflow.
func plausibleAmount(expectedMinor, paidMinor int64) bool {
	if expectedMinor <= 0 || paidMinor <= 0 {
		return false
	}
	half := expectedMinor/2 + expectedMinor%2
	return paidMinor >= half && paidMinor-expectedMinor <= expectedMinor
}

func dayDist(a, b time.Time) int64 {
	d := int64(a.Sub(b) / (24 * time.Hour))
	if d < 0 {
		return -d
	}
	return d
}

func isRefusedFor(refused []string, itemID, txnID string) bool {
	return slices.ContainsFunc(refused, func(pair string) bool {
		id, ok := billmatch.RefusedTxn(pair, itemID)
		return ok && id == txnID
	})
}
