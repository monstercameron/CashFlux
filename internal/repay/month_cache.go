// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

type chargesKey struct {
	accountID string
	dueDay    int
	amount    int64
	currency  string
}

type monthCacheKey struct {
	accountID string
	due       time.Time
	dueDay    int
	least     int64
	currency  string
	lent      bool
}

// monthCache memoizes bill-derived payingBills and monthOf results for a Household's bill state.
// It is safe to share across Household.on copies that only advance Today/Rows/Stated without
// changing Items, Dealt, DealtOn, or TakenBack.
type monthCache struct {
	mu     sync.Mutex
	paying map[standInKey][]domain.Recurring
	months map[monthCacheKey]month
}

func newMonthCache() *monthCache {
	return &monthCache{
		paying: make(map[standInKey][]domain.Recurring),
		months: make(map[monthCacheKey]month),
	}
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
	key := standInKey{accountID: account.ID, dueDay: account.DueDayOfMonth, least: account.MinPayment}
	mc.mu.Lock()
	got, ok := mc.paying[key]
	mc.mu.Unlock()
	if ok {
		return got
	}
	built := h.payingBills(account)
	mc.mu.Lock()
	if existing, exists := mc.paying[key]; exists {
		built = existing
	} else {
		mc.paying[key] = built
	}
	mc.mu.Unlock()
	return built
}

func (mc *monthCache) monthOf(h Household, account domain.Account, due time.Time, paying []domain.Recurring) (month, error) {
	key := monthCacheKey{
		accountID: account.ID,
		due:       due,
		dueDay:    account.DueDayOfMonth,
		least:     leastOn(account, due),
		currency:  account.Currency,
		lent:      h.Lent[account.ID],
	}
	mc.mu.Lock()
	cached, ok := mc.months[key]
	mc.mu.Unlock()
	if ok {
		cached.asks = slices.Clone(cached.asks)
		return cached, nil
	}
	built, err := h.monthOf(account, due, paying)
	if err != nil {
		return month{}, err
	}
	stored := built
	stored.asks = slices.Clone(built.asks)
	mc.mu.Lock()
	if existing, exists := mc.months[key]; exists {
		built = existing
		built.asks = slices.Clone(existing.asks)
	} else {
		mc.months[key] = stored
	}
	mc.mu.Unlock()
	return built, nil
}
