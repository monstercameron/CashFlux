// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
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
	missing   map[string][]string
}

func readPoolLedger(r kernel.Reader, cur string) (domain.OverflowPoolLedger, kernel.Stamp, error) {
	raw, _, err := kernel.Value(r, kernel.Values, overflowPoolKeyPrefix+cur)
	if err != nil {
		return domain.OverflowPoolLedger{}, "", err
	}
	if raw == "" {
		return domain.OverflowPoolLedger{Currency: cur}, "", nil
	}
	var ledger domain.OverflowPoolLedger
	if err := json.Unmarshal([]byte(raw), &ledger); err != nil {
		return domain.OverflowPoolLedger{}, "", err
	}
	if ledger.Currency == "" {
		ledger.Currency = cur
	}
	sum := sha256.Sum256([]byte(raw))
	return ledger, kernel.Stamp(hex.EncodeToString(sum[:16])), nil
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
	snap := poolSnapshot{
		stamps:    make(map[string]kernel.Stamp, len(currencies)),
		positions: make(map[string]budgeting.PoolPosition, len(currencies)),
		missing:   make(map[string][]string, len(currencies)),
	}
	pool := &OverflowPool{
		Currencies:   make([]OverflowPoolCurrency, 0, len(currencies)),
		Contributors: p.poolContributors(),
	}
	var allDraws []OverflowPoolDraw
	for _, cur := range currencies {
		ledger, stamp, err := readPoolLedger(r, cur)
		if err != nil {
			return poolSnapshot{}, err
		}
		snap.stamps[cur] = stamp
		contribs, missing, err := p.currencyPoolEvents(cur, asOfDay)
		if err != nil {
			return poolSnapshot{}, err
		}
		pos, err := budgeting.EvaluatePoolPosition(cur, contribs, ledger.Draws, asOfDay)
		if err != nil {
			return poolSnapshot{}, err
		}
		if len(missing) > 0 {
			pos.Available = 0
			snap.missing[cur] = missing
		}
		snap.positions[cur] = pos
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

func (p picture) currencyPoolEvents(cur string, asOfDay time.Time) ([]budgeting.PoolEvent, []string, error) {
	var curBudgets []domain.Budget
	for _, b := range p.all {
		norm := b.WithBaseCurrency(p.base)
		if norm.Limit.Currency == cur {
			curBudgets = append(curBudgets, norm)
		}
	}
	if len(curBudgets) == 0 {
		return nil, nil, nil
	}
	firstMonth := earliestPoolMonth(curBudgets, p.began, asOfDay)
	if firstMonth.IsZero() {
		return nil, nil, nil
	}
	native := p.nativePicture(cur, curBudgets)
	scanUntil := dateutil.DayStart(p.now)
	if asOfDay.After(scanUntil) {
		scanUntil = asOfDay
	}
	lastMonth := dateutil.MonthStart(scanUntil)
	var contribs []budgeting.PoolEvent
	var missing []string
	for m := firstMonth; !m.After(lastMonth); m = dateutil.AddMonths(m, 1) {
		winEnd := dateutil.AddMonths(m, 1)
		if scanUntil.Before(winEnd) {
			winEnd = scanUntil
		}
		if !winEnd.After(m) {
			continue
		}
		native.preparePoolWindow(m, winEnd)
		end, err := native.monthEndWith(m, winEnd, native.sumNative)
		if err != nil {
			return nil, nil, err
		}
		missing = append(missing, end.left.Missing...)
		if end.pooled.Amount.IsPositive() {
			day := poolSettlementDay(end.ended, scanUntil)
			contribs = append(contribs, budgeting.PoolEvent{Day: day, AmountMinor: end.pooled.Amount.Amount})
		}
	}
	slices.Sort(missing)
	missing = slices.Compact(missing)
	return contribs, missing, nil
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

func poolSettlementDay(ended []endedPart, asOfDay time.Time) time.Time {
	var latest time.Time
	for _, o := range ended {
		if o.mode == domain.RolloverPool && o.end.After(latest) {
			latest = o.end
		}
	}
	if latest.IsZero() || latest.After(asOfDay) {
		return asOfDay
	}
	return dateutil.DayStart(latest)
}

func (c calendar) fillYearPoolCovered(out *Year, budgets []domain.Budget) error {
	byID := make(map[string]domain.Budget, len(budgets))
	for _, b := range budgets {
		byID[b.ID] = b
	}
	for i := range out.Budgets {
		b, ok := byID[out.Budgets[i].ID]
		if !ok {
			continue
		}
		for m := 0; m < 12; m++ {
			out.Budgets[i].Months[m].PoolCovered = c.monthPoolCovered(b, out.Year, m)
		}
	}
	for m := 0; m < 12; m++ {
		total := money.Zero(c.base)
		for _, line := range out.Budgets {
			if line.Saving || line.Months[m].PoolCovered.IsZero() {
				continue
			}
			var err error
			if total, err = total.Add(line.Months[m].PoolCovered); err != nil {
				return err
			}
		}
		out.Months[m].PoolCovered = total
	}
	return nil
}

func (c calendar) monthPoolCovered(b domain.Budget, year, m int) money.Money {
	start := time.Date(year, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC)
	if budgeting.RhythmOn(b, start) != domain.PeriodMonthly {
		return money.Zero(c.base)
	}
	raw := b.PoolCoverIn(start)
	if raw <= 0 {
		return money.Zero(c.base)
	}
	converted, err := c.rates.Convert(money.New(raw, b.WithBaseCurrency(c.base).Limit.Currency), c.base)
	if err != nil {
		return money.Zero(c.base)
	}
	return converted
}

func hasEndedPeriod(tx *kernel.Tx, b domain.Budget, today time.Time) (bool, error) {
	if hasEndedMonth(b, today) || len(b.PeriodPoolCovers) > 0 {
		return true, nil
	}
	prefs, err := kernelread.Preferences(tx)
	if err != nil {
		return false, err
	}
	month := dateutil.MonthStart(dateutil.DayStart(today))
	until := dateutil.DayStart(today).AddDate(0, 0, 1)
	return len(budgeting.EndedIn(b, month, until, prefs.WeekStartWeekday(), prefs.PayAnchor())) > 0, nil
}

func reverseOwnCoversAndPool(tx *kernel.Tx, b domain.Budget, in calendar) (domain.Budget, error) {
	var err error
	if b, err = reverseOwnCovers(tx, b, tx.Today()); err != nil {
		return b, err
	}
	return reverseOwnPoolDraws(tx, b, in)
}

func reverseOwnPoolDraws(tx *kernel.Tx, b domain.Budget, in calendar) (domain.Budget, error) {
	if len(b.PeriodPoolCovers) == 0 {
		return b, nil
	}
	month := dateutil.MonthStart(dateutil.DayStart(tx.Today()))
	cur := b.WithBaseCurrency(in.base).Limit.Currency
	var dropKeys map[string]bool
	for _, key := range slices.Sorted(maps.Keys(b.PeriodPoolCovers)) {
		amt := b.PeriodPoolCovers[key]
		if amt == 0 {
			continue
		}
		start, err := time.Parse(time.DateOnly, key)
		if err != nil {
			continue
		}
		_, end := budgeting.RangeOn(b, start, in.weekStart, in.payday)
		if !end.After(month) {
			continue
		}
		if b, err = b.WithPeriodPoolCover(start, -amt); err != nil {
			return b, err
		}
		if b.PeriodBoosts[key] != 0 {
			if b, err = b.WithPeriodMoveChecked(start, -amt); err != nil {
				return b, err
			}
		}
		if dropKeys == nil {
			dropKeys = make(map[string]bool)
		}
		dropKeys[key] = true
	}
	if len(dropKeys) == 0 {
		return b, nil
	}
	ledger, _, err := readPoolLedger(tx, cur)
	if err != nil {
		return b, err
	}
	ledger.Draws = slices.DeleteFunc(ledger.Draws, func(d domain.OverflowDraw) bool {
		return d.BudgetID == b.ID && dropKeys[d.PeriodStart]
	})
	return b, writePoolLedger(tx, ledger)
}

func removeBudgetPoolDraws(tx *kernel.Tx, budgetID string) error {
	names, err := kernel.Names(tx, kernel.Values)
	if err != nil {
		return err
	}
	for _, name := range names {
		cur, ok := strings.CutPrefix(name, overflowPoolKeyPrefix)
		if !ok || cur == "" {
			continue
		}
		ledger, _, err := readPoolLedger(tx, cur)
		if err != nil {
			return err
		}
		before := len(ledger.Draws)
		ledger.Draws = slices.DeleteFunc(ledger.Draws, func(d domain.OverflowDraw) bool {
			return d.BudgetID == budgetID
		})
		if len(ledger.Draws) != before {
			if err := writePoolLedger(tx, ledger); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s service) checkPoolAfterRemoval(tx *kernel.Tx, removed domain.Budget) error {
	if !budgetEverPooled(removed) {
		return nil
	}
	in, err := s.view(tx, tx.Today())
	if err != nil {
		return err
	}
	snap, err := s.loadPool(tx, in, tx.Today())
	if err != nil {
		return err
	}
	for _, cur := range slices.Sorted(maps.Keys(snap.positions)) {
		ledger, _, err := readPoolLedger(tx, cur)
		if err != nil {
			return err
		}
		if len(ledger.Draws) > 0 && snap.positions[cur].Balance < 0 {
			var problems kernel.Problems
			problems.Add("", ProblemPoolUsed)
			return problems.Err()
		}
	}
	return nil
}
