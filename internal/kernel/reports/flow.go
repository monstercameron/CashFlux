// SPDX-License-Identifier: MIT

package reports

import (
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	mostSources    = 5
	mostCategories = 10
	fewCategories  = 5
)

// flow shows the way of the money.
func (r *report) flow(now lookback.Flow, parts *Parts) (*Flow, error) {
	in, out := now.In.Amount, now.Out.Amount
	if in.IsNegative() || out.IsNegative() || in.IsZero() && out.IsZero() {
		return nil, nil
	}
	before := lookback.Flow{Kept: lookback.Sum{Amount: r.zero()}}
	var earlier *Parts
	var err error
	if r.before != nil {
		if before, err = r.book.Flow(r.before.period()); err != nil {
			return nil, err
		}
		if earlier, err = r.parts(r.before.period()); err != nil {
			return nil, err
		}
	}
	missing := func(kept money.Money) (money.Money, error) { return kept.NegChecked() }
	result := &Flow{Through: in}
	if out.Amount > in.Amount {
		result.Through = out
	}
	if result.From, err = r.branches(lookback.In, mostSources); err != nil {
		return nil, err
	}
	if result.From, err = r.balance(result.From, FromSavings, now.Kept.Amount, before.Kept.Amount, missing); err != nil {
		return nil, err
	}
	for _, to := range []struct {
		lines *[]Line
		most  int
	}{{&result.To, mostCategories}, {&result.Few, fewCategories}} {
		if *to.lines, err = r.branches(lookback.Out, to.most); err != nil {
			return nil, err
		}
		if *to.lines, err = r.keptEnds(*to.lines, now.Kept.Amount, before.Kept.Amount, parts, earlier); err != nil {
			return nil, err
		}
	}
	for _, lines := range [][]Line{result.From, result.To, result.Few} {
		if err := percents(lines); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// branches are the largest categories of one side and the others.
func (r *report) branches(side lookback.Side, most int) ([]Line, error) {
	split := r.byCategory(side)
	list, err := r.lines(side, split, false)
	if err != nil {
		return nil, err
	}
	// What came to nothing goes first: it stands behind the lines below zero and would hide them below.
	lines := slices.DeleteFunc(list.Lines, func(l Line) bool { return l.Kind == NoRate || l.Amount.IsZero() })
	// Lines are in the order of their amounts. The others take in more of them until none is below zero.
	keep := min(most, len(lines))
	others, err := sum(r.zero(), lines[keep:])
	for ; err == nil && keep > 0 && (others.IsNegative() || lines[keep-1].Amount.IsNegative()); keep-- {
		others, err = others.Add(lines[keep-1].Amount)
	}
	if err != nil {
		return nil, fmt.Errorf("reports: the others: %w", err)
	}
	kept := slices.Clone(lines[:keep])
	if others.IsZero() {
		return kept, nil
	}
	rest := Line{Kind: Others, Amount: others}
	if r.before != nil {
		rows, err := r.book.Rows(r.before.period(), side, split.by)
		if err != nil {
			return nil, err
		}
		shown := map[string]bool{}
		for _, line := range kept {
			shown[line.ID] = true
		}
		earlier := r.zero()
		for _, row := range rows {
			if row.NoRate != "" || shown[split.line(row.Key).ID] {
				continue
			}
			if earlier, err = earlier.Add(row.Amount); err != nil {
				return nil, fmt.Errorf("reports: the others before: %w", err)
			}
		}
		if rest.Change, err = r.change(earlier, others, earlier.IsZero()); err != nil {
			return nil, err
		}
	}
	return append(kept, rest), nil
}

func sum(out money.Money, lines []Line) (money.Money, error) {
	var err error
	for _, line := range lines {
		if out, err = out.Add(line.Amount); err != nil {
			return money.Money{}, err
		}
	}
	return out, nil
}

// balance adds what makes both ends equal, when it is above zero seen from its side.
func (r *report) balance(lines []Line, kind LineKind, now, before money.Money, seen func(money.Money) (money.Money, error)) ([]Line, error) {
	now, err := seen(now)
	if err != nil {
		return nil, fmt.Errorf("reports: %s: %w", kind, err)
	}
	if !now.IsPositive() {
		return lines, nil
	}
	line := Line{Kind: kind, Amount: now}
	if r.before != nil {
		if before, err = seen(before); err != nil {
			return nil, fmt.Errorf("reports: %s before: %w", kind, err)
		}
		if before.IsNegative() {
			before = r.zero()
		}
		if line.Change, err = r.change(before, now, before.IsZero()); err != nil {
			return nil, err
		}
	}
	return append(lines, line), nil
}

// percents divides a hundred among lines that are above zero.
func percents(lines []Line) error {
	weights := make([]int64, len(lines))
	for i, line := range lines {
		weights[i] = line.Amount.Amount
	}
	parts, err := money.Allocate(hundred, weights)
	if err != nil {
		return fmt.Errorf("reports: percentages: %w", err)
	}
	for i, part := range parts {
		whole := int(part)
		lines[i].Percent = &whole
	}
	return nil
}
