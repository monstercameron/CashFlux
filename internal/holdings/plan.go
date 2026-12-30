// SPDX-License-Identifier: MIT

package holdings

import (
	"reflect"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Step is what a list does to one holding. Before is nil for a new one, and After has no id and no
// account then.
type Step struct {
	Row    Row
	Before *domain.Holding
	After  domain.Holding
	// Split means that the list has another number of shares at the same cost, see Position.IsSplit. After has
	// the purchases with their part of the new shares, unless somebody says that it was none.
	Split bool
	// Same means that the list changes nothing.
	Same bool
}

// Plan works out what a list changes in the holdings of an account, whose prices are those of a day.
// missing are the holdings the list does not have; whether they were sold only a person can say. notSplit are the
// ids of holdings whose shares were not split, whatever it looks like.
func Plan(held []domain.Holding, list List, code string, day time.Time, notSplit ...string) (steps []Step, missing []domain.Holding, leftOut []LeftOut, err error) {
	byKey := map[string][]int{}
	for i, h := range held {
		key, name := keyOf(h.Ticker, h.Name), keyOf("", h.Name)
		if isOptionHeld(h) {
			key = optionKey(h.Ticker, h.Name)
		}
		byKey[key] = append(byKey[key], i)
		if name != key {
			byKey[name] = append(byKey[name], i)
		}
	}
	used := map[int]bool{}
	for _, row := range list.Rows {
		found := byKey[row.key()]
		if len(found) == 0 && row.Name != "" {
			// It may have been added by hand, with its name only, or be an option on one side alone.
			for _, i := range byKey[keyOf("", row.Name)] {
				if held[i].Ticker == "" || row.Option || isOptionHeld(held[i]) {
					found = append(found, i)
				}
			}
		}
		if len(found) > 1 || len(found) == 1 && used[found[0]] {
			for _, i := range found {
				used[i] = true
			}
			leftOut = append(leftOut, LeftOut{Line: row.Lines[0], Name: cmpOr(row.Name, row.Ticker), Reason: Twice})
			continue
		}
		step := Step{Row: row}
		if len(found) == 1 {
			used[found[0]] = true
			step.Before = &held[found[0]]
			if own := step.Before.Currency; own != "" && own != code {
				leftOut = append(leftOut, LeftOut{Line: row.Lines[0], Name: cmpOr(row.Name, row.Ticker), Reason: OtherCurrency, Text: own})
				continue
			}
			if isOptionHeld(*step.Before) {
				row.withoutQuote()
			}
		}
		if step.After, step.Split, err = apply(step.Before, row, code, list.units, day, notSplit); err != nil {
			return nil, nil, nil, err
		}
		if step.Before != nil {
			// Compared as they would be written, so that a price kept in the old way is no change.
			same, err := rewritten(*step.Before, code, list.units)
			if err != nil {
				return nil, nil, nil, err
			}
			after := step.After
			same.PriceAsOf, after.PriceAsOf = dayOf(same.PriceAsOf), dayOf(after.PriceAsOf)
			step.Same = reflect.DeepEqual(same, after)
		}
		steps = append(steps, step)
	}
	for i, h := range held {
		if !used[i] {
			missing = append(missing, h)
		}
	}
	return steps, missing, leftOut, nil
}

func isOptionHeld(h domain.Holding) bool { return h.SecurityType == domain.SecurityOption }

func rewritten(h domain.Holding, code string, units currency.Units) (domain.Holding, error) {
	p, err := Read(h, code, units)
	if err != nil {
		return h, err
	}
	return p.Write(h)
}

// apply writes what a row says into a holding and leaves alone what it does not say. Only the cost
// becomes unknown when the number of shares changes and the row has no cost: nobody has said what the
// other shares cost. A price from after the day of the list is newer than the list, so it stays.
func apply(before *domain.Holding, row Row, code string, units currency.Units, day time.Time, notSplit []string) (h domain.Holding, split bool, err error) {
	switch {
	case before != nil:
		h = *before
	case row.Option:
		h.SecurityType = domain.SecurityOption
	}
	p, err := Read(h, code, units)
	if err != nil {
		return h, false, err
	}
	split = p.IsSplit(row.Shares, row.Cost)
	switch {
	case split && !slices.Contains(notSplit, h.ID):
		if p, err = p.Split(row.Shares); err != nil {
			return h, split, err
		}
	case row.Cost != nil:
		p.Cost = row.Cost
	case row.Shares != p.Shares:
		p.Cost = nil
	}
	p.Shares = row.Shares
	if row.Price != nil && (p.Price == nil || !dayOf(h.PriceAsOf).After(dayOf(day))) {
		p.Price, h.PriceAsOf = row.Price, day
	}
	if h, err = p.Write(h); err != nil {
		return h, split, err
	}
	for to, text := range map[*string]string{&h.Ticker: row.Ticker, &h.Name: row.Name, &h.AssetClass: row.Kind, &h.Sector: row.Sector, &h.Region: row.Region} {
		if text != "" {
			*to = text
		}
	}
	if h.Name == "" {
		h.Name = h.Ticker
	}
	if p, err = Read(h, code, units); err != nil {
		return h, split, err
	}
	h, err = p.Write(h) // the purchases have the last word on the cost
	return h, split, err
}
