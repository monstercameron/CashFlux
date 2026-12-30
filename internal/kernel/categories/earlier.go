// SPDX-License-Identifier: MIT

package categories

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// doubleBudgets returns the names of live budgets that count the same spending after a change and did not before.
func doubleBudgets(b *books, all []domain.Category, afterOf func(domain.Budget) (domain.Budget, error)) ([]string, error) {
	budgets, err := kernelread.LiveBudgets(b.r)
	if err != nil {
		return nil, err
	}
	before, after := make([]map[string]bool, len(budgets)), make([]map[string]bool, len(budgets))
	for i, budget := range budgets {
		before[i] = covers(b.all, budget)
		next, err := afterOf(budget)
		if err != nil {
			return nil, err
		}
		after[i] = covers(all, next)
	}
	twice := map[string]domain.Budget{}
	for i, one := range budgets {
		for j, other := range budgets[:i] {
			if apart(one, other) || meet(before[i], before[j]) || !meet(after[i], after[j]) {
				continue
			}
			twice[one.ID], twice[other.ID] = one, other
		}
	}
	var out []string
	for _, budget := range slices.SortedFunc(maps.Values(twice), func(x, y domain.Budget) int { return inOrder(x.Name, y.Name, x.ID, y.ID) }) {
		out = append(out, budget.Name)
	}
	return out, nil
}

// afterEdit returns the category list as it would stand after saving draft on old.
func (b *books) afterEdit(old domain.Category, draft Draft) []domain.Category {
	changed := map[string]domain.Category{old.ID: filled(old, draft)}
	for _, c := range b.along(old, draft.Kind) {
		changed[c.ID] = c
	}
	out := make([]domain.Category, len(b.all))
	for i, c := range b.all {
		if next, ok := changed[c.ID]; ok {
			c = next
		}
		out[i] = c
	}
	return out
}

// afterMergeTxns returns a copy of b.transactions with merged category ids replaced as moveRows does.
func (m *merging) afterMergeTxns() []domain.Transaction {
	target, hasTarget := m.byID[m.into.ID]
	if m.isNew {
		target, hasTarget = m.into, true
	}
	out := slices.Clone(m.transactions)
	for i, t := range out {
		if !slices.Contains(named(t), m.from.ID) {
			continue
		}
		if t.IsTransfer() {
			t.ClearTransferExtras()
		} else {
			if t.CategoryID == m.from.ID {
				if t.HasSplits() || (hasTarget && !t.CategoryFits(target.Kind)) {
					t.CategoryID = ""
				} else {
					t.CategoryID = m.into.ID
				}
			}
			if len(t.Splits) > 0 {
				t.Splits = slices.Clone(t.Splits)
				for j := range t.Splits {
					if t.Splits[j].CategoryID == m.from.ID {
						if hasTarget && !t.CategoryFits(target.Kind) {
							t.Splits[j].CategoryID = ""
						} else {
							t.Splits[j].CategoryID = m.into.ID
						}
					}
				}
			}
		}
		out[i] = t
	}
	return out
}

// afterMergeRecurring returns a copy of recurring bills with the merged category replaced,
// including history and removed bills so past-month budget impact matches Merge.
func (m *merging) afterMergeRecurring(all []domain.Recurring) []domain.Recurring {
	out := slices.Clone(all)
	for i, r := range out {
		if next, changed := moveRemovedBillCategory(r, m.from.ID, m.into.ID); changed {
			out[i] = next
		}
	}
	return out
}

type monthSpend struct {
	amount  int64
	missing map[string]bool
}

type earlierContext struct {
	rates     currency.Rates
	base      string
	weekStart time.Weekday
	payday    time.Time
	thisMonth time.Time
	today     time.Time
	earliest  time.Time
	before    budgeting.ViewInput
	after     budgeting.ViewInput
}

func loadEarlierContext(b *books, afterCats []domain.Category, afterTxns []domain.Transaction, afterRec func([]domain.Recurring) []domain.Recurring) (earlierContext, error) {
	settings, err := kernel.Settings(b.r)
	if err != nil {
		return earlierContext{}, err
	}
	p, err := kernelread.Preferences(b.r)
	if err != nil {
		return earlierContext{}, err
	}
	links, err := kernel.List(b.r, kernel.TxnLinks)
	if err != nil {
		return earlierContext{}, err
	}
	accounts, err := kernel.List(b.r, kernel.Accounts)
	if err != nil {
		return earlierContext{}, err
	}
	recurring, err := kernelread.RecurringWithRemoved(b.r)
	if err != nil {
		return earlierContext{}, err
	}
	rates := settings.RatesIn(settings.BaseCurrency)
	method := budgeting.ParseMethodology(settings.BudgetMethodology)
	beforeIn, err := buildEarlierInput(b.r, b.today, accounts, links, b.all, b.transactions, recurring, rates, settings.BaseCurrency, p.BudgetRolloverLeftover, method)
	if err != nil {
		return earlierContext{}, err
	}
	txnsAfter, recAfter := b.transactions, recurring
	if afterTxns != nil {
		txnsAfter = afterTxns
	}
	if afterRec != nil {
		recAfter = afterRec(recurring)
	}
	afterIn := beforeIn
	afterIn.Categories = afterCats
	if afterTxns != nil || afterRec != nil {
		if afterIn, err = buildEarlierInput(b.r, b.today, accounts, links, afterCats, txnsAfter, recAfter, rates, settings.BaseCurrency, p.BudgetRolloverLeftover, method); err != nil {
			return earlierContext{}, err
		}
	}
	return earlierContext{
		rates: rates, base: settings.BaseCurrency,
		weekStart: p.WeekStartWeekday(), payday: p.PayAnchor(),
		thisMonth: monthStart(b.today), today: b.today, earliest: earliestEarlierMonth(b.transactions, recurring, monthStart(b.today)),
		before: beforeIn, after: afterIn,
	}, nil
}

func buildEarlierInput(r kernel.Reader, today time.Time, accounts []domain.Account, links []domain.TxnLink, cats []domain.Category, txns []domain.Transaction, recurring []domain.Recurring, rates currency.Rates, base string, pooled bool, method budgeting.Methodology) (budgeting.ViewInput, error) {
	ledger := budgeting.WithAccountOwners(budgeting.NewNettedLedgerAsOf(txns, today, links), accounts)
	due := kernelread.ReadBillsDue(r, today, accounts, txns, recurring)
	matched, err := kernelread.SpreadMatches(r, links, recurring)
	if err != nil {
		return budgeting.ViewInput{}, err
	}
	ratedRec, _ := budgeting.RatedRecurring(recurring, rates)
	return budgeting.ViewInput{
		Ledger: &ledger, Transactions: txns, Accounts: accounts, Categories: cats, Recurring: ratedRec,
		Rates: rates, Base: base, PoolRollover: pooled, HouseholdMethod: method,
		StillDue: due.StillDue, Asks: due.Asks, Given: due.Given, Matched: matched, Followed: new(budgeting.Followed),
	}, nil
}

func earliestEarlierMonth(txns []domain.Transaction, recurring []domain.Recurring, thisMonth time.Time) time.Time {
	earliest := thisMonth
	consider := func(d time.Time) {
		if d.IsZero() {
			return
		}
		if m := monthStart(d); m.Before(earliest) {
			earliest = m
		}
	}
	for i := range txns {
		consider(txns[i].Date)
	}
	for i := range recurring {
		consider(recurring[i].CreatedAt)
		consider(recurring[i].NextDue)
		for j := range recurring[i].History {
			consider(recurring[i].History[j].Until)
		}
	}
	return earliest
}

// earlierBudgets returns budgets (including ended ones, for months before they ended) whose gone
// amount in at least one finished month changes after applying the proposed category tree, rewritten
// transactions, and rewritten recurring bills, evaluated through budgeting.EvaluateViewBudget so
// set-aside bills and loan payments match Budgets.
func earlierBudgets(b *books, afterCats []domain.Category, afterTxns []domain.Transaction, afterRec func([]domain.Recurring) []domain.Recurring, afterOf func(domain.Budget) (domain.Budget, error)) ([]EarlierBudget, error) {
	budgets, err := kernelread.BudgetsWithRemoved(b.r)
	if err != nil || len(budgets) == 0 {
		return nil, err
	}
	ctx, err := loadEarlierContext(b, afterCats, afterTxns, afterRec)
	if err != nil {
		return nil, err
	}
	var out []EarlierBudget
	for _, bud := range budgets {
		if bud.Direction == domain.DirectionSave || budgeting.Unusable(bud) != nil {
			continue
		}
		next, err := afterOf(bud)
		if err != nil {
			return nil, err
		}
		if afterTxns == nil && afterRec == nil && maps.Equal(covers(b.all, bud), covers(afterCats, next)) {
			continue
		}
		months := finishedMonths(bud, ctx.earliest, ctx.thisMonth)
		if len(months) == 0 {
			continue
		}
		beforeBy := evalMonths(ctx.before, bud, months, ctx.today, ctx.weekStart, ctx.payday)
		afterBy := evalMonths(ctx.after, next, months, ctx.today, ctx.weekStart, ctx.payday)
		if changed, ok := latestDiff(bud.Name, ctx.base, beforeBy, afterBy); ok {
			out = append(out, changed)
		}
	}
	slices.SortFunc(out, func(x, y EarlierBudget) int { return inOrder(x.Name, y.Name, "", "") })
	return out, nil
}

func finishedMonths(bud domain.Budget, earliest, thisMonth time.Time) []time.Time {
	start := earliest
	if !bud.EffectiveFrom.IsZero() {
		start = monthStart(bud.EffectiveFrom)
	}
	end := thisMonth
	if !bud.EndedOn.IsZero() {
		if ended := monthStart(bud.EndedOn); ended.Before(end) {
			end = ended
		}
	}
	var out []time.Time
	for m := start; m.Before(end); m = m.AddDate(0, 1, 0) {
		out = append(out, m)
	}
	return out
}

func evalMonths(in budgeting.ViewInput, bud domain.Budget, months []time.Time, today time.Time, weekStart time.Weekday, payday time.Time) map[time.Time]monthSpend {
	byMonth := make(map[time.Time][]budgeting.PeriodSpan, len(months))
	spans := make([]budgeting.PeriodSpan, 0, len(months))
	for _, m := range months {
		end := m.AddDate(0, 1, 0)
		_, firstEnd := budgeting.RangeOn(bud, m, weekStart, payday)
		if firstEnd.Before(end) {
			ended := budgeting.EndedIn(bud, m, end, weekStart, payday)
			byMonth[m] = ended
			spans = append(spans, ended...)
			continue
		}
		sp := budgeting.PeriodSpan{Start: m, End: end}
		byMonth[m] = []budgeting.PeriodSpan{sp}
		spans = append(spans, sp)
	}
	in.PeriodIndex = budgeting.BuildPeriodIndex(*in.Ledger, spans)
	out := make(map[time.Time]monthSpend, len(months))
	for _, m := range months {
		end := m.AddDate(0, 1, 0)
		if !bud.EffectiveFrom.IsZero() && !dateutil.DayStart(bud.EffectiveFrom).Before(end) {
			continue
		}
		var total int64
		var missing map[string]bool
		seen := false
		for _, sp := range byMonth[m] {
			in.Period = budgeting.ResolveViewPeriod(sp.Start, sp.End, today, weekStart, payday)
			v := budgeting.EvaluateViewBudget(bud, in)
			if !v.Valid {
				if unrated := in.Unrated(v); len(unrated) > 0 {
					if missing == nil {
						missing = make(map[string]bool, len(unrated))
					}
					for _, code := range unrated {
						missing[code] = true
					}
					seen = true
				}
				continue
			}
			total += v.Status.Stands().Spent.Amount
			seen = true
		}
		if seen {
			out[m] = monthSpend{amount: total, missing: missing}
		}
	}
	return out
}

func monthStart(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func latestDiff(name, base string, before, after map[time.Time]monthSpend) (EarlierBudget, bool) {
	months := map[time.Time]bool{}
	for m := range before {
		months[m] = true
	}
	for m := range after {
		months[m] = true
	}
	sorted := slices.SortedFunc(maps.Keys(months), time.Time.Compare)
	for i := len(sorted) - 1; i >= 0; i-- {
		m := sorted[i]
		b, a := before[m], after[m]
		if b.amount == a.amount && maps.Equal(b.missing, a.missing) {
			continue
		}
		missing := map[string]bool{}
		maps.Copy(missing, b.missing)
		maps.Copy(missing, a.missing)
		return EarlierBudget{
			Name:    name,
			Month:   m,
			Before:  money.New(b.amount, base),
			After:   money.New(a.amount, base),
			Missing: slices.Sorted(maps.Keys(missing)),
		}, true
	}
	return EarlierBudget{}, false
}
