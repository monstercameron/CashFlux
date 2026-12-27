// SPDX-License-Identifier: MIT

package healthscore

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/carduse"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/periodage"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Where each figure is good: a fifth of the income kept, three months covered, at most 36% of the
// income for debts and 30% of the limits in use, and 5% more net worth in six months.
const (
	goodKept     = 20
	goodReserve  = 30
	goodPayments = 36
	goodCards    = carduse.Target
	goodWorth    = 50
)

// measureKept: the share of what comes in that is not spent.
func (g *gauge) measureKept() {
	typical, out := g.Typical, &g.Kept
	out.Missing = typical.Missing
	if out.Err != nil {
		return
	}
	switch {
	case !typical.Known():
		out.Why = NoMonth
		return
	case g.incomeUnknown():
		out.Why = NoRate
		return
	case typical.Income.IsZero() && typical.Spending.IsZero():
		out.Why = NothingMoved
		return
	}
	left, err := typical.Income.Sub(typical.Spending)
	if err != nil {
		out.fail(err)
		return
	}
	g.Left = left
	if typical.Income.IsPositive() {
		out.Value, err = share(left.Amount, 100, typical.Income.Amount, goodKept)
		out.fail(err)
	}
	out.Met = out.Err == nil && out.Value >= goodKept
	missing, err := toReach(left.Amount, goodKept, typical.Income.Amount)
	out.short(left.Currency, missing, err)
}

// incomeUnknown reports whether there is no income apart from what may be among the amounts without an
// exchange rate. Nobody may then say that nothing came in.
func (g *gauge) incomeUnknown() bool {
	return !g.Typical.Income.IsPositive() && len(g.Typical.Missing) > 0
}

// measureReserve: how long cash and savings last when nothing comes in.
func (g *gauge) measureReserve(held []holding) {
	out, missing := &g.Reserve, map[string]bool{}
	for _, h := range held {
		switch {
		case !accountkind.Counts(h.account) || accountkind.Of(h.account, g.Day) != accountkind.Cash:
		case h.err != nil:
			out.fail(h.err)
		case !h.rated:
			missing[h.account.Currency] = true
		case accountkind.Spendable(h.account, h.amount.Amount, g.Day):
			g.Funds = append(g.Funds, Amount{ID: h.account.ID, Name: h.account.Name, Amount: h.amount, Known: true})
			var err error
			g.Cash, err = g.Cash.Add(h.amount)
			out.fail(err)
		}
	}
	largestFirst(g.Funds)
	unrated := len(missing) > 0
	out.Missing = join(missing, g.Typical.Missing)
	if out.Err != nil {
		return
	}
	switch {
	case !g.Typical.Known():
		out.Why = NoMonth
		return
	case !g.Typical.Cost.IsPositive() && len(g.Typical.Missing) > 0, len(g.Funds) == 0 && unrated:
		out.Why = NoRate
		return
	case !g.Typical.Cost.IsPositive():
		out.Why = NoSpending
		return
	}
	tenths, _, err := cashflow.MonthsCovered(g.Cash, g.Typical.Cost)
	out.Value = int(tenths)
	out.fail(err)
	out.Met = out.Err == nil && out.Value >= goodReserve
	short, err := toReach(g.Cash.Amount, goodReserve*10, g.Typical.Cost.Amount)
	out.short(g.Cash.Currency, short, err)
}

// unsaved is what a debt takes each month, in the main currency, when nobody saved its payment. It is zero when
// nothing says how much that is.
func (g *gauge) unsaved(h holding, payers bills.Payers) (money.Money, error) {
	byBills, err := payers.EachMonth(h.account.ID, g.rates.Base, g.rates)
	if err != nil || !h.rated {
		return byBills, err
	}
	month, err := payers.EachMonth(h.account.ID, h.account.Currency, g.rates)
	if err != nil {
		return month, err
	}
	each, bill, err := repay.EachMonth(h.account, h.stated.Amount, g.Day, month)
	if err != nil || bill || !each.IsPositive() {
		return byBills, err
	}
	return g.rates.Convert(each, g.rates.Base)
}

// measurePayments: the share of what comes in that debts take. A debt takes its smallest payment. When nobody
// saved one, it takes the one that follows from the term or the bill that the household has for it, by
// repay.EachMonth.
func (g *gauge) measurePayments(held []holding, items []domain.Recurring) {
	out, missing := &g.Payments, map[string]bool{}
	billed := sync.OnceValue(func() bills.Payers {
		accounts := make([]domain.Account, len(held))
		for i, h := range held {
			accounts[i] = h.account
		}
		return bills.PayersOf(accounts, items, g.rates)
	})
	for _, h := range held {
		debt := h.account
		if !debt.IsLiability() || h.err == nil && h.rated && !h.amount.IsNegative() {
			continue
		}
		if h.err != nil {
			out.fail(h.err)
			continue
		}
		entry := Amount{ID: debt.ID, Name: debt.Name, Amount: money.Zero(g.Payment.Currency), Known: !debt.MinPayment.IsZero()}
		if !entry.Known {
			rated := true
			for _, item := range billed().Covering(debt.ID) {
				if !g.rates.Has(item.Amount.Currency) {
					missing[item.Amount.Currency], rated = true, false
				}
			}
			if !rated {
				continue
			}
			var err error
			if entry.Amount, err = g.unsaved(h, billed()); err == nil {
				g.Payment, err = g.Payment.Add(entry.Amount)
			}
			out.fail(err)
			entry.Known = entry.Amount.IsPositive()
			g.Debts = append(g.Debts, entry)
			continue
		}
		if entry.Known {
			due, ok, err := g.inBase(debt.MinPayment, missing)
			if out.fail(err); err != nil || !ok {
				continue
			}
			if entry.Amount, err = due.AbsChecked(); err == nil {
				g.Payment, err = g.Payment.Add(entry.Amount)
			}
			out.fail(err)
		}
		g.Debts = append(g.Debts, entry)
	}
	largestFirst(g.Debts)
	out.Missing = join(missing, g.Typical.Missing)
	if out.Err != nil {
		return
	}
	entered := slices.ContainsFunc(g.Debts, func(debt Amount) bool { return debt.Known })
	switch {
	case !g.Typical.Known():
		out.Why = NoMonth
	case !entered && len(missing) > 0:
		out.Why = NoRate
	case len(g.Debts) == 0:
		out.Met = true
	case !entered:
		out.Why = NoPayments
	case g.incomeUnknown():
		out.Why = NoRate
	case g.Typical.Income.IsPositive():
		value, err := share(g.Payment.Amount, 100, g.Typical.Income.Amount, goodPayments)
		out.Value = value
		out.fail(err)
		out.Met = out.Err == nil && value <= goodPayments
		short, err := toStay(g.Payment.Amount, goodPayments, g.Typical.Income.Amount)
		out.short(g.Payment.Currency, short, err)
	}
}

// inBase converts an amount, or names its currency when it has no exchange rate.
func (g *gauge) inBase(amount money.Money, missing map[string]bool) (money.Money, bool, error) {
	if !g.rates.Has(amount.Currency) {
		missing[amount.Currency] = true
		return money.Money{}, false, nil
	}
	converted, err := g.rates.Convert(amount, g.rates.Base)
	return converted, err == nil, err
}

// periodWindow keys narrowed budget transaction slices for one [start, end) range.
type periodWindow struct{ start, end time.Time }

// measureBudgets: the share of the budgets that limit spending and were kept.
func (g *gauge) measureBudgets(records Records, closed bool) {
	g.measureBudgetsWith(records, closed, nil, nil)
}

func (g *gauge) measureBudgetsWith(records Records, closed bool, periodCache map[periodWindow][]domain.Transaction, sb *seriesBudgets) {
	out, missing := &g.Budgets, map[string]bool{}
	view := records.View
	at := g.Day
	if start, end := budgeting.PeriodRange(domain.PeriodMonthly, at, view.Period.WeekStart); !closed && periodage.Of(start, end, at.Add(noon)).Early() {
		at, g.Prior = start.AddDate(0, 0, -1), true
	}
	g.Month = at
	view.Period.Anchor, view.Period.Now, view.ShowPrior, view.PoolRollover = at, at.Add(noon), false, false
	if len(view.Accounts) == 0 {
		view.Accounts = records.Accounts
	}
	if sb == nil {
		view.Recurring = activeBills(view.Recurring)
	}
	// Use the pre-bucketed month index when available; otherwise fall back to filtering the
	// already-refund-netted ledger slice so linked refunds are never dropped.
	var fallbackRefunded budgeting.NettedLedger
	haveFallback := false
	if periodCache == nil {
		periodCache = map[periodWindow][]domain.Transaction{}
	}
	sliceWindow := func(winStart, winEnd time.Time) []domain.Transaction {
		key := periodWindow{start: winStart, end: winEnd}
		if narrowed, ok := periodCache[key]; ok {
			return narrowed
		}
		var narrowed []domain.Transaction
		if records.byMonth != nil && (records.byMonth.since.IsZero() || !winStart.Before(records.byMonth.since)) {
			narrowed = records.byMonth.between(winStart, winEnd)
		} else {
			if !haveFallback {
				fallbackRefunded = records.refunded()
				haveFallback = true
			}
			for i := range fallbackRefunded {
				d := fallbackRefunded[i].Date
				if !d.Before(winStart) && d.Before(winEnd) {
					narrowed = append(narrowed, fallbackRefunded[i])
				}
			}
		}
		periodCache[key] = narrowed
		return narrowed
	}
	evalOne := func(budget domain.Budget, plan *budgetPlan) {
		start, end := budgeting.PeriodRangeAnchored(budget.Period, view.Period.Anchor, view.Period.WeekStart, view.Period.PayCycleAnchor)
		if !budget.EffectiveFrom.IsZero() && start.Before(budget.EffectiveFrom) {
			return
		}
		in := view
		if (closed || g.Prior) && !end.After(at.AddDate(0, 0, 1)) {
			in.Period.Now = end // It was over with that day, so that what it put aside for later bills is gone.
		}
		var smoothedBills, allBills []domain.Recurring
		var hasBills bool
		if plan != nil {
			in.Categories = plan.cats
			smoothedBills, allBills, hasBills = plan.smoothed, plan.recurring, plan.hasBills
		} else if len(view.Recurring) > 0 {
			covers := categorytree.DescendantsOfAll(view.Categories, budget.TrackedCategoryIDs())
			smoothedBills, allBills, hasBills = recurringFor(budget, covers, view.Recurring)
		}
		winStart, winEnd := start, end
		if in.Carries(budget) {
			winStart = rolloverWindowStart(budget, start, view.Period)
		} else if len(smoothedBills) == 0 && view.Period.Now.After(start) && view.Period.Now.Before(end) {
			nowWall := dateutil.WallClockUTC(view.Period.Now)
			cutoff := time.Date(nowWall.Year(), nowWall.Month(), nowWall.Day()+1, 0, 0, 0, 0, start.Location())
			if isMonthStart(start) && !isMonthStart(cutoff) {
				cutoff = dateutil.AddMonths(dateutil.MonthStart(cutoff), 1)
			}
			if cutoff.Before(winEnd) {
				winEnd = cutoff
			}
		}
		var narrowed []domain.Transaction
		if plan != nil && plan.byMonth != nil && (plan.byMonth.since.IsZero() || !winStart.Before(plan.byMonth.since)) {
			narrowed = plan.byMonth.between(winStart, winEnd)
		} else {
			narrowed = sliceWindow(winStart, winEnd)
		}
		in.Recurring = smoothedBills
		if hasBills {
			if has, known := sb.hasTransferIn(winStart, winEnd); (known && has) || (!known && hasOutgoingTransfer(narrowed)) {
				in.Recurring = allBills
			}
		}
		narrowedLedger := budgeting.NettedLedger(narrowed)
		in.Transactions = narrowed
		in.Ledger = &narrowedLedger
		kept := budgeting.EvaluateViewBudget(budget, in)
		switch {
		case !budget.EffectiveFrom.IsZero() && kept.Start.Before(budget.EffectiveFrom):
			return
		case kept.Error != nil && isRate(kept.Error):
			g.unrated(kept.Budget, view.Transactions, missing)
			return
		case kept.Error != nil:
			out.fail(kept.Error)
			return
		}
		status := kept.Status.Stands()
		g.Limited++
		if status.State != budgeting.StateOver {
			g.Held++
			return
		}
		over, err := status.Remaining.NegChecked()
		if err == nil {
			over, err = view.Rates.Convert(over, view.Rates.Base)
		}
		out.fail(err)
		g.Over = append(g.Over, Amount{ID: budget.ID, Name: budget.Name, Amount: over, Known: true})
	}
	if view.HouseholdMethod == budgeting.MethodFlex {
		start, end := budgeting.PeriodRange(domain.PeriodMonthly, at, view.Period.WeekStart)
		month := budgeting.NettedLedger(sliceWindow(start, end))
		view.Ledger, view.Transactions = &month, month
		g.measureEveryday(view, missing)
	} else if sb != nil {
		for i := range sb.plans {
			evalOne(sb.plans[i].budget, &sb.plans[i])
		}
	} else {
		for _, budget := range records.Budgets {
			if budget.TrackingOnly || budget.IsSaving() {
				continue
			}
			evalOne(budget, nil)
		}
	}
	largestFirst(g.Over)
	out.Missing = join(missing)
	switch {
	case out.Err != nil:
	case g.Limited > 0:
		out.Value, out.Met = 100*g.Held/g.Limited, g.Held == g.Limited
	case len(missing) > 0:
		out.Why = NoRate
	default:
		out.Why = NoBudgets
	}
}

// measureEveryday judges the everyday amount of the flex method, which is its one budget. What was spent
// without an exchange rate leaves open whether an amount that is not used up was kept.
func (g *gauge) measureEveryday(view budgeting.ViewInput, missing map[string]bool) {
	everyday, ok := view.EverydayBudget()
	if !ok {
		return
	}
	over := everyday.Status.State == budgeting.StateOver
	for _, code := range everyday.NoRate {
		missing[code] = true
	}
	switch {
	case !everyday.Valid && len(everyday.NoRate) == 0:
		g.Budgets.fail(everyday.Error)
	case over:
		g.Limited++
		by, err := everyday.Status.Remaining.NegChecked()
		g.Budgets.fail(err)
		g.Over = append(g.Over, Amount{ID: budgeting.EverydayID, Amount: by, Known: true})
	case len(everyday.NoRate) == 0:
		g.Limited, g.Held = g.Limited+1, g.Held+1
	}
}

// unrated names what a budget cannot be compared for: its own currency, or those it was spent in.
func (g *gauge) unrated(budget domain.Budget, transactions []domain.Transaction, missing map[string]bool) {
	if !g.rates.Has(budget.Limit.Currency) {
		missing[budget.Limit.Currency] = true
		return
	}
	for i := range transactions {
		if code := transactions[i].Amount.Currency; !g.rates.Has(code) {
			missing[code] = true
		}
	}
}

// measureCards: the share of the limits of the cards that is in use.
func (g *gauge) measureCards(held []holding) {
	out, missing := &g.Cards, map[string]bool{}
	cards := 0
	for _, h := range held {
		if accountkind.OfType(h.account.Type) != accountkind.Cards {
			continue
		}
		cards++
		line := Amount{ID: h.account.ID, Name: h.account.Name, Amount: money.Zero(g.rates.Base), Known: h.account.CreditLimit.IsPositive()}
		if h.err != nil {
			out.fail(h.err)
			continue
		}
		if !h.rated {
			missing[h.account.Currency] = true
			continue
		}
		// An overpaid card uses nothing of its limit, and gives nothing to another card.
		var err error
		if h.amount.IsNegative() {
			line.Amount, err = h.amount.NegChecked()
			out.fail(err)
		}
		if line.Known {
			limit, ok, err := g.inBase(h.account.CreditLimit, missing)
			if out.fail(err); err != nil || !ok {
				continue
			}
			line.Limit = limit
			if g.Limits, err = g.Limits.Add(limit); err == nil {
				g.Owed, err = g.Owed.Add(line.Amount)
			}
			out.fail(err)
		}
		g.Lines = append(g.Lines, line)
	}
	largestFirst(g.Lines)
	out.Missing = join(missing)
	switch {
	case out.Err != nil:
	case cards == 0:
		out.Why = NoCards
	case g.Limits.IsPositive():
		value, _, err := carduse.Percent(g.Owed.Amount, g.Limits.Amount)
		out.Value = value
		out.fail(err)
		out.Met = out.Err == nil && value <= goodCards
		out.short(g.Owed.Currency, carduse.Pay(g.Owed.Amount, g.Limits.Amount), nil)
	case len(missing) > 0:
		out.Why = NoRate
	default:
		out.Why = NoLimits
	}
}

// measureWorth: how much net worth changed in six months, the current one included.
func (g *gauge) measureWorth(accounts []domain.Account, transactions []domain.Transaction) {
	out := &g.Worth
	counted := ledger.Convertible(accounts, g.rates)
	g.Since = dateutil.AddMonths(dateutil.MonthStart(g.Day), 1-worthMonths)
	ends := []time.Time{g.Since, g.Day.AddDate(0, 0, 1)}
	miss, err := balancesheet.MissingOver(accounts, transactions, ends, g.rates)
	if err != nil {
		out.fail(err)
		return
	}
	out.Missing = miss.Net
	first, ok := ledger.FirstDay(counted, transactions)
	switch {
	case len(counted) == 0 && len(out.Missing) > 0:
		out.Why = NoRate
		return
	case !ok || first.After(g.Since):
		out.Why = Short
		return
	}
	points, err := balancesheet.Series(counted, transactions, ends, g.rates)
	if err != nil {
		out.fail(err)
		return
	}
	g.Before, g.Net = money.New(points[0].NetMinor, g.rates.Base), money.New(points[1].NetMinor, g.rates.Base)
	g.finishWorth()
}

func (g *gauge) applyWorth(w worthPair) {
	out := &g.Worth
	out.Missing = w.missing
	g.Since = w.since
	switch {
	case w.noFX:
		out.Why = NoRate
		return
	case w.short:
		out.Why = Short
		return
	}
	g.Before, g.Net = w.before, w.net
	g.finishWorth()
}

func (g *gauge) finishWorth() {
	out := &g.Worth
	if !g.Before.IsPositive() {
		out.Why = Below
		return
	}
	change, err := g.Net.Sub(g.Before)
	if err == nil {
		out.Value, err = share(change.Amount, 1000, g.Before.Amount, goodWorth)
	}
	if out.Value == 0 && change.IsPositive() {
		out.Value = 1 // A little more is not the same as no change.
	}
	out.fail(err)
	out.Met = out.Err == nil && out.Value >= goodWorth
	short, err := toReach(g.Net.Amount, 100+goodWorth/10, g.Before.Amount)
	out.short(g.Net.Currency, short, err)
}

// noon keeps the time of day clear of both ends of a period.
const noon = 12 * time.Hour

func isRate(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

// largestFirst sorts by amount, and what nobody entered last.
func largestFirst(list []Amount) {
	slices.SortStableFunc(list, func(a, b Amount) int {
		return cmp.Or(cmp.Compare(b.Amount.Amount, a.Amount.Amount), cmp.Compare(a.ID, b.ID))
	})
}

func join(missing map[string]bool, more ...[]string) []string {
	for _, codes := range more {
		for _, code := range codes {
			missing[code] = true
		}
	}
	return slices.Sorted(maps.Keys(missing))
}

// share returns part of whole in units (100 for percent), rounded to the nearest. A share that is not
// target never reads as target, and one below nothing never reads as nothing.
func share(part, units, whole int64, target int) (int, error) {
	near, err := money.MulDiv(part, units, whole, money.RoundTowardZero)
	if err != nil {
		return 0, err
	}
	far, err := money.MulDiv(part, units, whole, money.RoundAwayFromZero)
	if err != nil {
		return 0, err
	}
	value, err := money.MulDiv(part, units, whole, money.RoundHalfAwayFromZero)
	switch {
	case err != nil:
		return 0, err
	case near == far:
	case value == int64(target) || value == 0 && part < 0:
		value = near + far - value
	}
	if int64(int(value)) != value {
		return 0, money.ErrOverflow
	}
	return int(value), nil
}
