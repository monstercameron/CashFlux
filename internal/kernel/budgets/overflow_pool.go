// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	overflowPoolKeyPrefix = "cashflux:budgets:overflow-pool:"
	maxRecentPoolDraws    = 10
)

type poolSnapshot struct {
	pool      *OverflowPool
	stamps    map[string]kernel.Stamp
	positions map[string]budgeting.PoolPosition
	contribs  map[string][]budgeting.PoolEvent
	missing   map[string][]string
}

func readPoolLedgerRaw(r kernel.Reader, cur string) (domain.OverflowPoolLedger, string, kernel.Stamp, error) {
	raw, _, err := kernel.Value(r, kernel.Values, overflowPoolKeyPrefix+cur)
	if err != nil {
		return domain.OverflowPoolLedger{}, "", "", err
	}
	if raw == "" {
		return domain.OverflowPoolLedger{Currency: cur}, "", "", nil
	}
	var ledger domain.OverflowPoolLedger
	if err := json.Unmarshal([]byte(raw), &ledger); err != nil {
		return domain.OverflowPoolLedger{}, "", "", err
	}
	if ledger.Currency == "" {
		ledger.Currency = cur
	}
	return ledger, raw, poolStamp(raw, cur, budgeting.PoolPosition{}, nil), nil
}

func writePoolLedger(tx *kernel.Tx, ledger domain.OverflowPoolLedger) error {
	key := overflowPoolKeyPrefix + ledger.Currency
	if len(ledger.Draws) == 0 {
		return kernel.ClearValue(tx, kernel.Values, key)
	}
	raw, err := json.Marshal(ledger)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, key, string(raw))
}

func (s service) loadPool(r kernel.Reader, in calendar, asOf time.Time) (poolSnapshot, error) {
	all, err := kernelread.BudgetsWithRemoved(r)
	if err != nil {
		return poolSnapshot{}, err
	}
	currencies, err := discoverPoolCurrencies(r, all, in.base)
	if err != nil {
		return poolSnapshot{}, err
	}
	if len(currencies) == 0 {
		return poolSnapshot{}, nil
	}
	p := picture{calendar: in, all: all}
	if p.household, err = kernel.Settings(r); err != nil {
		return poolSnapshot{}, err
	}
	if p.figures, err = in.figures(r); err != nil {
		return poolSnapshot{}, err
	}
	p.figures.Recurring, p.unratedBills = budgeting.RatedRecurring(p.figures.Recurring, p.rates)
	p.partitionLedger()
	p.began, _ = cashflow.FirstDay(p.figures.Transactions)
	return p.overflowPoolWithCurrencies(r, asOf, currencies)
}

func (p picture) overflowPool(r kernel.Reader, asOf time.Time) (poolSnapshot, error) {
	currencies, err := discoverPoolCurrencies(r, p.all, p.base)
	if err != nil {
		return poolSnapshot{}, err
	}
	if len(currencies) == 0 {
		return poolSnapshot{}, nil
	}
	return p.overflowPoolWithCurrencies(r, asOf, currencies)
}

func discoverPoolCurrencies(r kernel.Reader, all []domain.Budget, base string) ([]string, error) {
	seen := make(map[string]bool)
	for _, b := range all {
		if budgetEverPooled(b) {
			seen[b.WithBaseCurrency(base).Limit.Currency] = true
		}
	}
	names, err := kernel.Names(r, kernel.Values)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if cur, ok := strings.CutPrefix(name, overflowPoolKeyPrefix); ok && cur != "" {
			seen[cur] = true
		}
	}
	if len(seen) == 0 {
		return nil, nil
	}
	out := slices.Collect(maps.Keys(seen))
	slices.SortFunc(out, func(a, b string) int {
		if a == base {
			return -1
		}
		if b == base {
			return 1
		}
		return cmp.Compare(a, b)
	})
	return out, nil
}

func budgetEverPooled(b domain.Budget) bool {
	if b.RolloverMode == domain.RolloverPool {
		return true
	}
	for _, mode := range b.RolloverModeHistory {
		if mode == domain.RolloverPool {
			return true
		}
	}
	return false
}

func (p picture) overflowPoolWithCurrencies(r kernel.Reader, asOf time.Time, currencies []string) (poolSnapshot, error) {
	asOfDay := dateutil.DayStart(asOf)
	flexSpans, err := readFlexSpans(r)
	if err != nil {
		return poolSnapshot{}, err
	}
	allContribs, allMissing, err := p.allPoolEvents(currencies, asOfDay, flexSpans)
	if err != nil {
		return poolSnapshot{}, err
	}
	snap := poolSnapshot{
		stamps:    make(map[string]kernel.Stamp, len(currencies)),
		positions: make(map[string]budgeting.PoolPosition, len(currencies)),
		contribs:  allContribs,
		missing:   make(map[string][]string, len(currencies)),
	}
	pool := &OverflowPool{
		Currencies:   make([]OverflowPoolCurrency, 0, len(currencies)),
		Contributors: p.poolContributors(),
	}
	knownBudgets := make(map[string]bool, len(p.all))
	for _, b := range p.all {
		knownBudgets[b.ID] = true
	}
	var allDraws []OverflowPoolDraw
	for _, cur := range currencies {
		ledger, raw, _, err := readPoolLedgerRaw(r, cur)
		if err != nil {
			return poolSnapshot{}, err
		}
		missing := allMissing[cur]
		pos, err := budgeting.EvaluatePoolPosition(cur, allContribs[cur], ledger.Draws, asOfDay)
		if err != nil {
			return poolSnapshot{}, err
		}
		if len(missing) > 0 {
			pos.Available = 0
			snap.missing[cur] = missing
		}
		snap.positions[cur] = pos
		snap.stamps[cur] = poolStamp(raw, cur, pos, missing)
		pool.Currencies = append(pool.Currencies, OverflowPoolCurrency{
			Currency:    cur,
			Contributed: money.New(pos.Contributed, cur),
			Drawn:       money.New(pos.Drawn, cur),
			Balance:     money.New(pos.Balance, cur),
			Available:   money.New(pos.Available, cur),
			Shortfall:   money.New(pos.Shortfall, cur),
			Missing:     missing,
		})
		for _, d := range ledger.Draws {
			ps, _ := time.Parse(time.DateOnly, d.PeriodStart)
			allDraws = append(allDraws, OverflowPoolDraw{
				ID: d.ID, BudgetID: d.BudgetID, BudgetName: d.BudgetName,
				PeriodStart: ps, At: d.At, Amount: money.New(d.AmountMinor, cur),
				BudgetRemoved: !knownBudgets[d.BudgetID],
			})
		}
	}
	slices.SortFunc(allDraws, func(a, b OverflowPoolDraw) int {
		return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.ID, a.ID))
	})
	if len(allDraws) > maxRecentPoolDraws {
		allDraws = allDraws[:maxRecentPoolDraws]
	}
	pool.RecentDraws = allDraws
	if len(pool.Currencies) == 0 && len(pool.Contributors) == 0 && len(pool.RecentDraws) == 0 {
		return snap, nil
	}
	snap.pool = pool
	return snap, nil
}

func (p picture) poolContributors() []Choice {
	var out []Choice
	for _, b := range p.all {
		if !b.EndedOn.IsZero() || b.IsSaving() || b.TrackingOnly {
			continue
		}
		if budgeting.EffectiveRolloverMode(b, p.calendar.method) == domain.RolloverPool {
			out = append(out, Choice{ID: b.ID, Name: b.Name})
		}
	}
	slices.SortFunc(out, func(a, b Choice) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func (p picture) allPoolEvents(currencies []string, asOfDay time.Time, flexSpans []flexSpan) (map[string][]budgeting.PoolEvent, map[string][]string, error) {
	contribs := make(map[string][]budgeting.PoolEvent, len(currencies))
	missing := make(map[string][]string, len(currencies))
	scanUntil := dateutil.DayStart(p.now)
	if asOfDay.After(scanUntil) {
		scanUntil = asOfDay
	}
	var poolBudgets []domain.Budget
	for _, b := range p.all {
		if budgetEverPooled(b) {
			poolBudgets = append(poolBudgets, b)
		}
	}
	firstMonth := earliestPoolMonth(poolBudgets, p.began, scanUntil)
	if firstMonth.IsZero() {
		return contribs, missing, nil
	}
	lastMonth := dateutil.MonthStart(scanUntil)
	hPic := p.nativePicture(p.base, p.all)
	natives := make(map[string]picture, len(currencies))
	for _, cur := range currencies {
		var curBudgets []domain.Budget
		for _, b := range p.all {
			norm := b.WithBaseCurrency(p.base)
			if norm.Limit.Currency == cur {
				curBudgets = append(curBudgets, norm)
			}
		}
		if len(curBudgets) > 0 {
			natives[cur] = p.nativePicture(cur, curBudgets)
		}
	}
	for m := firstMonth; !m.After(lastMonth); m = dateutil.AddMonths(m, 1) {
		winEnd := dateutil.AddMonths(m, 1)
		if scanUntil.Before(winEnd) {
			winEnd = scanUntil
		}
		if !winEnd.After(m) {
			continue
		}
		if err := p.settlePoolMonth(m, winEnd, currencies, hPic, natives, flexSpans, contribs, missing); err != nil {
			return nil, nil, err
		}
	}
	for cur, list := range missing {
		slices.Sort(list)
		missing[cur] = slices.Compact(list)
	}
	return contribs, missing, nil
}

func (p picture) settlePoolMonth(m, winEnd time.Time, currencies []string, hPic picture, natives map[string]picture, flexSpans []flexSpan, contribs map[string][]budgeting.PoolEvent, missing map[string][]string) error {
	checkpoints := monthCheckpoints(p.all, m, winEnd, p.weekStart, p.payday)
	prevCum := make(map[string]int64, len(currencies))
	for _, cp := range checkpoints {
		if inFlexSpan(cp, flexSpans) {
			continue
		}
		hPic.preparePoolWindow(m, cp)
		end, err := hPic.monthEndWith(m, cp, hPic.sumNative)
		if err != nil {
			return err
		}
		if len(end.left.Missing) > 0 {
			for _, cur := range currencies {
				missing[cur] = append(missing[cur], end.left.Missing...)
			}
		}
		fundedResidual, err := money.Add(end.pooled.Amount.Amount, end.goes.Amount.Amount)
		if err != nil {
			return err
		}
		cum, cpMiss, err := p.allocateCheckpoint(m, cp, currencies, natives, fundedResidual)
		if err != nil {
			return err
		}
		for cur, codes := range cpMiss {
			missing[cur] = append(missing[cur], codes...)
		}
		for _, cur := range currencies {
			delta, err := money.Sub(cum[cur], prevCum[cur])
			if err != nil {
				return err
			}
			if delta != 0 {
				contribs[cur] = append(contribs[cur], budgeting.PoolEvent{Day: cp, AmountMinor: delta})
				prevCum[cur] = cum[cur]
			}
		}
	}
	return nil
}

func (p picture) allocateCheckpoint(m, cp time.Time, currencies []string, natives map[string]picture, fundedResidual int64) (map[string]int64, map[string][]string, error) {
	cum := make(map[string]int64, len(currencies))
	cpMiss := make(map[string][]string)
	nativePool := make(map[string]int64, len(currencies))
	basePool := make(map[string]int64, len(currencies))
	var sumBase int64
	var posCurs []string
	for _, cur := range currencies {
		np, ok := natives[cur]
		if !ok {
			continue
		}
		np.preparePoolWindow(m, cp)
		nEnd, err := np.monthEndWith(m, cp, np.sumNative)
		if err != nil {
			return nil, nil, err
		}
		if len(nEnd.left.Missing) > 0 {
			cpMiss[cur] = append(cpMiss[cur], nEnd.left.Missing...)
		}
		if nEnd.poolEligible <= 0 {
			continue
		}
		nativePool[cur] = nEnd.poolEligible
		converted, err := p.rates.Convert(money.New(nEnd.poolEligible, cur), p.base)
		if currency.NoRate(err) {
			cpMiss[cur] = append(cpMiss[cur], cur)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if converted.Amount <= 0 {
			continue
		}
		basePool[cur] = converted.Amount
		if sumBase, err = money.Add(sumBase, converted.Amount); err != nil {
			return nil, nil, err
		}
		posCurs = append(posCurs, cur)
	}
	if sumBase <= fundedResidual {
		for cur, amt := range nativePool {
			if !slices.Contains(cpMiss[cur], cur) {
				cum[cur] = amt
			}
		}
		return cum, cpMiss, nil
	}
	if len(posCurs) == 1 {
		cur := posCurs[0]
		share, err := convertPoolShare(p.rates, p.base, cur, min(basePool[cur], fundedResidual))
		if err != nil {
			return nil, nil, err
		}
		cum[cur] = min(share, nativePool[cur])
		return cum, cpMiss, nil
	}
	if len(posCurs) > 1 {
		slices.Sort(posCurs)
		weights := make([]int64, len(posCurs))
		for i, cur := range posCurs {
			weights[i] = basePool[cur]
		}
		shares, err := money.Allocate(fundedResidual, weights)
		if err != nil {
			return nil, nil, err
		}
		for i, cur := range posCurs {
			share, err := convertPoolShare(p.rates, p.base, cur, shares[i])
			if err != nil {
				return nil, nil, err
			}
			cum[cur] = min(share, nativePool[cur])
		}
	}
	return cum, cpMiss, nil
}

func convertPoolShare(rates currency.Rates, base, cur string, amount int64) (int64, error) {
	if amount <= 0 {
		return 0, nil
	}
	if cur == base {
		return amount, nil
	}
	converted, err := convertFloor(rates, money.New(amount, base), cur)
	if err != nil {
		return 0, err
	}
	return max(converted.Amount, 0), nil
}

func monthCheckpoints(all []domain.Budget, after, until time.Time, weekStart time.Weekday, payday time.Time) []time.Time {
	var out []time.Time
	for _, b := range all {
		if b.IsSaving() || b.TrackingOnly {
			continue
		}
		if !b.EndedOn.IsZero() && !dateutil.DayStart(b.EndedOn).After(after) {
			continue
		}
		for _, span := range budgeting.EndedIn(b, after, until, weekStart, payday) {
			if _, active := budgeting.ActiveRange(b, span.Start, span.End); !active {
				continue
			}
			end := dateutil.DayStart(span.End)
			if end.After(after) && !end.After(until) {
				out = append(out, end)
			}
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return slices.CompactFunc(out, time.Time.Equal)
}

func (p picture) nativePicture(cur string, budgets []domain.Budget) picture {
	native := picture{
		calendar:     p.calendar,
		member:       "",
		household:    p.household,
		figures:      p.figures,
		unratedBills: p.unratedBills,
		all:          budgets,
	}
	native.base = cur
	native.figures.Base = cur
	native.figures.ShowPrior = false
	native.figures.PeriodIndex = nil
	native.partitionLedger()
	return native
}

func (p *picture) preparePoolWindow(start, end time.Time) {
	p.from = start
	p.to = end
	day := lastDay(end)
	p.day = day
	p.figures.Period.Anchor = day
	p.ratedMonth = booked(p.ratedTxns, start, end)
	p.views = p.views[:0]
	for _, b := range p.all {
		if !b.EndedOn.IsZero() && !start.Before(dateutil.DayStart(b.EndedOn)) {
			continue
		}
		own := p.figures
		var ok bool
		if own.Period, ok = p.figures.Period.For(b, end); !ok {
			continue
		}
		p.views = append(p.views, p.measured(budgeting.WithDirectionOf(b, day), own))
	}
}

func (p picture) sumNative(amounts []money.Money) (kernel.Total, error) {
	total := money.Zero(p.base)
	var missing []string
	for _, m := range amounts {
		if m.IsZero() {
			continue
		}
		converted, err := p.rates.Convert(m, p.base)
		if currency.NoRate(err) {
			missing = append(missing, m.Currency)
			continue
		}
		if err != nil {
			return kernel.Total{}, err
		}
		if total, err = total.Add(converted); err != nil {
			return kernel.Total{}, err
		}
	}
	return kernel.Total{Amount: total, Missing: p.missing(missing)}, nil
}

func earliestPoolMonth(budgets []domain.Budget, began, asOfDay time.Time) time.Time {
	var first time.Time
	consider := func(t time.Time) {
		if t.IsZero() {
			return
		}
		d := dateutil.DayStart(t)
		if first.IsZero() || d.Before(first) {
			first = d
		}
	}
	for _, b := range budgets {
		consider(b.EffectiveFrom)
		consider(b.RolloverStart)
		for key := range b.RolloverModeHistory {
			if d, err := time.Parse(time.DateOnly, key); err == nil {
				consider(d)
			}
		}
		if b.EffectiveFrom.IsZero() && !began.IsZero() {
			consider(began)
		}
	}
	if first.IsZero() {
		return time.Time{}
	}
	firstMonth := dateutil.MonthStart(first)
	lastMonth := dateutil.MonthStart(asOfDay)
	if firstMonth.After(lastMonth) {
		return time.Time{}
	}
	return firstMonth
}
