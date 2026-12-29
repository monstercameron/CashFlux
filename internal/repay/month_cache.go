// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

type chargesKey struct {
	accountID string
	dueDay    int
	amount    int64
	currency  string
}

type cachedCharge struct {
	account *domain.Account
	charge  Charge
}

type cachedAsked struct {
	account *domain.Account
	asked   asked
}

type cachedStandIn struct {
	account *domain.Account
	place   int
}

type duePlanKey struct {
	accountID    string
	throughToday bool
}

type cachedPaying struct {
	account *domain.Account
	items   []domain.Recurring
}

type cachedMonth struct {
	account *domain.Account
	month   month
}

func sameFloatPtr(a, b *float64) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func sameMoneyPtr(a, b *money.Money) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func samePastPayment(a, b domain.PastPayment) bool {
	return a.Until.Equal(b.Until) && a.Amount == b.Amount && sameMoneyPtr(a.Includes, b.Includes)
}

func sameRateChange(a, b domain.RateChange) bool {
	return a.From.Equal(b.From) && a.APR == b.APR
}

func sameReconciliation(a, b domain.Reconciliation) bool {
	return a.At.Equal(b.At) && a.StatementDate.Equal(b.StatementDate) &&
		a.StatementBalance == b.StatementBalance &&
		a.DifferenceMinor == b.DifferenceMinor && a.Forced == b.Forced
}

// sameDebtTerms is the single definition of every domain.Account field that any cached calculation
// or incremental plan in repay depends on. Every cache in Household, monthCache, and duePlan checks
// it before reusing an entry, and TestSameDebtTermsCoversEveryAccountField pins it against
// domain.Account so new debt fields cannot be missed.
func sameDebtTerms(a, b *domain.Account) bool {
	return a.ID == b.ID &&
		a.Archived == b.Archived &&
		a.Class == b.Class &&
		a.Type == b.Type &&
		a.Currency == b.Currency &&
		a.LiabilitySign == b.LiabilitySign &&
		a.OpeningBalance == b.OpeningBalance &&
		a.DueDayOfMonth == b.DueDayOfMonth &&
		a.StatementDay == b.StatementDay &&
		a.TermMonths == b.TermMonths &&
		a.MinPayment == b.MinPayment &&
		a.OriginationDate.Equal(b.OriginationDate) &&
		a.BalanceAsOf.Equal(b.BalanceAsOf) &&
		sameFloatPtr(a.InterestRateAPR, b.InterestRateAPR) &&
		sameMoneyPtr(a.PaymentIncludes, b.PaymentIncludes) &&
		slices.EqualFunc(a.PastPayments, b.PastPayments, samePastPayment) &&
		slices.EqualFunc(a.RateHistory, b.RateHistory, sameRateChange) &&
		slices.EqualFunc(a.PastConfirmed, b.PastConfirmed, time.Time.Equal) &&
		slices.EqualFunc(a.Reconciliations, b.Reconciliations, sameReconciliation)
}

type monthCacheKey struct {
	accountID string
	due       time.Time
	lent      bool
}

// monthCache memoizes bill-derived payingBills and monthOf results for a Household's bill state.
// Every cached entry carries the account it was computed from and validates sameDebtTerms on hit.
// It is safe to share across Household.on copies that only advance Today/Rows/Stated without
// changing Items, Lent, debt terms, Dealt, DealtOn, or TakenBack.
type monthCache struct {
	mu       sync.Mutex
	accounts map[string]*domain.Account
	paying   map[string]*cachedPaying
	months   map[monthCacheKey]*cachedMonth
}

func newMonthCache() *monthCache {
	return &monthCache{
		accounts: make(map[string]*domain.Account),
		paying:   make(map[string]*cachedPaying),
		months:   make(map[monthCacheKey]*cachedMonth),
	}
}

// internAccount returns a shared immutable *domain.Account with the same debt terms as account.
func (mc *monthCache) internAccount(account domain.Account) *domain.Account {
	mc.mu.Lock()
	defer mc.mu.Unlock()
	return mc.intern(account)
}

// intern returns a shared immutable *domain.Account with the same debt terms as account.
// Caller must hold mc.mu.
func (mc *monthCache) intern(account domain.Account) *domain.Account {
	if existing := mc.accounts[account.ID]; existing != nil && sameDebtTerms(existing, &account) {
		return existing
	}
	cp := account
	mc.accounts[account.ID] = &cp
	return &cp
}

// copyBefore returns a fresh monthCache retaining only cached monthOf entries strictly before
// cutoffMonth's start (and payingBills when keepPaying is true). Used by Household.after and
// Household.goneOn so historical months are never recomputed during OnTheirDays simulations.
func (mc *monthCache) copyBefore(cutoff time.Time, keepPaying bool) *monthCache {
	out := newMonthCache()
	if mc == nil {
		return out
	}
	limit := dateutil.MonthStart(dateutil.CalendarDayUTC(cutoff))
	mc.mu.Lock()
	for k, v := range mc.accounts {
		out.accounts[k] = v
	}
	if keepPaying {
		for k, v := range mc.paying {
			out.paying[k] = v
		}
	}
	for k, v := range mc.months {
		if k.due.Before(limit) {
			out.months[k] = v
		}
	}
	mc.mu.Unlock()
	return out
}

func (mc *monthCache) payingOf(h Household, account domain.Account) []domain.Recurring {
	mc.mu.Lock()
	got := mc.paying[account.ID]
	mc.mu.Unlock()
	if got != nil && sameDebtTerms(got.account, &account) {
		return got.items
	}
	built := h.payingBills(account)
	mc.mu.Lock()
	if existing := mc.paying[account.ID]; existing != nil && sameDebtTerms(existing.account, &account) {
		built = existing.items
	} else {
		mc.paying[account.ID] = &cachedPaying{account: mc.intern(account), items: built}
	}
	mc.mu.Unlock()
	return built
}

func (mc *monthCache) monthOf(h Household, account domain.Account, due time.Time, paying []domain.Recurring) (month, error) {
	key := monthCacheKey{
		accountID: account.ID,
		due:       due,
		lent:      h.Lent[account.ID],
	}
	mc.mu.Lock()
	cached := mc.months[key]
	mc.mu.Unlock()
	if cached != nil && sameDebtTerms(cached.account, &account) {
		return cached.month, nil
	}
	built, err := h.monthOf(account, due, paying)
	if err != nil {
		return month{}, err
	}
	mc.mu.Lock()
	if existing := mc.months[key]; existing != nil && sameDebtTerms(existing.account, &account) {
		built = existing.month
	} else {
		mc.months[key] = &cachedMonth{account: mc.intern(account), month: built}
	}
	mc.mu.Unlock()
	return built, nil
}
