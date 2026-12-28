// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

const (
	mostShares = 10
	// doubtPercent is from which part of the spending on it matters that something has no category.
	doubtPercent = 5
	hundred      = 100
)

// keyAsides is where it is stored what somebody put off in the review of Transactions.
const keyAsides = "cashflux:review-resolutions"

func cloneList(in List) List {
	out := in
	out.Lines = slices.Clone(in.Lines)
	out.Total.Missing = slices.Clone(in.Total.Missing)
	return out
}

func (f *facts) summary(view View, canEdit bool) (*report, Page, error) {
	out := Page{Version: kernel.SnapshotVersion(f.r), Today: f.today, CanEdit: canEdit}
	if len(f.all) == 0 {
		out.Empty = true
		return nil, out, nil
	}
	r, err := f.reportOf(view)
	if err != nil {
		return nil, Page{}, err
	}
	if err := kernel.Turn(f.r); err != nil {
		return nil, Page{}, err
	}
	flow, err := r.book.Flow(r.span.period())
	if err != nil {
		return nil, Page{}, err
	}
	categories, err := r.list(lookback.Out, ByCategory, false)
	if err != nil {
		return nil, Page{}, err
	}
	r.cats, r.hasCats = categories, true
	out.Span, out.Before, out.Against, out.Ways = r.span, r.before, r.against, r.ways()
	unit := lookback.UnitFor(r.span.period())
	out.StepKind = map[lookback.Unit]StepKind{lookback.ByDay: Daily, lookback.ByMonth: Monthly, lookback.ByYear: Yearly}[unit]
	out.In, out.Out, out.Kept = total(flow.In), total(flow.Out), flow.Kept.Amount
	if out.In.Amount.IsPositive() {
		if out.KeptPercent, err = percent(out.Kept, out.In.Amount); err != nil {
			return nil, Page{}, err
		}
	}
	for _, fill := range []func(*Page) error{
		func(p *Page) (err error) { p.Shares, err = r.shares(*p, categories.Lines); return err },
		func(p *Page) (err error) { p.Parts, err = r.parts(r.span.period()); return err },
		func(p *Page) (err error) { p.Flow, err = r.flow(flow, p.Parts); return err },
		func(p *Page) (err error) { return r.answer(p, flow, categories.Lines) },
		r.checks, r.basis, r.choices, r.saved,
	} {
		if err := kernel.Turn(f.r); err != nil {
			return nil, Page{}, err
		}
		if err := fill(&out); err != nil {
			return nil, Page{}, err
		}
	}
	return r, out, nil
}

func (r *report) fillChart(p *Page) error {
	if err := r.steps(p); err != nil {
		return err
	}
	return r.rhythm(p)
}

func (r *report) fillReasons(p *Page) error {
	// Findings rely on dearest (from steps) and FreeDays/Payments (from rhythm).
	var scratch Page
	scratch.Span, scratch.Today, scratch.In, scratch.Out = p.Span, p.Today, p.In, p.Out
	if err := r.fillChart(&scratch); err != nil {
		return err
	}
	p.StepKind = scratch.StepKind
	p.Finished = scratch.Finished
	p.Rhythm = scratch.Rhythm
	went, err := r.went()
	if err != nil {
		return err
	}
	came, err := r.list(lookback.In, ByCategory, r.view.MostChanged)
	if err != nil {
		return err
	}
	p.Went, p.Came = went, came
	return r.findings(p)
}

func (f *facts) page(view View, canEdit bool) (Page, error) {
	r, out, err := f.summary(view, canEdit)
	if err != nil || out.Empty {
		return out, err
	}
	if err := r.fillChart(&out); err != nil {
		return Page{}, err
	}
	if err := r.fillReasons(&out); err != nil {
		return Page{}, err
	}
	return out, nil
}

func total(sum lookback.Sum) kernel.Total {
	return kernel.Total{Amount: sum.Amount, Missing: sum.NoRate}
}

// percent returns how many hundredths of whole a part is, rounded.
func percent(part, whole money.Money) (*int, error) {
	of, err := money.MulDiv(part.Amount, hundred, whole.Amount, money.RoundHalfAwayFromZero)
	if err != nil {
		return nil, fmt.Errorf("reports: percent: %w", err)
	}
	out := int(of)
	return &out, nil
}

// answer says in short where the money went.
func (r *report) answer(p *Page, now lookback.Flow, categories []Line) error {
	a := Answer{Case: Alone, Amount: now.Out.Amount}
	hasSpent, hasRated := false, false
	_ = r.book.Visit(r.span.period(), lookback.Out, func(e lookback.Entry) error {
		hasSpent = true
		if !e.NoRate {
			hasRated = true
		}
		return nil
	})
	missing := len(p.In.Missing)+len(p.Out.Missing) > 0
	switch {
	case hasSpent && !hasRated:
		p.Answer = Answer{Case: NoRates, Amount: a.Amount}
		return nil
	case !a.Amount.IsPositive():
		a.Case = NothingSpent
	case r.before != nil:
		before, err := r.book.Flow(r.before.period())
		if err != nil {
			return err
		}
		change, err := r.change(before.Out.Amount, a.Amount, before.Out.Entries == 0)
		if err != nil {
			return err
		}
		a.Case, a.Change, p.BeforeMissing = Compared, *change, before.Out.NoRate
		missing = missing || len(p.BeforeMissing) > 0
	}
	switch {
	case missing:
		a.Because = LeavesOut
	case now.In.Entries == 0:
		a.Because = NothingCameIn
	case a.Case == NothingSpent:
	case p.Kept.IsNegative():
		a.Because = Overspent
		var err error
		if a.Difference, err = p.Kept.NegChecked(); err != nil {
			return fmt.Errorf("reports: overspent: %w", err)
		}
	default:
		a.Because, a.Line = r.reason(a.Change.Way, categories)
	}
	p.Answer = a
	return nil
}

// reason names the category that explains a change, or else the largest one. What was spent without a
// category is one of them: another one did not change the most when that changed more.
func (f *facts) reason(way ChangeWay, categories []Line) (Because, Line) {
	named := slices.DeleteFunc(slices.Clone(categories), func(l Line) bool { return l.Kind != Named && l.Kind != NoValue })
	if way == More || way == Less {
		moved := slices.DeleteFunc(slices.Clone(named), func(l Line) bool {
			grew := l.Change.Way == More || l.Change.Way == Fresh && l.Change.By.Amount >= f.rates.TwoDecimals.Whole(l.Change.By.Currency)
			return !(way == More && grew || way == Less && l.Change.Way == Less)
		})
		if len(moved) > 0 {
			most := slices.MaxFunc(moved, func(a, b Line) int { return cmp.Compare(a.Change.By.Amount, b.Change.By.Amount) })
			return map[ChangeWay]Because{More: Grew, Less: Fell}[way], most
		}
	}
	if len(named) == 0 || !named[0].Amount.IsPositive() {
		return "", Line{}
	}
	return Largest, named[0]
}

// shares says where a hundred of what came in went.
func (r *report) shares(p Page, categories []Line) ([]Share, error) {
	if !p.In.Amount.IsPositive() || p.Out.Amount.IsNegative() {
		return nil, nil
	}
	lines := slices.DeleteFunc(slices.Clone(categories), func(l Line) bool { return l.Kind == NoRate || l.Amount.IsZero() })
	lines, err := r.largest(lines, mostShares)
	if err != nil {
		return nil, err
	}
	switch {
	case p.Kept.IsPositive():
		lines = append(lines, Line{Kind: KeptMoney, Amount: p.Kept})
	case p.Kept.IsNegative():
		lines = append(lines, Line{Kind: FromSavings, Amount: p.Kept})
	}
	parts := make([]int64, len(lines))
	for i, line := range lines {
		parts[i] = line.Amount.Amount
	}
	whole, err := lookback.OutOf(hundred, p.In.Amount.Amount, parts)
	if err != nil {
		return nil, err
	}
	var out []Share
	for i, line := range lines {
		of, err := money.New(whole[i], p.In.Amount.Currency).Mul(r.rates.TwoDecimals.Whole(p.In.Amount.Currency))
		if err != nil {
			return nil, fmt.Errorf("reports: shares: %w", err)
		}
		line.Percent, line.Change = nil, nil
		out = append(out, Share{Line: line, OfHundred: of})
	}
	return out, nil
}

// step works out one part of the time.
func (r *report) step(days lookback.Period, unit lookback.Unit) (Step, error) {
	flow, err := r.book.Flow(days)
	if err != nil {
		return Step{}, err
	}
	layout, whole := time.DateOnly, lookback.Period{From: days.From, To: days.From}
	switch unit {
	case lookback.ByMonth:
		layout, whole = "2006-01", lookback.Month(days.From)
	case lookback.ByYear:
		layout, whole = "2006", lookback.Year(days.From.Year())
	}
	return Step{
		ID: days.From.Format(layout), From: days.From, To: days.To, Running: whole.Has(r.today),
		In: flow.In.Amount, Out: flow.Out.Amount, Kept: flow.Kept.Amount,
		InMissing: flow.In.NoRate, OutMissing: flow.Out.NoRate,
	}, nil
}

func (r *report) steps(p *Page) error {
	if r.hasSteps {
		p.StepKind, p.Steps, p.KeptIn, p.Finished = r.stepKind, slices.Clone(r.stepsOut), r.keptIn, r.finished
		return nil
	}
	unit := lookback.UnitFor(r.span.period())
	r.stepKind = map[lookback.Unit]StepKind{lookback.ByDay: Daily, lookback.ByMonth: Monthly, lookback.ByYear: Yearly}[unit]
	r.stepsOut, r.keptIn, r.finished, r.dearest = nil, 0, 0, nil
	for _, part := range r.span.period().Steps(unit) {
		step, err := r.step(part.Period, unit)
		if err != nil {
			return err
		}
		r.stepsOut = append(r.stepsOut, step)
		if part.Finished(r.today, r.first) {
			r.finished++
			if step.Kept.IsPositive() {
				r.keptIn++
			}
			if step.Out.IsPositive() && (r.dearest == nil || step.Out.Amount > r.dearest.Out.Amount) {
				cp := step
				r.dearest = &cp
			}
		}
	}
	r.hasSteps = true
	p.StepKind, p.Steps, p.KeptIn, p.Finished = r.stepKind, slices.Clone(r.stepsOut), r.keptIn, r.finished
	return nil
}

func (r *report) checks(p *Page) error {
	twins, err := r.likelyTransfers()
	if err != nil {
		return err
	}
	if twins.Count > 0 {
		p.Checks = append(p.Checks, twins)
	}
	rows, err := r.book.Rows(r.span.period(), lookback.Out, lookback.ByCategory(r.root))
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.Key != "" || row.NoRate != "" || !row.Amount.IsPositive() || !p.Out.Amount.IsPositive() {
			continue
		}
		part, err := percent(row.Amount, p.Out.Amount)
		if err != nil {
			return err
		}
		if *part >= doubtPercent {
			p.Checks = append(p.Checks, Check{Kind: Uncategorized, Count: row.Count, Amount: row.Amount, Percent: *part})
		}
	}
	return nil
}

// likelyTransfers finds the payments that Transactions shows in its review as one side of a transfer. Only
// equal amounts belong together, so it compares those of the payments that wait for a review here.
func (r *report) likelyTransfers() (Check, error) {
	out := Check{Kind: Transfers, Amount: r.zero()}
	aside, err := stored[reviewqueue.Resolutions](r.r, kernel.SettingValues, keyAsides)
	if err != nil {
		return out, err
	}
	var open []lookback.Entry
	sizes := map[money.Money]bool{}
	if err := r.book.Visit(r.span.period(), lookback.Out, func(entry lookback.Entry) error {
		t := &entry.Transaction
		if _, filed := r.category[t.CategoryID]; !filed && !t.HasSplits() && !t.Reviewed && !aside.Suppressed(t.ID, r.now) {
			open = append(open, entry)
			sizes[t.Amount.Abs()] = true
		}
		return nil
	}); err != nil || len(open) == 0 {
		return out, err
	}
	maybe := transferpair.UnlinkedOf(sizes, r.all, r.transferSides(), r.accounts).Maybe
	for _, entry := range open {
		if _, twin := maybe[entry.Transaction.ID]; !twin {
			continue
		}
		out.Count++
		if entry.NoRate {
			continue
		}
		amount, err := entry.Amount()
		if err == nil {
			out.Amount, err = out.Amount.Add(amount)
		}
		if err != nil {
			return out, fmt.Errorf("reports: likely transfers: %w", err)
		}
	}
	return out, nil
}

func (r *report) basis(p *Page) error {
	scope, err := r.book.Scope(r.span.period())
	if err != nil {
		return err
	}
	p.Basis = Basis{
		Transactions: scope.Counted, Accounts: scope.Accounts, Transfers: scope.Transfers,
		LeftOut: scope.LeftOut, LeftOutAmount: total(scope.LeftOutSum), Later: scope.Later,
		Corrected: scope.Corrected, CorrectedAmount: total(scope.CorrectedSum),
		Converted: scope.Converted, CheckedThrough: r.checkedThrough(),
	}
	return nil
}

// checkedThrough returns the last day up to which every account that counts was compared with a
// statement.
func (r *report) checkedThrough() time.Time {
	var out time.Time
	seen := map[string]bool{}
	unchecked := false
	for _, side := range []lookback.Side{lookback.Out, lookback.In} {
		_ = r.book.Visit(r.span.period(), side, func(entry lookback.Entry) error {
			if unchecked {
				return nil
			}
			id := entry.Transaction.AccountID
			if seen[id] {
				return nil
			}
			seen[id] = true
			through, ok := reconcile.Through(r.account[id].Reconciliations)
			if !ok {
				unchecked = true
				out = time.Time{}
				return nil
			}
			if out.IsZero() || through.Before(out) {
				out = through
			}
			return nil
		})
		if unchecked {
			return time.Time{}
		}
	}
	return out
}
