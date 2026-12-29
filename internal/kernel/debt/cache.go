// SPDX-License-Identifier: MIT

package debt

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
)

var snapshotCacheDeps = []string{
	kernel.SettingsTable,
	kernel.Values.Table(),
	kernel.Accounts.Table(),
	kernel.BalanceSnapshots.Table(),
	kernel.Transactions.Table(),
	kernel.Categories.Table(),
	kernel.TxnLinks.Table(),
	kernel.Recurring.Table(),
	kernel.Cancellations.Table(),
	kernel.History.Table(),
}

type statedValue struct {
	amount int64
	ok     bool
}

type debtSnapshot struct {
	today       time.Time
	rates       currency.Rates
	inUse       []domain.Account
	stated      map[string]statedValue
	hasRows     map[string]bool
	hasBill     map[string]bool
	all         []kernelread.PlannedDebt
	planned     []kernelread.PlannedDebt
	saved       kernelread.DebtPlan
	stamp       kernel.Stamp
	unbooked    map[string]int64
	unbookedErr map[string]error
	past        []kernelread.DayOwed
	pastErr     error
	late        []kernelread.Late
}

type pageBaseCache struct {
	saved    shown
	alone    ending
	answer   Answer
	concerns []Concern
	plan     *Plan
	trend    Trend
}

func cachedSnapshot(r kernel.Reader, now time.Time) (debtSnapshot, error) {
	return kernel.Cached(r, "debt.snapshot", dateutil.DayZoneKey(now), snapshotCacheDeps, cloneSnapshot, func() (debtSnapshot, error) {
		return buildSnapshot(r, now)
	})
}

func snapshotFlags(r kernel.Reader, debts *kernelread.Debts) (stated map[string]statedValue, hasRows, hasBill map[string]bool, err error) {
	stated = make(map[string]statedValue, len(debts.InUse))
	hasBill = map[string]bool{}
	for _, a := range debts.InUse {
		amt, ok := debts.Stated(a)
		stated[a.ID] = statedValue{amount: amt, ok: ok}
		if repay.StartsLater(a, debts.Today) && len(debts.Rows(a.ID)) > 0 {
			if hasRows == nil {
				hasRows = map[string]bool{}
			}
			hasRows[a.ID] = true
		}
		if debts.HasBill(a) {
			hasBill[a.ID] = true
		}
	}
	items, err := kernelread.Recurring(r)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, item := range items {
		if item.PaysAccountID != "" {
			hasBill[item.PaysAccountID] = true
		}
	}
	return stated, hasRows, hasBill, nil
}

func snapshotUnbooked(r kernel.Reader, debts *kernelread.Debts, all []kernelread.PlannedDebt) (map[string]int64, map[string]error, error) {
	unbooked := make(map[string]int64, len(all))
	var unbookedErr map[string]error
	for _, d := range all {
		missing, uErr := debts.Unbooked(d.Account)
		if uErr != nil {
			if unbookedErr == nil {
				unbookedErr = map[string]error{}
			}
			unbookedErr[d.Account.ID] = uErr
		} else if missing != 0 {
			unbooked[d.Account.ID] = missing
		}
		if err := kernel.Turn(r); err != nil {
			return nil, nil, err
		}
	}
	return unbooked, unbookedErr, nil
}

func buildSnapshot(r kernel.Reader, now time.Time) (debtSnapshot, error) {
	debts, err := kernelread.ReadDebts(r, now)
	if err != nil {
		return debtSnapshot{}, err
	}
	all, err := debts.PlannedDebts()
	if err != nil {
		return debtSnapshot{}, err
	}
	if err := kernel.Turn(r); err != nil {
		return debtSnapshot{}, err
	}
	var planned []kernelread.PlannedDebt
	for _, d := range all {
		if d.Outside == kernelread.InPlan {
			planned = append(planned, d)
		}
	}
	slices.SortFunc(planned, func(x, y kernelread.PlannedDebt) int { return strings.Compare(x.Account.ID, y.Account.ID) })
	saved, err := kernelread.ReadDebtPlan(r)
	if err != nil {
		return debtSnapshot{}, err
	}
	stamp, err := stampOf(r)
	if err != nil {
		return debtSnapshot{}, err
	}
	stated, hasRows, hasBill, err := snapshotFlags(r, debts)
	if err != nil {
		return debtSnapshot{}, err
	}
	unbooked, unbookedErr, err := snapshotUnbooked(r, debts, all)
	if err != nil {
		return debtSnapshot{}, err
	}
	var past []kernelread.DayOwed
	var pastErr error
	if len(planned) > 0 {
		accounts := make([]domain.Account, len(planned))
		for i, d := range planned {
			accounts[i] = d.Account
		}
		past, pastErr = debts.Past(accounts, pastMonths)
		if err := kernel.Turn(r); err != nil {
			return debtSnapshot{}, err
		}
	}
	late, err := debts.Late()
	if err != nil {
		return debtSnapshot{}, err
	}
	if err := kernel.Turn(r); err != nil {
		return debtSnapshot{}, err
	}
	return debtSnapshot{
		today:       debts.Today,
		rates:       debts.Rates,
		inUse:       debts.InUse,
		stated:      stated,
		hasRows:     hasRows,
		hasBill:     hasBill,
		all:         all,
		planned:     planned,
		saved:       saved,
		stamp:       stamp,
		unbooked:    unbooked,
		unbookedErr: unbookedErr,
		past:        past,
		pastErr:     pastErr,
		late:        late,
	}, nil
}

func cachedPageBase(r kernel.Reader, now time.Time) (debtSnapshot, pageBaseCache, error) {
	key := dateutil.DayZoneKey(now)
	snap, err := cachedSnapshot(r, now)
	if err != nil {
		return debtSnapshot{}, pageBaseCache{}, err
	}
	base, err := kernel.Cached(r, "debt.pageBase", key, snapshotCacheDeps, clonePageBase, func() (pageBaseCache, error) {
		s, err := cachedSnapshot(r, now)
		if err != nil {
			return pageBaseCache{}, err
		}
		b := booksFromSnapshot(s, false)
		b.turn = func() error { return kernel.Turn(r) }
		saved, err := b.show(b.saved.Extra, b.saved.Strategy)
		if err != nil {
			return pageBaseCache{}, err
		}
		if err := b.yield(); err != nil {
			return pageBaseCache{}, err
		}
		if len(b.planned) > 0 {
			if b.alone, err = b.byThemselves(); err != nil {
				return pageBaseCache{}, err
			}
		}
		answer, err := b.answer(saved)
		if err != nil {
			return pageBaseCache{}, err
		}
		concerns, err := b.concerns(b.all)
		if err != nil {
			return pageBaseCache{}, err
		}
		var plan *Plan
		var trend Trend
		if len(b.planned) > 0 {
			if plan, err = b.plan(saved); err != nil {
				return pageBaseCache{}, err
			}
			if trend, err = b.trend(saved); err != nil {
				return pageBaseCache{}, err
			}
		}
		return pageBaseCache{
			saved:    saved,
			alone:    b.alone,
			answer:   answer,
			concerns: concerns[:min(len(concerns), mostConcerns)],
			plan:     plan,
			trend:    trend,
		}, nil
	})
	return snap, base, err
}

func cloneSnapshot(in debtSnapshot) debtSnapshot {
	out := in
	out.rates = cloneRates(in.rates)
	out.inUse = slices.Clone(in.inUse)
	out.stated = maps.Clone(in.stated)
	out.hasRows = maps.Clone(in.hasRows)
	out.hasBill = maps.Clone(in.hasBill)
	out.all = slices.Clone(in.all)
	out.planned = slices.Clone(in.planned)
	out.unbooked = maps.Clone(in.unbooked)
	out.unbookedErr = maps.Clone(in.unbookedErr)
	out.past = slices.Clone(in.past)
	out.late = slices.Clone(in.late)
	return out
}

func cloneRates(in currency.Rates) currency.Rates {
	out := in
	out.Rates = maps.Clone(in.Rates)
	return out
}

func cloneEnding(in ending) ending {
	out := in
	out.plan.Order = slices.Clone(in.plan.Order)
	out.plan.ClearedMonths = slices.Clone(in.plan.ClearedMonths)
	out.plan.Schedule = slices.Clone(in.plan.Schedule)
	if in.plan.Debts != nil {
		out.plan.Debts = make([]payoff.DebtOutcome, len(in.plan.Debts))
		for i, d := range in.plan.Debts {
			d.Rows = slices.Clone(d.Rows)
			out.plan.Debts[i] = d
		}
	}
	return out
}

func cloneShown(in shown) shown {
	out := in
	out.ending = cloneEnding(in.ending)
	if in.rows != nil {
		out.rows = make(map[string][]payoff.DebtMonth, len(in.rows))
		for k, v := range in.rows {
			out.rows[k] = slices.Clone(v)
		}
	}
	if in.base != nil {
		out.base = make(map[string][]payoff.DebtMonth, len(in.base))
		for k, v := range in.base {
			out.base[k] = slices.Clone(v)
		}
	}
	return out
}

func clonePageBase(in pageBaseCache) pageBaseCache {
	out := in
	out.saved = cloneShown(in.saved)
	out.alone = cloneEnding(in.alone)
	out.answer.Owed.Missing = slices.Clone(in.answer.Owed.Missing)
	out.concerns = slices.Clone(in.concerns)
	out.plan = clonePlan(in.plan)
	out.trend = cloneTrend(in.trend)
	return out
}

func cloneRoad(in Road) Road {
	out := in
	out.Days = slices.Clone(in.Days)
	out.Left = slices.Clone(in.Left)
	if in.Debts != nil {
		out.Debts = make([]RoadDebt, len(in.Debts))
		for i, d := range in.Debts {
			d.Left = slices.Clone(d.Left)
			out.Debts[i] = d
		}
	}
	return out
}

func cloneStop(in Stop) Stop {
	out := in
	out.Road = cloneRoad(in.Road)
	return out
}

func clonePlan(in *Plan) *Plan {
	if in == nil {
		return nil
	}
	out := *in
	if in.Stops != nil {
		out.Stops = make([]Stop, len(in.Stops))
		for i, s := range in.Stops {
			out.Stops[i] = cloneStop(s)
		}
	}
	out.Chosen = cloneStop(in.Chosen)
	out.Orders = slices.Clone(in.Orders)
	return &out
}

func cloneTrend(in Trend) Trend {
	out := in
	out.Past = slices.Clone(in.Past)
	out.Ahead = slices.Clone(in.Ahead)
	out.Minimum = slices.Clone(in.Minimum)
	return out
}
