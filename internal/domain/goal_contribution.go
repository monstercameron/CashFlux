// SPDX-License-Identifier: MIT

package domain

import (
	"fmt"
	"sort"
)

// RecordContributionChecked appends a contribution. When there are more than MaxGoalContributions, the
// oldest ones are added up by month in ContributionHistory, but only as far as nobody asks about a single
// one any more: those of the latest month stay, because what a goal still asks for this month is counted
// from them, and so do opening amounts and entries without a day. It returns the original goal on any
// arithmetic failure, without modifying its detailed log or monthly history.
func (g Goal) RecordContributionChecked(c GoalContribution) (Goal, error) {
	original := g
	all := append(append([]GoalContribution(nil), g.Contributions...), c)
	g.Contributions = all
	latest := ""
	for _, entry := range all {
		latest = max(latest, entry.At.Format(monthKey))
	}
	for i := 0; i < len(g.Contributions)-1 && len(g.Contributions) > MaxGoalContributions; {
		entry := g.Contributions[i]
		if entry.Opening || entry.At.IsZero() || entry.At.Format(monthKey) == latest {
			i++
			continue
		}
		var err error
		if g, err = g.rollUpContributionChecked(entry); err != nil {
			return original, err
		}
		g.Contributions = append(append([]GoalContribution(nil), g.Contributions[:i]...), g.Contributions[i+1:]...)
	}
	return g, nil
}

// monthKey is how a month is written in GoalMonthTotal.
const monthKey = "2006-01"

// rollUpContributionChecked adds an entry to the total of its month in its currency.
func (g Goal) rollUpContributionChecked(c GoalContribution) (Goal, error) {
	key := c.At.Format(monthKey)
	hist := append([]GoalMonthTotal(nil), g.ContributionHistory...)
	for i, h := range hist {
		if h.Month != key || h.Amount.Currency != c.Amount.Currency {
			continue
		}
		total, err := h.Amount.Add(c.Amount)
		if err != nil {
			return g, fmt.Errorf("domain: goal %q contribution history %s: %w", g.ID, key, err)
		}
		const maxCount = int(^uint(0) >> 1)
		if h.Count == maxCount {
			return g, fmt.Errorf("domain: goal %q contribution history %s count overflow", g.ID, key)
		}
		hist[i].Amount, hist[i].Count = total, h.Count+1
		g.ContributionHistory = hist
		return g, nil
	}
	hist = append(hist, GoalMonthTotal{Month: key, Amount: c.Amount, Count: 1})
	sort.SliceStable(hist, func(i, j int) bool { return hist[i].Month < hist[j].Month })
	if len(hist) > ContributionHistoryCap {
		hist = hist[len(hist)-ContributionHistoryCap:]
	}
	g.ContributionHistory = hist
	return g, nil
}
