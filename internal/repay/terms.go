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
	"github.com/monstercameron/CashFlux/internal/reconcile"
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

// PastInterest says what the entries of a loan mean for another rate.
type PastInterest struct {
	// HasBookedInterest is true for a loan that has booked interest. Whoever changes its rate says whether the old one
	// was wrong or the rate changed on a day.
	HasBookedInterest bool
	// PaidAtZero is true for a loan that got payments while its rate was zero. They get interest from the day on since
	// when another rate counts. Nobody has to say that day.
	PaidAtZero bool
}

// PastInterestOf returns what the entries of an account mean for another rate. all are those of the household.
func PastInterestOf(account domain.Account, all []domain.Transaction) PastInterest {
	return PastInterest{
		HasBookedInterest: account.IsInstallment() && HasBookedInterest(account.ID, all),
		PaidAtZero:        PaidAtZero(account, all),
	}
}

// AsksAboutRate reports whether another rate can change what is owed already, so that a form asks since when it counts.
func (p PastInterest) AsksAboutRate() bool { return p.HasBookedInterest || p.PaidAtZero }

// HasBookedInterest reports whether accountID already has any booked interest entries.
func HasBookedInterest(accountID string, all []domain.Transaction) bool {
	prefix := InterestPrefix + accountID + "-"
	return slices.ContainsFunc(all, func(row domain.Transaction) bool {
		return row.AccountID == accountID && strings.HasPrefix(row.ID, prefix)
	})
}

// PaidAtZero reports whether a loan got payments while its rate was zero. They have no interest, and another rate
// charges them when somebody says that it counts since a day before them.
func PaidAtZero(account domain.Account, all []domain.Transaction) bool {
	b := Book{Account: account, convention: reconcile.ConventionFor(account)}
	return account.IsInstallment() && slices.ContainsFunc(all, func(row domain.Transaction) bool {
		apr, known := account.RateAPROn(row.Date)
		return b.IsPayment(&row) && known && apr <= 0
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
	if kind != RateUnchosen && kind != RateWasWrong && kind != RateChanged {
		return false, true, false
	}
	if !rateChanged {
		return false, false, false
	}
	if hasBooked && kind != RateWasWrong && kind != RateChanged {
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

// TermsScope reports whether an account edit affects booked interest,
// and from which month recalculation should start (all booked months when all is true, or from
// earliestMonth forward for a dated rate change). Another monthly payment, or another part of it for taxes and
// insurance, counts from the next payment on and changes nothing that is booked.
func TermsScope(before *domain.Account, after domain.Account) (all bool, earliestMonth string, ok bool) {
	if before == nil {
		return false, "", false
	}
	if !before.IsInstallment() ||
		before.OpeningBalance != after.OpeningBalance ||
		before.LiabilitySign != after.LiabilitySign ||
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

// PreviewTermsChange works out what changing before to after does to the interest of a loan, as saving it does
// (Book.Follow). It returns for how many months the interest changes, is booked or is taken back, and how much what is
// owed changes (positive = more owed, negative = less owed).
func PreviewTermsChange(before, after domain.Account, all []domain.Transaction, now time.Time) (int, int64, error) {
	return PreviewTermsChangeIn(before, after, all, now, nil)
}

// PreviewTermsChangeIn is PreviewTermsChange with the household whose bills pay the loan (Book.AskedBy).
func PreviewTermsChangeIn(before, after domain.Account, all []domain.Transaction, now time.Time, home *Household) (int, int64, error) {
	_, months, owedDelta, err := FollowRows(before, after, all, all, now, home)
	return months, owedDelta, err
}

// FollowRows simulates loans.bookShares after an account and/or its rows change from (before, beforeRows)
// to (after, afterRows), returning the resulting rows of the loan, how many months of booked interest
// changed, and how much what is owed changed (positive = more owed, negative = less owed).
func FollowRows(before, after domain.Account, beforeRows, afterRows []domain.Transaction, now time.Time, home *Household) ([]domain.Transaction, int, int64, error) {
	recalcAll, recalcFrom, ok := TermsScope(&before, after)
	if !ok {
		return afterRows, 0, 0, nil
	}
	b := NewBook(after, afterRows, now).AskedBy(home)
	wasBook := NewBook(before, beforeRows, now).AskedBy(home)
	was, scope := map[string]int64{}, Scope{All: recalcAll, From: recalcFrom, Was: wasBook}
	for _, row := range b.Rows {
		was[row.ID] = b.Stated(row)
	}
	if err := b.FollowAll(nil, scope, nil); err != nil {
		return nil, 0, 0, err
	}
	is := map[string]int64{}
	for _, row := range b.Rows {
		is[row.ID] = b.Stated(row)
	}
	ids := maps.Clone(was)
	maps.Copy(ids, is)
	changedMonths, owedDelta := map[string]bool{}, int64(0)
	for id := range ids {
		if was[id] == is[id] {
			continue
		}
		if month, ok := ShareMonthOf(InterestPrefix, after.ID, id); ok {
			changedMonths[month] = true
		}
		diff, err := money.Sub(was[id], is[id])
		if err != nil {
			return nil, 0, 0, err
		}
		if owedDelta, err = money.Add(owedDelta, diff); err != nil {
			return nil, 0, 0, err
		}
	}
	return b.Rows, len(changedMonths), owedDelta, nil
}
