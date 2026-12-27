// SPDX-License-Identifier: MIT

package repay

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// RateKind says why a debt's interest rate is being changed when interest has already been booked.
// No default is chosen silently: when booked interest exists and the rate changes, the caller must
// say which applies.
type RateKind string

// The reasons a debt's rate can change.
const (
	// RateUnchosen means nobody has said whether the old rate was wrong or the rate changed.
	RateUnchosen RateKind = ""
	// RateWasWrong means the recorded rate was a mistake, so every booked month that a person did
	// not correct or clear is recalculated at the new rate.
	RateWasWrong RateKind = "wrong"
	// RateChanged means the lender changed the rate starting on a day, leaving booked interest
	// before that day as it is.
	RateChanged RateKind = "changed"
)

// HasBookedInterest reports whether accountID already has any booked interest entries.
func HasBookedInterest(accountID string, all []domain.Transaction) bool {
	prefix := InterestPrefix + accountID + "-"
	return slices.ContainsFunc(all, func(row domain.Transaction) bool {
		return row.AccountID == accountID && strings.HasPrefix(row.ID, prefix)
	})
}

// RateDiffers reports whether rate differs from the account's effective rate on today.
func RateDiffers(account domain.Account, rate *float64, today time.Time) bool { // float: account rate storage
	oldAPR, hasOld := account.RateAPROn(today)
	return (rate == nil) != !hasOld || (rate != nil && hasOld && *rate != oldAPR)
}

// ApplyRate applies a rate edit from prior onto account using the dated rate-history rules.
//
// When the rate did not change, prior's InterestRateAPR and RateHistory stay intact (including any
// future dated change). When booked interest exists and the rate changes, kind must be RateWasWrong
// (replacing history via WithCorrectedRate) or RateChanged (recording a dated change from from, or
// today when from is zero, via WithRateChange; a blank rate is refused with needRate). When no
// booked interest exists, nothing is asked and WithCorrectedRate is used so an old history cannot
// hide a new rate.
func ApplyRate(prior domain.Account, account *domain.Account, rate *float64, kind RateKind, from, today time.Time, hasBooked bool) (changed, needChoice, needRate bool) { // float: account rate storage
	account.InterestRateAPR = prior.InterestRateAPR
	account.RateHistory = slices.Clone(prior.RateHistory)
	if account.Class != domain.ClassLiability {
		had := prior.InterestRateAPR != nil || len(prior.RateHistory) > 0
		*account = account.WithCorrectedRate(nil)
		return had, false, false
	}
	rateChanged := RateDiffers(prior, rate, today)
	if !rateChanged && len(prior.RateHistory) > 0 {
		switch {
		case kind == RateChanged && rate != nil && !from.IsZero():
			_, _, rateChanged = domain.FirstRateDiffDay(prior, prior.WithRateChange(*rate, dateutil.CalendarDayUTC(from)))
		case kind == RateWasWrong:
			_, _, rateChanged = domain.FirstRateDiffDay(prior, prior.WithCorrectedRate(rate))
		}
	}
	if !rateChanged {
		return false, false, false
	}
	if hasBooked && kind == RateUnchosen {
		return false, true, false
	}
	if kind == RateChanged {
		if rate == nil {
			return false, false, true
		}
		at := dateutil.CalendarDayUTC(from)
		if at.IsZero() {
			at = today
		}
		*account = account.WithRateChange(*rate, at)
		return true, false, false
	}
	*account = account.WithCorrectedRate(rate)
	return true, false, false
}

// TermsScope reports whether an account edit affects booked interest or taxes-and-insurance shares,
// and from which month recalculation should start (all booked months when all is true, or from
// earliestMonth forward for a dated rate change).
func TermsScope(before *domain.Account, after domain.Account) (all bool, earliestMonth string, ok bool) {
	if before == nil {
		return false, "", false
	}
	if !before.IsInstallment() ||
		before.OpeningBalance != after.OpeningBalance ||
		before.LiabilitySign != after.LiabilitySign ||
		!sameMoneyPtr(before.PaymentIncludes, after.PaymentIncludes) ||
		before.MinPayment != after.MinPayment ||
		!before.BalanceAsOf.Equal(after.BalanceAsOf) ||
		!slices.Equal(before.Reconciliations, after.Reconciliations) {
		return true, "", true
	}
	diffDay, fromStart, changed := domain.FirstRateDiffDay(*before, after)
	if !changed {
		return false, "", false
	}
	if fromStart {
		return true, "", true
	}
	return false, MonthOf(diffDay), true
}

func sameMoneyPtr(x, y *money.Money) bool {
	return x == y || x != nil && y != nil && *x == *y
}

// PreviewTermsChange simulates the recalculation that changing before to after would perform on a
// loan's booked interest and escrow entries, returning how many booked months change (or are
// removed) and how much what is owed changes (positive = more owed, negative = less owed).
func PreviewTermsChange(before, after domain.Account, all []domain.Transaction, now time.Time) (int, int64, error) {
	recalcAll, recalcFrom, ok := TermsScope(&before, after)
	if !ok {
		return 0, 0, nil
	}
	b := NewBook(after, all, now)
	orig := map[string]int64{}
	for _, row := range b.Rows {
		if strings.HasPrefix(row.ID, InterestPrefix+after.ID+"-") ||
			strings.HasPrefix(row.ID, IncludedPrefix+after.ID+"-") {
			orig[row.ID] = b.Stated(row)
		}
	}
	for _, part := range []struct {
		prefix string
		of     func(*Book, domain.Transaction) (int64, error)
	}{
		{IncludedPrefix, func(bk *Book, p domain.Transaction) (int64, error) { return bk.Included(p), nil }},
		{InterestPrefix, func(bk *Book, p domain.Transaction) (int64, error) { return bk.Interest(p) }},
	} {
		prefix := part.prefix + after.ID + "-"
		for _, month := range b.previewMonths(prefix, recalcFrom, recalcAll) {
			if i := b.Find(prefix + month); i >= 0 {
				if err := b.previewRecalc(part.prefix, part.of, month, i); err != nil {
					return 0, 0, err
				}
			}
		}
	}
	changedMonths := map[string]bool{}
	owedDelta := int64(0)
	for id, oldStated := range orig {
		var newStated int64
		if i := b.Find(id); i >= 0 {
			newStated = b.Stated(b.Rows[i])
		}
		if newStated == oldStated {
			continue
		}
		month, ok := strings.CutPrefix(id, InterestPrefix+after.ID+"-")
		if !ok {
			month, _ = strings.CutPrefix(id, IncludedPrefix+after.ID+"-")
		}
		changedMonths[month] = true
		diff, err := money.Sub(oldStated, newStated)
		if err != nil {
			return 0, 0, err
		}
		if owedDelta, err = money.Add(owedDelta, diff); err != nil {
			return 0, 0, err
		}
	}
	return len(changedMonths), owedDelta, nil
}

func (b *Book) previewMonths(prefix, earliest string, recalcAll bool) []string {
	set := map[string]bool{}
	if recalcAll || earliest != "" {
		for _, row := range b.Rows {
			if month, ok := strings.CutPrefix(row.ID, prefix); ok && (recalcAll || month >= earliest) {
				set[month] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

func (b *Book) previewRecalc(prefix string, of func(*Book, domain.Transaction) (int64, error), month string, i int) error {
	entry := b.Rows[i]
	if entry.Cleared || entry.IsTransfer() || entry.ShareSource == domain.ShareByPerson {
		return nil
	}
	if dateutil.CalendarDayUTC(entry.Date).Before(b.Confirmed) {
		return nil
	}
	payment, ok := b.representativePayment(prefix, month)
	if !ok || dateutil.CalendarDayUTC(payment.Date).Before(b.Confirmed) {
		return nil
	}
	copied := *b
	copied.Rows = slices.Delete(slices.Clone(b.Rows), i, i+1)
	amount, err := of(&copied, payment)
	if err != nil {
		return err
	}
	if amount <= 0 || copied.Charged(payment.Date, -amount) {
		b.Rows = slices.Delete(b.Rows, i, i+1)
		return nil
	}
	stored := b.Stored(-amount)
	if entry.Amount == stored && entry.Date.Equal(payment.Date) {
		return nil
	}
	updated := entry
	updated.Date = payment.Date
	updated.Amount = stored
	b.Rows[i] = updated
	return nil
}

func (b *Book) representativePayment(prefix, month string) (domain.Transaction, bool) {
	var first, qualified domain.Transaction
	hasFirst, hasQualified := false, false
	cmpPay := func(x, y domain.Transaction) int {
		if c := x.Date.Compare(y.Date); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	}
	for _, row := range b.Rows {
		if MonthOf(row.Date) != month || !b.IsPayment(&row) {
			continue
		}
		if !hasFirst || cmpPay(row, first) < 0 {
			first, hasFirst = row, true
		}
		if prefix == IncludedPrefix && b.Included(row) > 0 && (!hasQualified || cmpPay(row, qualified) < 0) {
			qualified, hasQualified = row, true
		}
	}
	if hasQualified {
		return qualified, true
	}
	return first, hasFirst
}
